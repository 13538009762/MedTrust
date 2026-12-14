package risk

import (
	"fmt"
	"sync"
	"time"
)

type AccessRecordItem struct {
	DoctorID  uint64
	PatientID uint64
	Time      time.Time
}

// AccessHistoryProvider 访问历史持久化提供接口 (支持跨重启持久化查询)
type AccessHistoryProvider interface {
	GetRecentAccessCount(doctorID, patientID uint64, duration time.Duration) int
	GetDistinctPatientsAccessed(doctorID uint64, duration time.Duration) int
	GetHistoricalViolationCount(doctorID uint64, days int) int
	GetDoctorStatus(doctorID uint64) string
}

// ErrorAwareAccessHistoryProvider 可选扩展接口：当底层数据库查询异常时显式返回 error，
// 触发风控引擎 Fail-Safe 保守加分（RULE-DB1），杜绝故障期间静默放行。
type ErrorAwareAccessHistoryProvider interface {
	GetRecentAccessCountErr(doctorID, patientID uint64, duration time.Duration) (int, error)
	GetDistinctPatientsAccessedErr(doctorID uint64, duration time.Duration) (int, error)
	GetHistoricalViolationCountErr(doctorID uint64, days int) (int, error)
}

const (
	numDoctorShards        = 64
	maxHitsPerDoctor       = 512
	subResourceDedupWindow = 30 * time.Second
)

type patientAccessHit struct {
	PatientID uint64
	Time      time.Time
}

type doctorWindowShard struct {
	mu      sync.Mutex
	windows map[uint64][]patientAccessHit
}

type RiskEngine struct {
	lowThreshold    int
	highThreshold   int
	historyProvider AccessHistoryProvider
	nowFunc         func() time.Time
	cfgMu           sync.RWMutex
	shards          [numDoctorShards]doctorWindowShard
}

var (
	shanghaiLocOnce sync.Once
	shanghaiLoc     *time.Location
)

func getShanghaiLocation() *time.Location {
	shanghaiLocOnce.Do(func() {
		loc, err := time.LoadLocation("Asia/Shanghai")
		if err != nil || loc == nil {
			loc = time.FixedZone("CST", 8*3600)
		}
		shanghaiLoc = loc
	})
	return shanghaiLoc
}

func NewRiskEngine(low, high int) *RiskEngine {
	if low <= 0 {
		low = 30
	}
	if high <= 0 {
		high = 60
	}
	eng := &RiskEngine{
		lowThreshold:  low,
		highThreshold: high,
	}
	for i := range eng.shards {
		eng.shards[i].windows = make(map[uint64][]patientAccessHit)
	}
	return eng
}

func (e *RiskEngine) SetClock(fn func() time.Time) {
	e.cfgMu.Lock()
	defer e.cfgMu.Unlock()
	e.nowFunc = fn
}

func (e *RiskEngine) SetHistoryProvider(p AccessHistoryProvider) {
	e.cfgMu.Lock()
	defer e.cfgMu.Unlock()
	e.historyProvider = p
}

func (e *RiskEngine) currentTime() time.Time {
	e.cfgMu.RLock()
	fn := e.nowFunc
	e.cfgMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return time.Now()
}

// RiskFactorItem 结构化风控评估规则因子细分
type RiskFactorItem struct {
	RuleID      string `json:"rule_id"`
	FactorName  string `json:"factor_name"`
	Weight      int    `json:"weight"`
	Score       int    `json:"score"`
	Triggered   bool   `json:"triggered"`
	Description string `json:"description"`
}

// RiskEvaluation 结构化风控评估结果 (基于规则加权引擎，杜绝黑盒虚假模型)
type RiskEvaluation struct {
	TotalScore      int              `json:"total_score"`
	Level           string           `json:"level"`
	Strategy        string           `json:"strategy"`         // "RULE_ENGINE_WEIGHTED" 或 "BREAK_GLASS_EXEMPTION"
	SuggestedAction string           `json:"suggested_action"` // "DIRECT_ALLOW", "NEED_PATIENT_CONFIRM", "NEED_BREAK_GLASS", "REJECT_AND_ALARM"
	ActionDesc      string           `json:"action_desc"`      // 建议处理动作详细说明
	RulesFired      []string         `json:"rules_fired"`
	Factors         []RiskFactorItem `json:"factors"`
}

func pruneDoctorHitsLocked(hits []patientAccessHit, cutoff time.Time) []patientAccessHit {
	n := 0
	for _, item := range hits {
		if item.Time.After(cutoff) {
			hits[n] = item
			n++
		}
	}
	hits = hits[:n]
	if len(hits) > maxHitsPerDoctor {
		excess := len(hits) - maxHitsPerDoctor
		copy(hits, hits[excess:])
		hits = hits[:maxHitsPerDoctor]
	}
	return hits
}

