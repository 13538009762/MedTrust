package service

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/risk"
	"medtrust-backend/repository"
)

// AccessRequest 结构化统一访问请求上下文 (对齐行业与论文统一访问控制决策模型)
type AccessRequest struct {
	UserID      uint64 `json:"user_id"`
	Role        string `json:"role"`
	PatientID   uint64 `json:"patient_id"`
	RecordID    uint64 `json:"record_id"`
	Action      string `json:"action"` // "VIEW", "DOWNLOAD", "EXAM", "AUDIT"
	Purpose     string `json:"purpose"`
	Source      string `json:"source"` // "WEB", "API", "AI_AGENT", "BREAK_GLASS"
	IsEmergency bool   `json:"is_emergency"`
	IPAddress   string `json:"ip_address"`
	UserAgent   string `json:"user_agent"`
	// DryRun 仅执行内部只读权限判定，不写入 ACCESS_EVALUATE 审计日志与异常频次遥测（供批量破窗跳权/患者列表体征脱敏复用）
	DryRun      bool   `json:"-"`
}

// AccessDecision 统一访问决策输出模型
type AccessDecision struct {
	Allowed         bool                  `json:"allowed"`
	IsEmergency     bool                  `json:"is_emergency"`
	Decision        string                `json:"decision"` // ALLOWED, DENIED, REQUIRE_AUTHORIZATION, REQUIRE_BREAK_GLASS, REQUIRE_SUPERVISOR_APPROVAL, BREAK_GLASS_ALLOWED, PENDING_CONFIRM
	Reason          string                `json:"reason"`
	RiskScore       int                   `json:"risk_score"`
	RiskLevel       string                `json:"risk_level"`
	RiskFactors     []risk.RiskFactorItem `json:"risk_factors,omitempty"`
	AuthorizationOK bool                  `json:"authorization_ok"`
	NeedBreakGlass  bool                  `json:"need_break_glass"`
	RiskEvaluation  risk.RiskEvaluation   `json:"risk_evaluation"`
}

type DBAccessHistoryProvider struct{}

func (p *DBAccessHistoryProvider) GetRecentAccessCount(doctorID, patientID uint64, duration time.Duration) int {
	cnt, err := p.GetRecentAccessCountErr(doctorID, patientID, duration)
	if err != nil {
		return -1
	}
	return cnt
}

func (p *DBAccessHistoryProvider) GetRecentAccessCountErr(doctorID, patientID uint64, duration time.Duration) (int, error) {
	if !isRepoInit() {
		return 0, errors.New("database not initialized")
	}
	count, err := repository.DefaultAuditRepository.RecentAuditAccessCountWithErr(doctorID, patientID, duration)
	if err != nil {
		log.Printf("[AccessEngine] ⚠️ 查询近窗口访问频次失败 (fail-safe 保守加分) doctor_id=%d patient_id=%d err=%v", doctorID, patientID, err)
		return 0, err
	}
	return int(count), nil
}

func (p *DBAccessHistoryProvider) GetDistinctPatientsAccessed(doctorID uint64, duration time.Duration) int {
	cnt, err := p.GetDistinctPatientsAccessedErr(doctorID, duration)
	if err != nil {
		return -1
	}
	return cnt
}

func (p *DBAccessHistoryProvider) GetDistinctPatientsAccessedErr(doctorID uint64, duration time.Duration) (int, error) {
	if !isRepoInit() {
		return 0, errors.New("database not initialized")
	}
	count, err := repository.DefaultAuditRepository.DistinctPatientsAccessedByDoctorWithErr(doctorID, duration)
	if err != nil {
		log.Printf("[AccessEngine] ⚠️ 查询批量跨患者数失败 (fail-safe 保守加分) doctor_id=%d err=%v", doctorID, err)
		return 0, err
	}
	return int(count), nil
}

func (p *DBAccessHistoryProvider) GetHistoricalViolationCount(doctorID uint64, days int) int {
	cnt, err := p.GetHistoricalViolationCountErr(doctorID, days)
	if err != nil {
		return -1
	}
	return cnt
}

func (p *DBAccessHistoryProvider) GetHistoricalViolationCountErr(doctorID uint64, days int) (int, error) {
	if !isRepoInit() {
		return 0, errors.New("database not initialized")
	}
	count, err := repository.DefaultEmergencyRepository.CountHistoricalViolationsWithErr(doctorID, days)
	if err != nil {
		log.Printf("[AccessEngine] ⚠️ 查询历史违规次数失败 (fail-safe 保守加分) doctor_id=%d err=%v", doctorID, err)
		return 0, err
	}
	return int(count), nil
}

