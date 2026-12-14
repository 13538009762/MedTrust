package risk

import (
	"errors"
	"sync"
	"testing"
	"time"
)

type mockHistoryProvider struct {
	recentCount      int
	distinctPatients int
	violations       int
	doctorStatus     string
}

func (m *mockHistoryProvider) GetRecentAccessCount(doctorID, patientID uint64, duration time.Duration) int {
	return m.recentCount
}

func (m *mockHistoryProvider) GetDistinctPatientsAccessed(doctorID uint64, duration time.Duration) int {
	return m.distinctPatients
}

func (m *mockHistoryProvider) GetHistoricalViolationCount(doctorID uint64, days int) int {
	return m.violations
}

func (m *mockHistoryProvider) GetDoctorStatus(doctorID uint64) string {
	if m.doctorStatus == "" {
		return "NORMAL"
	}
	return m.doctorStatus
}

func TestEvaluate_EmergencyBreakGlass(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	eval := engine.Evaluate(1, 100, true, false, true)

	if eval.Level != "EMERGENCY" {
		t.Fatalf("预期紧急访问 Level 为 EMERGENCY，实际为: %s", eval.Level)
	}
	if eval.Strategy != "BREAK_GLASS_EXEMPTION" {
		t.Fatalf("预期策略为 BREAK_GLASS_EXEMPTION，实际为: %s", eval.Strategy)
	}
	if eval.SuggestedAction != "NEED_BREAK_GLASS" {
		t.Fatalf("预期建议动作为 NEED_BREAK_GLASS，实际为: %s", eval.SuggestedAction)
	}
	if eval.TotalScore != 0 {
		t.Fatalf("预期急诊免评分 TotalScore=0，实际为: %d", eval.TotalScore)
	}
}

func TestEvaluate_BaselineLowRisk(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	// 本院、有授权、非紧急
	eval := engine.Evaluate(1, 100, false, true, false)

	// 非工作时间可能 +20，但在无其他扣分下 score 仍然 <= 20 < 30 (LOW)
	if eval.TotalScore >= 30 {
		t.Fatalf("基准低风险评分超出预期: %d", eval.TotalScore)
	}
	if eval.Level != "LOW" {
		t.Fatalf("预期等级为 LOW，实际为: %s", eval.Level)
	}
	if eval.SuggestedAction != "DIRECT_ALLOW" {
		t.Fatalf("预期动作为 DIRECT_ALLOW，实际为: %s", eval.SuggestedAction)
	}
}

func TestEvaluate_CrossHospitalAndNoConsent(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	// 跨院 (+15), 无授权 (+30) -> 基础分至少 45 (MEDIUM 或 HIGH)
	eval := engine.Evaluate(1, 100, true, false, false)

	if eval.TotalScore < 45 {
		t.Fatalf("预期跨院且无授权总分至少 45 分，实际为: %d", eval.TotalScore)
	}
	if eval.Level == "LOW" {
		t.Fatalf("预期非低风险，实际为: %s", eval.Level)
	}
	if eval.SuggestedAction != "NEED_PATIENT_CONFIRM" && eval.SuggestedAction != "REJECT_AND_ALARM" {
		t.Fatalf("预期动作为 NEED_PATIENT_CONFIRM 或 REJECT_AND_ALARM，实际为: %s", eval.SuggestedAction)
	}
}

func TestEvaluate_HighFrequencyRULE_F1(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	base := time.Date(2026, 5, 10, 14, 0, 0, 0, getShanghaiLocation())
	now := base
	engine.SetClock(func() time.Time { return now })
	doctorID := uint64(10)
	patientID := uint64(20)

	// 模拟 5 分钟内 3 次间隔超过 30s 子资源去重窗口的独立调阅
	engine.RecordSuccessfulAccess(doctorID, patientID)
	now = base.Add(40 * time.Second)
	engine.RecordSuccessfulAccess(doctorID, patientID)
	now = base.Add(80 * time.Second)
	engine.RecordSuccessfulAccess(doctorID, patientID)

	eval := engine.Evaluate(doctorID, patientID, false, true, false)
	foundF1 := false
	for _, f := range eval.Factors {
		if f.RuleID == "RULE-F1" && f.Triggered {
			foundF1 = true
			if f.Score != 25 {
				t.Fatalf("RULE-F1 评分不符，预期 25，实际: %d", f.Score)
			}
			break
		}
	}
	if !foundF1 {
		t.Fatalf("预期触发 RULE-F1 高频规则，但未触发")
	}
}