// Evaluate 多因子动态风险评估引擎
// 核心原则：按 doctorID 分片窗口无锁跨医生隔离；严格依据访问上下文及链上/数据库历史凭证动态计算风险分；
// 底层持久化查询异常时执行 Fail-Safe 保守加分。
func (e *RiskEngine) Evaluate(doctorID, patientID uint64, isCrossHospital, hasConsent, isEmergency bool) RiskEvaluation {
	// 紧急访问（Break-Glass）走专用绿色通道，豁免常规风险拦截阻断
	if isEmergency {
		factors := []RiskFactorItem{
			{
				RuleID:      "RULE-E1",
				FactorName:  "急诊危重抢救绿色通道",
				Weight:      0,
				Score:       0,
				Triggered:   true,
				Description: "触发 Break-Glass 紧急救治专属通道，医生签署法律声明，豁免常规加权评分阻断",
			},
		}
		return RiskEvaluation{
			TotalScore:      0,
			Level:           "EMERGENCY",
			Strategy:        "BREAK_GLASS_EXEMPTION",
			SuggestedAction: "NEED_BREAK_GLASS",
			ActionDesc:      "触发 Break-Glass 临床抢救专属通道，签署法律免责声明后放行，实施全流程审计留痕",
			RulesFired:      []string{"RULE-E1: 触发 Break-Glass 临床抢救专属放行通道 (豁免常规评分阻断)"},
			Factors:         factors,
		}
	}

	e.cfgMu.RLock()
	now := time.Now()
	if e.nowFunc != nil {
		now = e.nowFunc()
	}
	historyProvider := e.historyProvider
	lowThreshold := e.lowThreshold
	highThreshold := e.highThreshold
	e.cfgMu.RUnlock()

	// 仅锁定当前 doctorID 所属分片并快速提取内存窗口统计，随后立即释放锁，避免跨医生竞争及 DB 阻塞
	shard := &e.shards[doctorID%numDoctorShards]
	shard.mu.Lock()
	tenMinCutoff := now.Add(-10 * time.Minute)
	fiveMinCutoff := now.Add(-5 * time.Minute)
	hits := pruneDoctorHitsLocked(shard.windows[doctorID], tenMinCutoff)
	if len(hits) == 0 {
		delete(shard.windows, doctorID)
	} else {
		shard.windows[doctorID] = hits
	}
	samePatientCount := 0
	distinctPatients := make(map[uint64]struct{}, len(hits))
	for _, item := range hits {
		distinctPatients[item.PatientID] = struct{}{}
		if item.PatientID == patientID && item.Time.After(fiveMinCutoff) {
			samePatientCount++
		}
	}
	shard.mu.Unlock()

	score := 0
	rules := make([]string, 0)
	factors := make([]RiskFactorItem, 0)

	// 1. RULE-D1: 跨医疗机构调阅行为
	d1Triggered := isCrossHospital
	d1Score := 0
	if d1Triggered {
		d1Score = 15
		score += d1Score
		rules = append(rules, "RULE-D1: 跨医疗机构调阅 (+15)")
	}
	factors = append(factors, RiskFactorItem{
		RuleID:     "RULE-D1",
		FactorName: "跨医疗机构调阅行为",
		Weight:     15,
		Score:      d1Score,
		Triggered:  d1Triggered,
		Description: func() string {
			if d1Triggered {
				return "调阅对象归属外部医疗机构，触发跨组织数据协同风控基线"
			}
			return "属于本医疗机构内部就诊记录，未触发跨院风险加分"
		}(),
	})

	// 2. RULE-A1: 患者在线授权状态
	a1Triggered := !hasConsent
	a1Score := 0
	if a1Triggered {
		a1Score = 30
		score += a1Score
		rules = append(rules, "RULE-A1: 患者未在线显式授权 (+30)")
	}
	factors = append(factors, RiskFactorItem{
		RuleID:     "RULE-A1",
		FactorName: "患者知情同意授权状态",
		Weight:     30,
		Score:      a1Score,
		Triggered:  a1Triggered,
		Description: func() string {
			if a1Triggered {
				return "患者尚未在区块链建立生效中的知情授权凭证，存在隐私越权合规风险"
			}
			return "患者已在链上颁发有效授权策略，凭证合法有效"
		}(),
	})

	// 3. RULE-T1: 访问时间窗口合规性（统一按东八区 Asia/Shanghai 医院营业时段评估，避免容器/宿主时区差异）
	nowCN := now.In(getShanghaiLocation())
	hour := nowCN.Hour()
	t1Triggered := (hour < 8 || hour >= 18)
	t1Score := 0
	if t1Triggered {
		t1Score = 20
		score += t1Score
		rules = append(rules, "RULE-T1: 非工作时间调阅 (+20)")
	}
	factors = append(factors, RiskFactorItem{
		RuleID:     "RULE-T1",
		FactorName: "访问时间窗口合规性",
		Weight:     20,
		Score:      t1Score,
		Triggered:  t1Triggered,
		Description: func() string {
			if t1Triggered {
				return fmt.Sprintf("当前时间 %02d:%02d (CST) 处于常规门诊工作时段(08:00-18:00)之外，触发夜间防泄露监控", hour, nowCN.Minute())
			}
			return fmt.Sprintf("当前时间 %02d:%02d (CST) 属于正常门诊执业时段，符合常规业务基线", hour, nowCN.Minute())
		}(),
	})

	errAware, hasErrAware := historyProvider.(ErrorAwareAccessHistoryProvider)
	historyQueryFailed := false

	// 4. RULE-F1: 5分钟窗口同患者高频调阅（已做 30s 子资源合并去重）
	if historyProvider != nil {
		var dbCount int
		if hasErrAware {
			c, err := errAware.GetRecentAccessCountErr(doctorID, patientID, 5*time.Minute)
			if err != nil {
				historyQueryFailed = true
			} else {
				dbCount = c
			}
		} else {
			dbCount = historyProvider.GetRecentAccessCount(doctorID, patientID, 5*time.Minute)
			if dbCount < 0 {
				historyQueryFailed = true
				dbCount = 0
			}
		}
		if dbCount > samePatientCount {
			samePatientCount = dbCount
		}
	}
	f1Triggered := (samePatientCount >= 3)
	f1Score := 0
	if f1Triggered {
		f1Score = 25
		score += f1Score
		rules = append(rules, "RULE-F1: 5分钟窗口高频调阅 (+25)")
	}
	factors = append(factors, RiskFactorItem{
		RuleID:     "RULE-F1",
		FactorName: "同患者短周期高频调阅",
		Weight:     25,
		Score:      f1Score,
		Triggered:  f1Triggered,
		Description: func() string {
			if f1Triggered {
				return fmt.Sprintf("5分钟内针对该患者已发起 %d 次独立调阅，疑似爬取或脚本异常访问", samePatientCount)
			}
			return fmt.Sprintf("5分钟内调阅频次 %d 次，处于正常频率阈值以内", samePatientCount)
		}(),
	})

	// 5. RULE-F2: 短期批量跨患者调阅
	distinctCount := len(distinctPatients)
	if historyProvider != nil {
		var dbDistinct int
		if hasErrAware {
			c, err := errAware.GetDistinctPatientsAccessedErr(doctorID, 10*time.Minute)
			if err != nil {
				historyQueryFailed = true
			} else {
				dbDistinct = c
			}
		} else {
			dbDistinct = historyProvider.GetDistinctPatientsAccessed(doctorID, 10*time.Minute)
			if dbDistinct < 0 {
				historyQueryFailed = true
				dbDistinct = 0
			}
		}
		if dbDistinct > distinctCount {
			distinctCount = dbDistinct
		}
	}
	f2Triggered := (distinctCount >= 5)
	f2Score := 0
	if f2Triggered {
		f2Score = 20
		score += f2Score
		rules = append(rules, "RULE-F2: 批量跨患者调阅 (+20)")
	}
	factors = append(factors, RiskFactorItem{
		RuleID:     "RULE-F2",
		FactorName: "短周期批量多患者调阅",
		Weight:     20,
		Score:      f2Score,
		Triggered:  f2Triggered,
		Description: func() string {
			if f2Triggered {
				return fmt.Sprintf("10分钟滑动窗口内累计调阅 %d 位不同患者档案，触发批量泄露保护预警", distinctCount)
			}
			return fmt.Sprintf("10分钟滑动窗口内调阅 %d 位患者档案，行为指标正常", distinctCount)
		}(),
	})

	// 6. RULE-H1: 历史违规/异常访问追溯
	h1Triggered := false
	h1Score := 0
	if historyProvider != nil {
		var violations int
		if hasErrAware {
			v, err := errAware.GetHistoricalViolationCountErr(doctorID, 30)
			if err != nil {
				historyQueryFailed = true
			} else {
				violations = v
			}
		} else {
			violations = historyProvider.GetHistoricalViolationCount(doctorID, 30)
			if violations < 0 {
				historyQueryFailed = true
				violations = 0
			}
		}
		if violations > 0 {
			h1Triggered = true
			h1Score = 35
			score += h1Score
			rules = append(rules, fmt.Sprintf("RULE-H1: 30天内存在历史违规记录(%d次) (+35)", violations))
		}
	}
	factors = append(factors, RiskFactorItem{
		RuleID:     "RULE-H1",
		FactorName: "历史违规行为追溯",
		Weight:     35,
		Score:      h1Score,
		Triggered:  h1Triggered,
		Description: func() string {
			if h1Triggered {
				return "调阅医生在过去30天内存在被监管裁定违规的紧急调阅记录，提高风险权值"
			}
			return "调阅医生近30天无违规通报记录，合规信用良好"
		}(),
	})

	// 7. RULE-S1: 医生账号状态异常判定
	s1Triggered := false
	s1Score := 0
	if historyProvider != nil {
		docStatus := historyProvider.GetDoctorStatus(doctorID)
		if docStatus == "RESTRICTED" {
			s1Triggered = true
			s1Score = 30
			score += s1Score
			rules = append(rules, "RULE-S1: 医生账号处于监管受限状态 (+30)")
		}
	}
	factors = append(factors, RiskFactorItem{
		RuleID:     "RULE-S1",
		FactorName: "医生资质与账号监管状态",
		Weight:     30,
		Score:      s1Score,
		Triggered:  s1Triggered,
		Description: func() string {
			if s1Triggered {
				return "调阅医生账号当前处于监管受限状态(RESTRICTED)，触发高权值防范"
			}
			return "调阅医生执业资格与系统账号状态正常"
		}(),
	})

	// 8. RULE-DB1: 底层持久化风控数据源异常保守加分（Fail-Safe，防数据库抖动导致风控降级放行）
	if historyQueryFailed {
		const dbErrScore = 30
		score += dbErrScore
		rules = append(rules, "RULE-DB1: 风控历史数据源查询异常，触发保守加分 (+30)")
		factors = append(factors, RiskFactorItem{
			RuleID:      "RULE-DB1",
			FactorName:  "风控数据源可靠性保守降级",
			Weight:      dbErrScore,
			Score:       dbErrScore,
			Triggered:   true,
			Description: "历史审计或违规记录数据库查询异常，零信任引擎按 Fail-Safe 原则追加保守风险分",
		})
	}

	if score > 100 {
		score = 100
	}

	level := "LOW"
	suggestedAction := "DIRECT_ALLOW"
	actionDesc := "多因子风控综合评分较低，处于正常业务基线内，允许直接调阅"

	if score >= highThreshold {
		level = "HIGH"
		suggestedAction = "REJECT_AND_ALARM"
		actionDesc = "高危风险访问行为：触发多项关键安全规则或批量访问特征，系统实施强制阻断并上报安全预警"
	} else if score >= lowThreshold {
		level = "MEDIUM"
		suggestedAction = "NEED_PATIENT_CONFIRM"
		actionDesc = "触发中风险预警，需引导患者在客户端进行即时二次确认或在线颁发授权凭证"
	}

	return RiskEvaluation{
		TotalScore:      score,
		Level:           level,
		Strategy:        "RULE_ENGINE_WEIGHTED",
		SuggestedAction: suggestedAction,
		ActionDesc:      actionDesc,
		RulesFired:      rules,
		Factors:         factors,
	}
}