func (p *DBAccessHistoryProvider) GetDoctorStatus(doctorID uint64) string {
	if !isRepoInit() {
		return "RESTRICTED"
	}
	status, err := repository.DefaultUserRepository.FindUserStatusByID(doctorID)
	if err != nil {
		log.Printf("[AccessEngine] ⚠️ 查询医生状态失败 (fail-closed -> RESTRICTED) doctor_id=%d err=%v", doctorID, err)
		return "RESTRICTED"
	}
	return status
}

type AccessEngine struct {
	riskEngine *risk.RiskEngine
	clockMu    sync.RWMutex
	nowFunc    func() time.Time
}

var DefaultAccessEngine *AccessEngine

func InitAccessEngine(low, high int) {
	eng := risk.NewRiskEngine(low, high)
	eng.SetHistoryProvider(&DBAccessHistoryProvider{})
	DefaultAccessEngine = &AccessEngine{
		riskEngine: eng,
	}
}

// isRepoInit WP-15: 轻量数据库就绪检查（替代直接访问 repository.DB 字段）
func isRepoInit() bool {
	return repository.DB != nil
}

func (e *AccessEngine) SetClock(fn func() time.Time) {
	if e == nil {
		return
	}
	e.clockMu.Lock()
	e.nowFunc = fn
	e.clockMu.Unlock()
	if e.riskEngine != nil {
		e.riskEngine.SetClock(fn)
	}
}

func (e *AccessEngine) currentTime() time.Time {
	if e == nil {
		return time.Now()
	}
	e.clockMu.RLock()
	fn := e.nowFunc
	e.clockMu.RUnlock()
	if fn != nil {
		return fn()
	}
	return time.Now()
}

func (e *AccessEngine) GetRiskEngine() *risk.RiskEngine {
	return e.riskEngine
}