func TestEvaluate_DistinctPatientsBurstRULE_F2(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	doctorID := uint64(10)

	// 模拟调阅 5 个不同患者
	for p := uint64(1); p <= 5; p++ {
		engine.RecordSuccessfulAccess(doctorID, p)
	}

	eval := engine.Evaluate(doctorID, 1, false, true, false)
	foundF2 := false
	for _, f := range eval.Factors {
		if f.RuleID == "RULE-F2" && f.Triggered {
			foundF2 = true
			if f.Score != 20 {
				t.Fatalf("RULE-F2 评分不符，预期 20，实际: %d", f.Score)
			}
			break
		}
	}
	if !foundF2 {
		t.Fatalf("预期触发 RULE-F2 批量多患者调阅规则，但未触发")
	}
}

func TestEvaluate_PersistentHistoryProviderRules(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	mock := &mockHistoryProvider{
		violations:   2,
		doctorStatus: "RESTRICTED",
	}
	engine.SetHistoryProvider(mock)

	eval := engine.Evaluate(10, 20, false, true, false)

	foundH1 := false
	foundS1 := false
	for _, f := range eval.Factors {
		if f.RuleID == "RULE-H1" && f.Triggered {
			foundH1 = true
			if f.Score != 35 {
				t.Fatalf("RULE-H1 评分不符: got %d, want 35", f.Score)
			}
		}
		if f.RuleID == "RULE-S1" && f.Triggered {
			foundS1 = true
			if f.Score != 30 {
				t.Fatalf("RULE-S1 评分不符: got %d, want 30", f.Score)
			}
		}
	}

	if !foundH1 {
		t.Fatalf("预期持久化历史违规触发 RULE-H1，但未触发")
	}
	if !foundS1 {
		t.Fatalf("预期医生受限状态触发 RULE-S1，但未触发")
	}

	// 历史违规(35) + 受限状态(30) = 65 >= 60 (HIGH)
	if eval.Level != "HIGH" {
		t.Fatalf("预期风险等级为 HIGH，实际为: %s", eval.Level)
	}
	if eval.SuggestedAction != "REJECT_AND_ALARM" {
		t.Fatalf("预期建议动作为 REJECT_AND_ALARM，实际为: %s", eval.SuggestedAction)
	}
}

func TestEvaluate_ClampingMaxScore(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	mock := &mockHistoryProvider{
		violations:   3,
		doctorStatus: "RESTRICTED",
	}
	engine.SetHistoryProvider(mock)

	// 跨院(+15) + 无授权(+30) + 历史违规(+35) + 受限(+30) > 100
	eval := engine.Evaluate(10, 20, true, false, false)
	if eval.TotalScore != 100 {
		t.Fatalf("风险总分未做 100 分封顶截断: %d", eval.TotalScore)
	}
	if eval.Level != "HIGH" {
		t.Fatalf("满分风险等级应为 HIGH")
	}
}