// RecordSuccessfulAccess 仅在病历被真正成功授权调阅并解密呈现后记录，
// 按 doctorID 分片写入，并对 30 秒内同一 (doctorID, patientID) 的多子资源加载（详情+院感+影像+验真）合并去重，仅记为 1 次就诊调阅。
func (e *RiskEngine) RecordSuccessfulAccess(doctorID, patientID uint64) {
	now := e.currentTime()
	shard := &e.shards[doctorID%numDoctorShards]
	shard.mu.Lock()
	defer shard.mu.Unlock()

	hits := pruneDoctorHitsLocked(shard.windows[doctorID], now.Add(-10*time.Minute))
	// 30s 同患者子资源合并去重：若同一医生在 30 秒内已记录过该患者的成功访问，则合并为同一次就诊调阅
	for i := len(hits) - 1; i >= 0; i-- {
		if hits[i].PatientID == patientID {
			diff := now.Sub(hits[i].Time)
			if diff >= 0 && diff < subResourceDedupWindow {
				shard.windows[doctorID] = hits
				return
			}
			break
		}
	}
	hits = append(hits, patientAccessHit{PatientID: patientID, Time: now})
	if len(hits) > maxHitsPerDoctor {
		hits = hits[len(hits)-maxHitsPerDoctor:]
	}
	shard.windows[doctorID] = hits
}