// Evaluate 执行统一的访问控制与动态风控综合评估决策流水线 (RBAC + ABAC + Consent + Risk + Break-Glass + Audit)
func (e *AccessEngine) Evaluate(req AccessRequest) (decision *AccessDecision, err error) {
	if e == nil {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "访问控制引擎未初始化"}, errors.New("access engine is nil")
	}
	if !isRepoInit() {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "底层数据库未初始化"}, errors.New("database connection is nil")
	}

	var user model.User
	var record model.MedicalRecord
	var baselineEval *risk.RiskEvaluation

	defer func() {
		// 注：紧急破窗 (req.IsEmergency=true) 优先保障临床抢救，基线风险仅记入 risk_records 遥测，并依赖事后强制监管复核。
		if decision != nil && req.UserID > 0 && !req.DryRun && req.Source != "BENCHMARK" && DefaultAuditService != nil {
			source := req.Source
			if source == "" {
				source = "WEB"
			}
			ip := req.IPAddress
			if ip == "" {
				if req.Source == "SYSTEM" || req.Source == "INTERNAL" || req.Source == "CRON" {
					ip = "SYSTEM_INTERNAL"
				} else {
					ip = "UNKNOWN"
				}
			}
			resStr := "ALLOWED"
			if !decision.Allowed {
				resStr = "INTERCEPTED"
			}
			targetID := record.RecordNo
			if targetID == "" {
				targetID = fmt.Sprintf("REC_%d", req.RecordID)
			}
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        req.UserID,
				OperationType: "ACCESS_EVALUATE",
				TargetType:    "RECORD",
				TargetID:      targetID,
				HospitalID:    user.HospitalID,
				Result:        resStr,
				RiskLevel:     decision.RiskLevel,
				RiskScore:     decision.RiskScore,
				Source:        source,
				Reason:        decision.Reason,
				IPAddress:     ip,
				UserAgent:     req.UserAgent,
			})
		}
		if decision != nil && req.UserID > 0 && !req.DryRun && req.Source != "BENCHMARK" && isRepoInit() {
			factorEval := decision.RiskEvaluation
			if decision.IsEmergency && baselineEval != nil {
				factorEval = *baselineEval
			}
			var freqRisk, timeRisk, behaviorRisk int
			for _, f := range factorEval.Factors {
				if strings.HasPrefix(f.RuleID, "RULE-F") {
					freqRisk += f.Score
				} else if strings.HasPrefix(f.RuleID, "RULE-T") {
					timeRisk += f.Score
				} else {
					behaviorRisk += f.Score
				}
			}
			if len(factorEval.Factors) == 0 {
				behaviorRisk = factorEval.TotalScore
			}
			telemetryScore := factorEval.TotalScore
			if decision.IsEmergency && baselineEval == nil {
				telemetryScore = decision.RiskScore
			}
			var anomalyFlag int8
			if factorEval.Level == "HIGH" || telemetryScore >= 60 {
				anomalyFlag = 1
			}
			analysisResult := decision.Reason
			if decision.IsEmergency && baselineEval != nil {
				analysisResult = fmt.Sprintf("Break-Glass 基线评估(score=%d, level=%s): %s", baselineEval.TotalScore, baselineEval.Level, decision.Reason)
			}
			if req.RecordID > 0 {
				analysisResult = fmt.Sprintf("[REC#%d] %s", req.RecordID, analysisResult)
			}
			if runes := []rune(analysisResult); len(runes) > 240 {
				analysisResult = string(runes[:240])
			}
			riskRec := model.RiskRecord{
				AccessRequestID: 0,
				AccessFrequency: freqRisk,
				TimeRisk:        timeRisk,
				BehaviorRisk:    behaviorRisk,
				TotalScore:      telemetryScore,
				AnomalyFlag:     anomalyFlag,
				AnalysisResult:  analysisResult,
				CreatedAt:       e.currentTime(),
			}
			_ = repository.DefaultAuditRepository.CreateRiskRecord(&riskRec)
		}
	}()

	if req.UserID == 0 {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "未提供有效的调用者身份凭证"}, nil
	}

	// 动作 Action 白名单强校验
	action := strings.ToUpper(strings.TrimSpace(req.Action))
	if action == "" {
		action = "VIEW"
	}
	validActions := map[string]bool{
		"VIEW":     true,
		"READ":     true,
		"DOWNLOAD": true,
		"EXAM":     true,
		"AUDIT":    true,
	}
	if !validActions[action] {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: fmt.Sprintf("非法请求动作(%s)，不在安全白名单内", req.Action)}, nil
	}

	userPtr, dbErr := repository.DefaultUserRepository.FindByID(req.UserID)
	if dbErr != nil {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "未找到调用者身份信息"}, nil
	}
	user = *userPtr

	// 校验请求声明角色与用户真实角色一致性，防范客户端角色伪造
	if req.Role != "" && !strings.EqualFold(req.Role, user.Role) {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "角色伪造拦截：请求声明角色与令牌认证角色不一致"}, nil
	}

	if user.Status == "DISABLED" {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "账号已被系统封禁禁用，禁止任何访问操作"}, nil
	}

	// 1. 患者端访问策略 (只允许查阅自己本人的记录，严格防御水平越权 IDOR)
	if user.Role == "patient" {
		if req.RecordID > 0 {
			rec, recErr := repository.DefaultMedicalRepository.FindRecordByID(req.RecordID)
			if recErr != nil {
				return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "目标病历档案不存在"}, nil
			}
			if rec.PatientID != user.ID {
				return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "水平越权拦截(IDOR)：禁止查阅或下载非本人的就诊病历"}, nil
			}
		}
		return &AccessDecision{
			Allowed:         true,
			Decision:        "ALLOWED",
			Reason:          "患者依法享有本人健康医疗数据完整查阅权限",
			AuthorizationOK: true,
			RiskScore:       0,
			RiskLevel:       "LOW",
			RiskEvaluation:  risk.RiskEvaluation{Level: "LOW", TotalScore: 0, SuggestedAction: "DIRECT_ALLOW"},
		}, nil
	}

	// 2. 管理员与监管人员治理边界隔离策略
	if user.Role == "admin" {
		if req.RecordID > 0 || action == "VIEW" || action == "READ" || action == "DOWNLOAD" {
			return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "系统管理权限与临床数据查阅分离：禁止系统管理员直接调阅或下载患者临床隐私明文及附件"}, nil
		}
		return &AccessDecision{
			Allowed:        true,
			Decision:       "ALLOWED",
			Reason:         "管理员系统治理操作核验通过",
			RiskEvaluation: risk.RiskEvaluation{Level: "LOW", TotalScore: 0},
		}, nil
	}

	if user.Role == "supervisor" {
		if action == "DOWNLOAD" || req.Purpose == "FILE_PREVIEW" || req.Purpose == "FILE_DOWNLOAD" {
			return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "监管合规权限控制：监管人员禁止下载临床原始诊疗附件或调阅附件原始数据"}, nil
		}
		// 监管员调阅详情由上层执行脱敏屏蔽
		return &AccessDecision{
			Allowed:        true,
			Decision:       "ALLOWED",
			Reason:         "监管审计治理调阅核验通过（临床数据需脱敏）",
			RiskEvaluation: risk.RiskEvaluation{Level: "LOW", TotalScore: 5},
		}, nil
	}

	// 2.5 医技角色职责隔离兜底拒绝（Fail-Closed，同步拦截存量 doctor JWT 对应的已迁移 technician 账号及 tech_* 医技账号）
	if user.Role == "technician" || req.Role == "technician" || IsTechAccount(user) {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "医技角色职责隔离：仅限使用检验/影像检查工作台及本人回传附件，禁止调阅临床病历"}, nil
	}

	// 3. 医生角色核心访问控制流水线
	if user.Role != "doctor" {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "非法角色身份，系统拒绝访问"}, nil
	}

	if user.Status == "RESTRICTED" && req.IsEmergency {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "该医生已被监管下达惩戒限制，禁止发起 Break-Glass 紧急访问"}, nil
	}

	if req.RecordID == 0 {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "未指定目标医疗记录编号"}, nil
	}

	recordPtr, recErr := repository.DefaultMedicalRepository.FindRecordByID(req.RecordID)
	if recErr != nil {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "目标医疗记录不存在"}, nil
	}
	record = *recordPtr

	// IDOR 校验：若请求同时声明了目标 patient_id，必须与病历记录所归属患者严格一致
	if req.PatientID > 0 && record.PatientID != req.PatientID {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "数据一致性拦截(IDOR)：病历所属患者与请求患者身份不符"}, nil
	}

	// Decision D1 (ABAC 环境属性校验): 医疗机构启停状态核验
	if user.HospitalID > 0 {
		docHosp, hospErr := repository.DefaultUserRepository.FindHospitalByID(user.HospitalID)
		if hospErr != nil {
			if repository.IsRecordNotFound(hospErr) {
				return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "机构状态异常：调阅医生所属医疗机构不存在"}, nil
			}
			return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "机构状态核验异常，为保障安全已拒绝访问"}, fmt.Errorf("核验调阅医生所属医疗机构失败: %w", hospErr)
		}
		if docHosp == nil || docHosp.Status == 0 {
			return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "机构已停用：调阅医生所属医疗机构已暂停接入"}, nil
		}
	}
	if record.HospitalID > 0 {
		recHosp, hospErr2 := repository.DefaultUserRepository.FindHospitalByID(record.HospitalID)
		if hospErr2 != nil {
			if repository.IsRecordNotFound(hospErr2) {
				return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "机构状态异常：目标病历归属医疗机构不存在"}, nil
			}
			return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "机构状态核验异常，为保障安全已拒绝访问"}, fmt.Errorf("核验病历归属医疗机构失败: %w", hospErr2)
		}
		if recHosp == nil || recHosp.Status == 0 {
			return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "机构已停用：目标病历归属医疗机构已暂停接入"}, nil
		}
	}

	// 规则 1: 经治医生对本人开具的病历直接享有调阅放行权限
	if record.DoctorID == user.ID {
		return &AccessDecision{
			Allowed:         true,
			Decision:        "ALLOWED",
			Reason:          "该病历由当前医生本人开具，依法享有直接诊疗与调阅权限，系统直接放行",
			AuthorizationOK: true,
			RiskScore:       0,
			RiskLevel:       "LOW",
			RiskEvaluation:  risk.RiskEvaluation{Level: "LOW", TotalScore: 0, SuggestedAction: "DIRECT_ALLOW"},
		}, nil
	}

	isCrossHospital := user.HospitalID != record.HospitalID
	if user.Status == "RESTRICTED" && isCrossHospital {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "该医生账号已被监管限制跨机构调阅权限"}, nil
	}

	now := e.currentTime()
	// 紧急破窗前置合规核验：24h 内已被患者异议 (OBJECTED) 或监管裁定违规 (CLOSED_VIOLATION) 时，
	// 必须在同院协同 / 常规同意分支之前硬性阻断，防止通过破窗接口绕开异议冷却。
	if req.IsEmergency {
		if blocked, blkErr := repository.DefaultEmergencyRepository.HasRecentObjectedOrViolationEvent(user.ID, record.PatientID, req.RecordID, now.Add(-24*time.Hour)); blkErr != nil {
			eval := e.riskEngine.Evaluate(user.ID, record.PatientID, isCrossHospital, false, true)
			b := e.riskEngine.Evaluate(user.ID, record.PatientID, isCrossHospital, false, false)
			baselineEval = &b
			return &AccessDecision{
				Allowed:        false,
				IsEmergency:    true,
				Decision:       "REJECTED",
				Reason:         "紧急破窗历史合规核验异常，为保障隐私安全已拒绝访问",
				RiskScore:      eval.TotalScore,
				RiskLevel:      eval.Level,
				RiskFactors:    eval.Factors,
				RiskEvaluation: eval,
			}, fmt.Errorf("核查 24h 破窗异议/违规记录失败: %w", blkErr)
		} else if blocked {
			eval := e.riskEngine.Evaluate(user.ID, record.PatientID, isCrossHospital, false, true)
			b := e.riskEngine.Evaluate(user.ID, record.PatientID, isCrossHospital, false, false)
			baselineEval = &b
			return &AccessDecision{
				Allowed:        false,
				IsEmergency:    true,
				Decision:       "REJECTED",
				Reason:         ErrBreakGlassBlockedByObjection.Error(),
				RiskScore:      eval.TotalScore,
				RiskLevel:      eval.Level,
				RiskFactors:    eval.Factors,
				RiskEvaluation: eval,
			}, nil
		}
	}

	auths, authsErr := repository.DefaultAuthPolicyRepository.ListAuthorizations(record.PatientID, "ACTIVE")
	if authsErr != nil {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "授权策略校验异常，为保障隐私安全拒绝访问"}, fmt.Errorf("查询患者有效授权策略失败: %w", authsErr)
	}
	hasConsent, isAllDoctorsConsent := repository.EvaluateConsentInAuthorizations(auths, user.ID, user.HospitalID, req.RecordID, now)

	// 检查是否存在活跃的 SINGLE PRIVATE 隐私锁（存在且未获后续单独同意时，同院协同亦不得越过隐私锁）
	hasActivePrivateLock := repository.HasActivePrivateLockInAuthorizations(auths, req.RecordID, now)

	// 规则 2: 本院科室协同与专家会诊 (ABAC 细粒度判定，统一纳入动态多因子风控评估防绕过；尊重 PRIVATE 隐私锁)
	if !isCrossHospital && (!hasActivePrivateLock || hasConsent) {
		if user.DepartmentID > 0 {
			docDept, deptErr := repository.DefaultUserRepository.FindDepartmentByID(user.DepartmentID)
			if deptErr == nil && docDept != nil && IsSameDepartmentCollab(user, docDept.Name, record) {
				decision, bEval := e.evaluateSameHospitalCollab(user, record, req, auths, hasConsent, hasActivePrivateLock, now, "病历归属当前医生所属医院同科室诊疗协同，经动态风控核验放行")
				baselineEval = bEval
				return decision, nil
			}
		}

		// 同院跨科室专家会诊高级职称放行（同样纳入动态多因子风控防爬取与受限账户监控）
		if !hasConsent {
			isSenior := user.Title == "主任医师" || user.Title == "副主任医师"
			if isSenior {
				decision, bEval := e.evaluateSameHospitalCollab(user, record, req, auths, hasConsent, hasActivePrivateLock, now, "同院跨科室专家会诊协同调阅，经高级职称属性（ABAC）与动态风控核验放行")
				baselineEval = bEval
				return decision, nil
			}
		}
	}

	// 规则 4: 动态多因子风控引擎判定
	eval := e.riskEngine.Evaluate(user.ID, record.PatientID, isCrossHospital, hasConsent, req.IsEmergency)
	if req.IsEmergency {
		b := e.riskEngine.Evaluate(user.ID, record.PatientID, isCrossHospital, hasConsent, false)
		baselineEval = &b
	}

	// 急诊破窗 24h 随访直通 (DOC-01)：在未违规且患者无异议、账号未受限且未达 HIGH 风险时，
	// 优先走急诊 24h 随访通道放行，避免因伴生 AUTH_EMG* 授权落入常规 hasConsent 分支而在夜间 (>30min) 或触发 RULE-F1 时发生 PENDING_CONFIRM 死锁；
	// 若 eval.Level == "HIGH"，仍严格走下方风控拦截。
	if !req.IsEmergency && user.Status != "RESTRICTED" && eval.Level != "HIGH" {
		if hasValidBreakGlassFollowup(user.ID, record.PatientID, req.RecordID, auths, now) {
			return &AccessDecision{
				Allowed:         true,
				IsEmergency:     true,
				Decision:        "ALLOWED",
				Reason:          "已在紧急破窗 24 小时急救与随诊有效期内核准放行 (无患者异议与监管违规)，免重复申请直接放行",
				RiskScore:       eval.TotalScore,
				RiskLevel:       eval.Level,
				RiskFactors:     eval.Factors,
				AuthorizationOK: hasConsent,
				RiskEvaluation:  eval,
			}, nil
		}
	}

	// 分支 A: 具备患者有效授权
	if hasConsent {
		reason := "常规授权有效，动态风险评估为低风险，系统直接放行"
		if isAllDoctorsConsent {
			reason = "患者已将该病历设置为向全体执业医生公开可见，系统核验放行"
		}
		// 解除 MEDIUM 死锁（决策 1）：仅触发 D1/T1/H1（30天观察期）基线因子且无异常行为/受限状态(S1/F1/F2/A1/DB1)时，
		// 若患者近期（30分钟内）刚在线批准或现场密钥解锁了面向该医生的显式授权，则核验放行；HIGH(>=60)仍强制阻断。
		if eval.Level == "MEDIUM" && canWaiveMediumWithExplicitConfirm(eval, isCrossHospital, user.Status) && hasRecentExplicitDoctorConfirm(auths, user.ID, req.RecordID, now) {
			return &AccessDecision{
				Allowed:         true,
				Decision:        "ALLOWED",
				Reason:          "患者近期已完成在线确认或密钥解锁，中风险授权核验放行",
				RiskScore:       eval.TotalScore,
				RiskLevel:       eval.Level,
				RiskFactors:     eval.Factors,
				AuthorizationOK: true,
				RiskEvaluation:  eval,
			}, nil
		}
		return buildConsentedDecision(eval, reason), nil
	}

	if !req.IsEmergency {
		return &AccessDecision{
			Allowed:         false,
			IsEmergency:     false,
			Decision:        "NEED_BREAK_GLASS",
			Reason:          "未取得患者在线授权，若处于急诊抢救或危急场景可申请 Break-Glass 紧急访问",
			RiskScore:       eval.TotalScore,
			RiskLevel:       eval.Level,
			RiskFactors:     eval.Factors,
			NeedBreakGlass:  true,
			AuthorizationOK: false,
			RiskEvaluation:  eval,
		}, nil
	}

	// 分支 C: Break-Glass 24h 异议/违规已在上方常规同意与同院协同之前统一拦截
	return &AccessDecision{
		Allowed:         true,
		IsEmergency:     true,
		Decision:        "BREAK_GLASS_ALLOWED",
		Reason:          "临床急救访问责任声明核验通过，临时放行并生成不可篡改紧急事件单",
		RiskScore:       eval.TotalScore,
		RiskLevel:       eval.Level,
		RiskFactors:     eval.Factors,
		NeedBreakGlass:  false,
		AuthorizationOK: false,
		RiskEvaluation:  eval,
	}, nil
}