func TestRecordSuccessfulAccess_RespectsClock(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	base := time.Date(2026, 5, 10, 14, 0, 0, 0, time.Local)
	now := base
	engine.SetClock(func() time.Time { return now })

	// 在模拟时钟 14:00 起间隔 >30s 连续记录 3 次独立成功访问（若未同步 nowFunc 会写入当前系统时间导致窗口错乱）
	engine.RecordSuccessfulAccess(99, 1001)
	now = base.Add(35 * time.Second)
	engine.RecordSuccessfulAccess(99, 1001)
	now = base.Add(70 * time.Second)
	engine.RecordSuccessfulAccess(99, 1001)

	eval1 := engine.Evaluate(99, 1001, false, true, false)
	if eval1.TotalScore != 25 {
		t.Fatalf("模拟时钟同窗口内预期触发 RULE-F1 (+25), 实际=%d factors=%+v", eval1.TotalScore, eval1.Factors)
	}

	// 时钟推进 7 分钟 (>5 分钟窗口)，同患者高频应过期清零
	now = base.Add(7 * time.Minute)
	eval2 := engine.Evaluate(99, 1001, false, true, false)
	if eval2.TotalScore != 0 {
		t.Fatalf("模拟时钟推进 6 分钟后 RULE-F1 应过期, 实际=%d", eval2.TotalScore)
	}
}

type blockingHistoryProvider struct {
	entered chan struct{}
	release chan struct{}
}

func (b *blockingHistoryProvider) GetRecentAccessCount(doctorID, patientID uint64, duration time.Duration) int {
	select {
	case <-b.entered:
	default:
		close(b.entered)
	}
	<-b.release
	return 0
}

func (b *blockingHistoryProvider) GetDistinctPatientsAccessed(doctorID uint64, duration time.Duration) int {
	return 0
}

func (b *blockingHistoryProvider) GetHistoricalViolationCount(doctorID uint64, days int) int {
	return 0
}

func (b *blockingHistoryProvider) GetDoctorStatus(doctorID uint64) string {
	return "NORMAL"
}