// EvaluateAccess 执行统一的权限与紧急访问评估流水线 (兼容旧版调用入口)
func (e *AccessEngine) EvaluateAccess(doctorID, patientID, recordID uint64, isEmergency bool) (*AccessDecision, error) {
	if e == nil {
		return &AccessDecision{Allowed: false, Decision: "REJECTED", Reason: "访问控制引擎未初始化"}, errors.New("access engine is nil")
	}
	return e.Evaluate(AccessRequest{
		UserID:      doctorID,
		Role:        "doctor",
		PatientID:   patientID,
		RecordID:    recordID,
		Action:      "VIEW",
		IsEmergency: isEmergency,
	})
}

// RecordSuccessfulAccess 记录一次真实且成功的病历调阅行为至时间窗口
func (e *AccessEngine) RecordSuccessfulAccess(doctorID, patientID uint64) {
	if e == nil || e.riskEngine == nil {
		return
	}
	e.riskEngine.RecordSuccessfulAccess(doctorID, patientID)
}

func (e *AccessEngine) evaluateSameHospitalCollab(
	user model.User,
	record model.MedicalRecord,
	req AccessRequest,
	auths []model.Authorization,
	hasConsent bool,
	hasActivePrivateLock bool,
	now time.Time,
	allowReason string,
) (*AccessDecision, *risk.RiskEvaluation) {
	eval := e.riskEngine.Evaluate(user.ID, record.PatientID, false, true, req.IsEmergency)
	var baselineEval *risk.RiskEvaluation
	if req.IsEmergency {
		b := e.riskEngine.Evaluate(user.ID, record.PatientID, false, true, false)
		baselineEval = &b
	}
	if !req.IsEmergency && eval.Level == "MEDIUM" {
		if user.Status != "RESTRICTED" && hasValidBreakGlassFollowup(user.ID, record.PatientID, req.RecordID, auths, now) {
			return &AccessDecision{
				Allowed:         true,
				IsEmergency:     true,
				Decision:        "ALLOWED",
				Reason:          "已在紧急破窗 24 小时急救与随诊有效期内核准放行 (无患者异议与监管违规)，免重复申请直接放行",
				RiskScore:       eval.TotalScore,
				RiskLevel:       eval.Level,
				RiskFactors:     eval.Factors,
				AuthorizationOK: hasConsent,
				RiskEvaluation:  eval,
			}, baselineEval
		}
		if !hasActivePrivateLock && isOnlyRestrictedStatusMedium(eval) {
			return &AccessDecision{
				Allowed:         true,
				Decision:        "ALLOWED",
				Reason:          "本院非私密协同诊疗放行（受限状态仅限制跨院与紧急破窗，当前无其他异常风控因子）",
				RiskScore:       eval.TotalScore,
				RiskLevel:       eval.Level,
				RiskFactors:     eval.Factors,
				AuthorizationOK: hasConsent,
				RiskEvaluation:  eval,
			}, baselineEval
		}
		if canWaiveMediumWithExplicitConfirm(eval, false, user.Status) && hasRecentExplicitDoctorConfirm(auths, user.ID, req.RecordID, now) {
			return &AccessDecision{
				Allowed:         true,
				Decision:        "ALLOWED",
				Reason:          "患者近期已完成在线确认或密钥解锁，本院协同风控核验放行",
				RiskScore:       eval.TotalScore,
				RiskLevel:       eval.Level,
				RiskFactors:     eval.Factors,
				AuthorizationOK: hasConsent,
				RiskEvaluation:  eval,
			}, baselineEval
		}
	}
	return buildConsentedDecision(eval, allowReason), baselineEval
}

func buildConsentedDecision(eval risk.RiskEvaluation, allowReason string) *AccessDecision {
	switch eval.Level {
	case "LOW":
		return &AccessDecision{
			Allowed:         true,
			Decision:        "ALLOWED",
			Reason:          allowReason,
			RiskScore:       eval.TotalScore,
			RiskLevel:       eval.Level,
			RiskFactors:     eval.Factors,
			AuthorizationOK: true,
			RiskEvaluation:  eval,
		}
	case "EMERGENCY":
		return &AccessDecision{
			Allowed:         true,
			IsEmergency:     true,
			Decision:        "BREAK_GLASS_ALLOWED",
			Reason:          "临床急救访问责任声明核验通过，临时放行并生成不可篡改紧急事件单",
			RiskScore:       eval.TotalScore,
			RiskLevel:       eval.Level,
			RiskFactors:     eval.Factors,
			AuthorizationOK: true,
			RiskEvaluation:  eval,
		}
	case "MEDIUM":
		return &AccessDecision{
			Allowed:         false,
			Decision:        "PENDING_CONFIRM",
			Reason:          "检测到中风险操作，等待患者在线确认二次授权",
			RiskScore:       eval.TotalScore,
			RiskLevel:       eval.Level,
			RiskFactors:     eval.Factors,
			AuthorizationOK: true,
			RiskEvaluation:  eval,
		}
	default:
		return &AccessDecision{
			Allowed:         false,
			Decision:        "REJECTED",
			Reason:          "高风险异常调阅，系统安全规则拦截阻断",
			RiskScore:       eval.TotalScore,
			RiskLevel:       eval.Level,
			RiskFactors:     eval.Factors,
			AuthorizationOK: true,
			RiskEvaluation:  eval,
		}
	}
}