func TestEvaluate_DoesNotHoldLockAcrossHistoryProvider(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	provider := &blockingHistoryProvider{
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	engine.SetHistoryProvider(provider)

	evalDone := make(chan RiskEvaluation, 1)
	go func() {
		evalDone <- engine.Evaluate(1, 2, false, true, false)
	}()

	// 等待 Evaluate 进入外部 DB Provider 查询阶段
	<-provider.entered

	// 若 Evaluate 仍持有 e.mu 锁，此处调用 RecordSuccessfulAccess 将发生阻塞死锁
	recDone := make(chan struct{})
	go func() {
		engine.RecordSuccessfulAccess(3, 4)
		close(recDone)
	}()

	select {
	case <-recDone:
	case <-time.After(1 * time.Second):
		close(provider.release)
		t.Fatalf("Evaluate 在调用 HistoryProvider 期间未释放互斥锁，阻塞了 RecordSuccessfulAccess")
	}

	close(provider.release)
	<-evalDone
}

func BenchmarkRiskEvaluate(b *testing.B) {
	engine := NewRiskEngine(30, 60)
	for i := uint64(1); i <= 10; i++ {
		engine.RecordSuccessfulAccess(1, i)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = engine.Evaluate(1, 2, true, false, false)
	}
}

type failingHistoryProvider struct {
	err error
}

func (f *failingHistoryProvider) GetRecentAccessCount(doctorID, patientID uint64, duration time.Duration) int {
	return 0
}
func (f *failingHistoryProvider) GetDistinctPatientsAccessed(doctorID uint64, duration time.Duration) int {
	return 0
}
func (f *failingHistoryProvider) GetHistoricalViolationCount(doctorID uint64, days int) int {
	return 0
}
func (f *failingHistoryProvider) GetDoctorStatus(doctorID uint64) string {
	return "NORMAL"
}
func (f *failingHistoryProvider) GetRecentAccessCountErr(doctorID, patientID uint64, duration time.Duration) (int, error) {
	return 0, f.err
}
func (f *failingHistoryProvider) GetDistinctPatientsAccessedErr(doctorID uint64, duration time.Duration) (int, error) {
	return 0, f.err
}
func (f *failingHistoryProvider) GetHistoricalViolationCountErr(doctorID uint64, days int) (int, error) {
	return 0, f.err
}

// TestRisk_Task6_SubResourceDedupWithin30s 验证 30s 内打开单病历+院感+多附件共 5 次子资源加载仅计 1 次就诊调阅，不触发 RULE-F1 自锁；
// 超过 30s 间隔的 3 次独立就诊则正确触发 RULE-F1。
func TestRisk_Task6_SubResourceDedupWithin30s(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	base := time.Date(2026, 6, 10, 14, 0, 0, 0, getShanghaiLocation())
	now := base
	engine.SetClock(func() time.Time { return now })

	doctorID := uint64(101)
	patientID := uint64(202)

	// 模拟打开 1 份跨院已授权病历并发触发 5 个子资源接口（详情+院感+2张影像+验真），均在 15s 内
	offsets := []time.Duration{0, 1 * time.Second, 3 * time.Second, 8 * time.Second, 15 * time.Second}
	for _, off := range offsets {
		now = base.Add(off)
		engine.RecordSuccessfulAccess(doctorID, patientID)
	}

	eval1 := engine.Evaluate(doctorID, patientID, true, true, false)
	if eval1.Level != "LOW" || eval1.TotalScore != 15 {
		t.Fatalf("【Task 6 漏洞】30s 内 5 次同患者子资源加载误触发高频自锁: score=%d level=%s rules=%v", eval1.TotalScore, eval1.Level, eval1.RulesFired)
	}

	// 推进时钟模拟第 2 次、第 3 次独立就诊（间隔 > 30s）
	now = base.Add(40 * time.Second)
	engine.RecordSuccessfulAccess(doctorID, patientID)
	now = base.Add(80 * time.Second)
	engine.RecordSuccessfulAccess(doctorID, patientID)

	eval3 := engine.Evaluate(doctorID, patientID, true, true, false)
	if eval3.TotalScore != 40 || eval3.Level != "MEDIUM" {
		t.Fatalf("3 次间隔 >30s 的独立就诊应触发 RULE-F1 (+25) -> 总分 40 MEDIUM, 实际 score=%d level=%s rules=%v", eval3.TotalScore, eval3.Level, eval3.RulesFired)
	}
}

// TestRisk_Task6_DBErrorConservativeScore 验证底层风控历史 DB 查询异常时保守加分（Fail-Safe），绝不静默 0 分放行
func TestRisk_Task6_DBErrorConservativeScore(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	daytime := time.Date(2026, 6, 10, 14, 0, 0, 0, getShanghaiLocation())
	engine.SetClock(func() time.Time { return daytime })
	engine.SetHistoryProvider(&failingHistoryProvider{err: errors.New("mysql connection refused")})

	eval := engine.Evaluate(101, 202, false, true, false)
	if eval.TotalScore < 30 || eval.Level == "LOW" {
		t.Fatalf("【Task 6 漏洞】DB 异常时风控未保守加分: score=%d level=%s rules=%v", eval.TotalScore, eval.Level, eval.RulesFired)
	}
}

// TestRisk_Task6_PerDoctorShardingConcurrency 验证按医生分片窗口在高并发读写下无数据竞争且相互隔离
func TestRisk_Task6_PerDoctorShardingConcurrency(t *testing.T) {
	engine := NewRiskEngine(30, 60)
	base := time.Date(2026, 6, 10, 14, 0, 0, 0, getShanghaiLocation())
	engine.SetClock(func() time.Time { return base })

	var wg sync.WaitGroup
	for d := uint64(1); d <= 16; d++ {
		wg.Add(1)
		go func(docID uint64) {
			defer wg.Done()
			for p := uint64(1); p <= 6; p++ {
				engine.RecordSuccessfulAccess(docID, p)
				_ = engine.Evaluate(docID, p, false, true, false)
			}
		}(d)
	}
	wg.Wait()

	// 医生 1 调阅 6 名患者应触发 RULE-F2；未调阅任何患者的医生 999 仍为 0 分
	if eval := engine.Evaluate(999, 1, false, true, false); eval.TotalScore != 0 {
		t.Fatalf("医生分片隔离失效: doctor 999 score=%d", eval.TotalScore)
	}
}