// IsTechAccount 判断账号是否属于医技/检验账号（兼容存量 role="doctor" 但用户名/工号为 tech_/TECH* 的账号）
func IsTechAccount(u model.User) bool {
	if strings.EqualFold(strings.TrimSpace(u.Role), "technician") {
		return true
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(u.Username)), "tech_") {
		return true
	}
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(u.UserNo)), "TECH") {
		return true
	}
	return false
}

// canWaiveMediumWithExplicitConfirm 判定 MEDIUM 风险是否允许被 30 分钟内的患者显式确认或密钥解锁豁免：
// 1. HIGH (>=60) 绝不允许豁免；
// 2. 跨院场景下 RESTRICTED 医生绝不允许豁免（决策 1 红线）；
// 3. 仅允许触发规则为 {RULE-D1, RULE-T1, RULE-H1} 子集（严禁豁免 S1/F1/F2/A1/DB1）。
func canWaiveMediumWithExplicitConfirm(eval risk.RiskEvaluation, isCrossHospital bool, doctorStatus string) bool {
	if eval.Level != "MEDIUM" {
		return false
	}
	if isCrossHospital && doctorStatus == "RESTRICTED" {
		return false
	}
	for _, f := range eval.Factors {
		if !f.Triggered {
			continue
		}
		switch f.RuleID {
		case "RULE-D1", "RULE-T1", "RULE-H1":
		default:
			return false
		}
	}
	return true
}

// isOnlyRestrictedStatusMedium 判定是否仅因 RULE-S1（RESTRICTED 受限状态）单独触发 MEDIUM 风险（用于本院非私密协同免死锁）
func isOnlyRestrictedStatusMedium(eval risk.RiskEvaluation) bool {
	if eval.Level != "MEDIUM" {
		return false
	}
	triggered := 0
	for _, f := range eval.Factors {
		if !f.Triggered {
			continue
		}
		triggered++
		if f.RuleID != "RULE-S1" {
			return false
		}
	}
	return triggered > 0
}

func hasRecentExplicitDoctorConfirm(auths []model.Authorization, doctorID, recordID uint64, now time.Time) bool {
	const confirmWindow = 30 * time.Minute
	var latestPriv *model.Authorization
	for _, a := range auths {
		if a.ScopeType == "SINGLE" && a.RecordID == recordID && a.AuthTargetType == "PRIVATE" && a.IsActiveAt(now) {
			copyA := a
			if latestPriv == nil || repository.IsAuthorizationNewerThan(copyA, *latestPriv) {
				latestPriv = &copyA
			}
		}
	}
	for _, a := range auths {
		if !a.IsActiveAt(now) {
			continue
		}
		if a.AuthTargetType != "DOCTOR" || a.AuthTargetID != doctorID {
			continue
		}
		if a.ScopeType == "SINGLE" {
			if a.RecordID != recordID {
				continue
			}
			if latestPriv != nil && !repository.IsAuthorizationNewerThan(a, *latestPriv) {
				continue
			}
		} else if a.ScopeType == "ALL" {
			if latestPriv != nil {
				if !strings.HasPrefix(a.AuthNo, "AUTH-KEY-ALL-") || !repository.IsAuthorizationNewerThan(a, *latestPriv) {
					continue
				}
			}
		} else {
			continue
		}
		if a.CreatedAt.IsZero() {
			continue
		}
		age := now.Sub(a.CreatedAt)
		if age >= -1*time.Minute && age <= confirmWindow {
			return true
		}
	}
	return false
}

// IsSameDepartmentCollab DD-02 公共同科室协同判定（收敛 access_engine / medical_query / ai_diagnostic 三处）：
//   1. 必须归属同一医疗机构 (doctor.HospitalID > 0 && doctor.HospitalID == record.HospitalID)；
//   2. 医生必须归属明确专科 (doctor.DepartmentID > 0)，彻底取消 DepartmentID == 0 通配；
//   3. 严禁默认兜底科室 "综合门诊" 或空字符串 "" 免授权协同（无论 DepartmentID 是否填充，均须患者授权）；
//   4. 若病历已可靠持久化 record.DepartmentID > 0，则严格按 ID 精确比对，禁止仅凭科室名称字符串授权；
//   5. 兼容未回填 DepartmentID 的存量明确专科病历（record.DepartmentID == 0）：仅当双方均为非空、非"综合门诊"的明确专科且名称一致时协同放行。
func IsSameDepartmentCollab(doctor model.User, doctorDeptName string, record model.MedicalRecord) bool {
	if doctor.HospitalID == 0 || doctor.HospitalID != record.HospitalID {
		return false
	}
	if doctor.DepartmentID == 0 {
		return false
	}
	recDeptName := strings.TrimSpace(record.DepartmentName)
	docDeptName := strings.TrimSpace(doctorDeptName)
	if recDeptName == "综合门诊" || docDeptName == "综合门诊" {
		return false
	}
	if record.DepartmentID > 0 {
		return doctor.DepartmentID == record.DepartmentID
	}
	if recDeptName == "" || docDeptName == "" {
		return false
	}
	return docDeptName == recDeptName
}

// resolveRecordDepartmentID 在新写入病历时按 DD-02 顺带回填可靠的 record.DepartmentID（不改表结构，不将默认 "综合门诊" 映射为专科 ID）
func resolveRecordDepartmentID(doctor model.User, departmentName string) uint64 {
	name := strings.TrimSpace(departmentName)
	if name == "" || name == "综合门诊" || doctor.DepartmentID == 0 {
		return 0
	}
	dept, err := repository.DefaultUserRepository.FindDepartmentByID(doctor.DepartmentID)
	if err == nil && dept != nil && strings.TrimSpace(dept.Name) == name {
		return doctor.DepartmentID
	}
	return 0
}

// hasValidBreakGlassFollowup 校验 24h 破窗随访通道是否仍严格有效 (PAT-04)：
// 必须同时满足：
// 1) 存在 24h 内未违规(CLOSED_VIOLATION)、未被患者异议(OBJECTED)的破窗事件；
// 2) 对应的 AUTH_EMG* 临时授权仍为 ACTIVE 且在有效期内（患者手动撤销即刻失效）；
// 3) 不存在比该破窗事件更新（priv.CreatedAt.After(emg.CreatedAt)）的 SINGLE PRIVATE 隐私锁。
func hasValidBreakGlassFollowup(doctorID, patientID, recordID uint64, activeAuths []model.Authorization, now time.Time) bool {
	pastEmg, emgErr := repository.DefaultEmergencyRepository.FindRecentActiveEvent(doctorID, patientID, recordID, now.Add(-24*time.Hour))
	if emgErr != nil || pastEmg == nil {
		return false
	}
	hasActiveEmgAuth := false
	for _, a := range activeAuths {
		if !a.IsActiveAt(now) {
			continue
		}
		if a.ScopeType == "SINGLE" && a.RecordID == recordID && a.AuthTargetType == "PRIVATE" {
			if a.CreatedAt.After(pastEmg.CreatedAt) {
				return false
			}
		}
		if strings.HasPrefix(a.AuthNo, "AUTH_EMG") &&
			a.AuthTargetType == "DOCTOR" &&
			a.AuthTargetID == doctorID &&
			a.RecordID == recordID {
			hasActiveEmgAuth = true
		}
	}
	return hasActiveEmgAuth
}
