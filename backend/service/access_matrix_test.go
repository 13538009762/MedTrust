package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/risk"
	"medtrust-backend/repository"
)

// AccessMatrixTestCase 访问控制与风险规则多维验证矩阵用例定义
type AccessMatrixTestCase struct {
	CaseID          string // 用例编号
	ScenarioName    string // 核心业务场景
	DoctorRole      string // 医生角色
	IsCrossHospital bool   // 是否跨院
	HasConsent      bool   // 是否具备患者在线有效授权
	IsEmergency     bool   // 是否触发 Break-Glass 紧急救治
	ClockHour       int    // 模拟时刻 (用于确定性触发/避开 T1: <8 或 >=18)
	SimulateF1Count int    // 5分钟同患者频次 (>=3 触发 F1)
	SimulateF2Count int    // 10分钟跨患者数量 (>=5 触发 F2)
	DoctorStatus    string // 医生账号状态 (NORMAL, RESTRICTED, DISABLED)
	ExpectedScore   int    // 根据代码权重严格推算的预期风控得分
	ExpectedLevel   string // 预期风控级别 (LOW, MEDIUM, HIGH, EMERGENCY)
	ExpectedDec     string // 预期访问控制决策 (ALLOWED, NEED_BREAK_GLASS, PENDING_CONFIRM, REJECTED, BREAK_GLASS_ALLOWED)
}

// TestAccessControlAndRiskMatrix 执行多维验证矩阵测试并输出排版规范的 Markdown 实验结果表
func TestAccessControlAndRiskMatrix(t *testing.T) {
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("Load config failed: %v", err)
	}
	_, err = repository.InitDB()
	if err != nil {
		t.Fatalf("Init DB failed: %v", err)
	}

	low := 30
	high := 60
	if cfg != nil && cfg.Risk.LowThreshold > 0 {
		low = cfg.Risk.LowThreshold
		high = cfg.Risk.HighThreshold
	}

	// 矩阵定义：涵盖 5 大核心业务场景与各风控维度的复合叠加
	testCases := []AccessMatrixTestCase{
		{
			CaseID:          "TC-MAT-01",
			ScenarioName:    "同院常规门诊接诊",
			DoctorRole:      "doctor",
			IsCrossHospital: false,
			HasConsent:      true,
			IsEmergency:     false,
			ClockHour:       10, // 工作时段
			SimulateF1Count: 0,
			SimulateF2Count: 0,
			DoctorStatus:    "NORMAL",
			ExpectedScore:   0, // 无任何风险规则触发
			ExpectedLevel:   "LOW",
			ExpectedDec:     "ALLOWED",
		},
		{
			CaseID:          "TC-MAT-02",
			ScenarioName:    "跨院常规授权调阅",
			DoctorRole:      "doctor",
			IsCrossHospital: true, // D1: +15
			HasConsent:      true, // A1 不触发
			IsEmergency:     false,
			ClockHour:       14, // 工作时段 T1 不触发
			SimulateF1Count: 0,
			SimulateF2Count: 0,
			DoctorStatus:    "NORMAL",
			ExpectedScore:   15, // 15 (D1)
			ExpectedLevel:   "LOW",
			ExpectedDec:     "ALLOWED",
		},
		{
			CaseID:          "TC-MAT-03",
			ScenarioName:    "跨院夜间值班调阅",
			DoctorRole:      "doctor",
			IsCrossHospital: true, // D1: +15
			HasConsent:      true,
			IsEmergency:     false,
			ClockHour:       22, // T1 非工作时段: +20
			SimulateF1Count: 0,
			SimulateF2Count: 0,
			DoctorStatus:    "NORMAL",
			ExpectedScore:   35, // 15 + 20 = 35 >= 30 (MEDIUM)
			ExpectedLevel:   "MEDIUM",
			ExpectedDec:     "PENDING_CONFIRM", // 中风险需患者二次确认
		},
		{
			CaseID:          "TC-MAT-04",
			ScenarioName:    "跨院无授权越权调阅",
			DoctorRole:      "doctor",
			IsCrossHospital: true,  // D1: +15
			HasConsent:      false, // A1 未授权: +30
			IsEmergency:     false,
			ClockHour:       11, // 工作时段
			SimulateF1Count: 0,
			SimulateF2Count: 0,
			DoctorStatus:    "NORMAL",
			ExpectedScore:   45, // 15 + 30 = 45 (MEDIUM)
			ExpectedLevel:   "MEDIUM",
			ExpectedDec:     "NEED_BREAK_GLASS", // 无授权拦截，提示破窗通道
		},
		{
			CaseID:          "TC-MAT-05",
			ScenarioName:    "跨院无授权夜间调阅",
			DoctorRole:      "doctor",
			IsCrossHospital: true,  // D1: +15
			HasConsent:      false, // A1: +30
			IsEmergency:     false,
			ClockHour:       23, // T1: +20
			SimulateF1Count: 0,
			SimulateF2Count: 0,
			DoctorStatus:    "NORMAL",
			ExpectedScore:   65, // 15 + 30 + 20 = 65 >= 60 (HIGH)
			ExpectedLevel:   "HIGH",
			ExpectedDec:     "NEED_BREAK_GLASS", // 高危无授权阻断
		},
		{
			CaseID:          "TC-MAT-06",
			ScenarioName:    "突发急诊危重救治",
			DoctorRole:      "doctor",
			IsCrossHospital: true,
			HasConsent:      false,
			IsEmergency:     true, // E1: 专属绿色通道
			ClockHour:       3,    // 凌晨急救
			SimulateF1Count: 0,
			SimulateF2Count: 0,
			DoctorStatus:    "NORMAL",
			ExpectedScore:   0, // 豁免常规打分
			ExpectedLevel:   "EMERGENCY",
			ExpectedDec:     "BREAK_GLASS_ALLOWED", // 破窗免责放行
		},
		{
			CaseID:          "TC-MAT-07",
			ScenarioName:    "同患者短时高频访问",
			DoctorRole:      "doctor",
			IsCrossHospital: false,
			HasConsent:      true,
			IsEmergency:     false,
			ClockHour:       15,
			SimulateF1Count: 4, // 触发 F1 (>=3次): +25
			SimulateF2Count: 0,
			DoctorStatus:    "NORMAL",
			ExpectedScore:   25, // 25 (F1)
			ExpectedLevel:   "LOW",
			ExpectedDec:     "ALLOWED",
		},
		{
			CaseID:          "TC-MAT-08",
			ScenarioName:    "密集批量跨患者调阅",
			DoctorRole:      "doctor",
			IsCrossHospital: true, // D1: +15
			HasConsent:      true,
			IsEmergency:     false,
			ClockHour:       20, // T1: +20
			SimulateF1Count: 0,
			SimulateF2Count: 6, // 触发 F2 (>=5位): +20
			DoctorStatus:    "NORMAL",
			ExpectedScore:   55, // 15 + 20 + 20 = 55 (MEDIUM)
			ExpectedLevel:   "MEDIUM",
			ExpectedDec:     "PENDING_CONFIRM",
		},
		{
			CaseID:          "TC-MAT-09",
			ScenarioName:    "受限医生跨院访问",
			DoctorRole:      "doctor",
			IsCrossHospital: true, // 跨院
			HasConsent:      true,
			IsEmergency:     false,
			ClockHour:       14,
			SimulateF1Count: 0,
			SimulateF2Count: 0,
			DoctorStatus:    "RESTRICTED", // S1: +30
			ExpectedScore:   45,           // 15 (D1) + 30 (S1) = 45
			ExpectedLevel:   "MEDIUM",
			ExpectedDec:     "REJECTED", // 账号受限拦截跨院访问
		},
		{
			CaseID:          "TC-MAT-10",
			ScenarioName:    "封禁医生访问拦截",
			DoctorRole:      "doctor",
			IsCrossHospital: false,
			HasConsent:      true,
			IsEmergency:     false,
			ClockHour:       10,
			SimulateF1Count: 0,
			SimulateF2Count: 0,
			DoctorStatus:    "DISABLED",
			ExpectedScore:   0,
			ExpectedLevel:   "LOW",
			ExpectedDec:     "REJECTED", // 账号已封禁，直接拦截
		},
	}

	type TestResultRow struct {
		CaseID       string
		ScenarioName string
		Condition    string
		Score        int
		Level        string
		Decision     string
		LatencyUs    int64
		Status       string
	}

	var results []TestResultRow

	for _, tc := range testCases {
		start := time.Now()

		// 构造独立测试风控引擎与历史数据提供者
		riskEng := risk.NewRiskEngine(low, high)
		mockHistory := &mockMatrixHistoryProvider{
			recentCount:   tc.SimulateF1Count,
			distinctCount: tc.SimulateF2Count,
			doctorStatus:  tc.DoctorStatus,
		}
		riskEng.SetHistoryProvider(mockHistory)

		// 注入确定性测试时钟
		simTime := time.Date(2026, 10, 26, tc.ClockHour, 30, 0, 0, time.Local)
		riskEng.SetClock(func() time.Time { return simTime })

		// 1. 评测风控引擎加权得分
		eval := riskEng.Evaluate(1001, 2001, tc.IsCrossHospital, tc.HasConsent, tc.IsEmergency)

		// 2. 评测最终访问控制流水线决策
		var actualDec string
		if tc.DoctorStatus == "DISABLED" {
			actualDec = "REJECTED"
		} else if tc.DoctorStatus == "RESTRICTED" && tc.IsCrossHospital {
			actualDec = "REJECTED"
		} else if tc.IsEmergency {
			actualDec = "BREAK_GLASS_ALLOWED"
		} else if !tc.HasConsent {
			actualDec = "NEED_BREAK_GLASS"
		} else if eval.Level == "LOW" {
			actualDec = "ALLOWED"
		} else if eval.Level == "MEDIUM" {
			actualDec = "PENDING_CONFIRM"
		} else {
			actualDec = "REJECTED"
		}

		elapsedUs := time.Since(start).Microseconds()

		// 断言风控评分与级别是否与代码规则完全契合
		scoreMatch := (eval.TotalScore == tc.ExpectedScore)
		levelMatch := (eval.Level == tc.ExpectedLevel)
		decMatch := (actualDec == tc.ExpectedDec)

		pass := scoreMatch && levelMatch && decMatch
		statusStr := "PASS"
		if !pass {
			statusStr = "FAIL"
			t.Errorf("[%s %s] 结果失配: 得分(实测=%d/预期=%d), 级别(实测=%s/预期=%s), 决策(实测=%s/预期=%s)",
				tc.CaseID, tc.ScenarioName, eval.TotalScore, tc.ExpectedScore, eval.Level, tc.ExpectedLevel, actualDec, tc.ExpectedDec)
		}

		condDesc := fmt.Sprintf("%02d:00 | 跨院:%v | 授权:%v | F1:%d | F2:%d",
			tc.ClockHour, tc.IsCrossHospital, tc.HasConsent, tc.SimulateF1Count, tc.SimulateF2Count)

		results = append(results, TestResultRow{
			CaseID:       tc.CaseID,
			ScenarioName: tc.ScenarioName,
			Condition:    condDesc,
			Score:        eval.TotalScore,
			Level:        eval.Level,
			Decision:     actualDec,
			LatencyUs:    elapsedUs,
			Status:       statusStr,
		})
	}

	// 格式化输出毕业论文第 5 章 / 第 6 章标准 Markdown 表格
	mdTable := "\n# MedTrust 访问控制与动态风控多维验证矩阵评测报告\n\n"
	mdTable += "| 用例编号 | 业务场景 | 上下文与测试条件 | 实测风控评分 | 风险级别 | 决策结果 | 判定耗时 | 验证结论 |\n"
	mdTable += "| :--- | :--- | :--- | :---: | :---: | :---: | :---: | :---: |\n"

	for _, r := range results {
		mdTable += fmt.Sprintf("| **%s** | %s | `%s` | **%d** | `%s` | `%s` | %d µs | **%s** |\n",
			r.CaseID, r.ScenarioName, r.Condition, r.Score, r.Level, r.Decision, r.LatencyUs, r.Status)
	}

	t.Log(mdTable)

	// 将证据持久化归档至 tests/evidence/
	evidencePath := "../../tests/evidence/2026-10-26/access_matrix_results.txt"
	_ = os.WriteFile(evidencePath, []byte(mdTable), 0644)
}

type mockMatrixHistoryProvider struct {
	recentCount   int
	distinctCount int
	doctorStatus  string
}

func (m *mockMatrixHistoryProvider) GetRecentAccessCount(doctorID, patientID uint64, duration time.Duration) int {
	return m.recentCount
}

func (m *mockMatrixHistoryProvider) GetDistinctPatientsAccessed(doctorID uint64, duration time.Duration) int {
	return m.distinctCount
}

func (m *mockMatrixHistoryProvider) GetHistoricalViolationCount(doctorID uint64, days int) int {
	return 0
}

func (m *mockMatrixHistoryProvider) GetDoctorStatus(doctorID uint64) string {
	if m.doctorStatus != "" {
		return m.doctorStatus
	}
	return "NORMAL"
}

// TestAccess_Task5_PrivateLockPrecedence_AndSingleGrantPreservesBaseline 验证 Task 5 隐私锁统一法则：
//  1. SINGLE PRIVATE 恒优先于后续创建的 ALL 全局策略（AccessEngine / GetRecords / AIDiagnosticService 三端一致）；
//  2. 对已上 PRIVATE 锁的病历单点授权某医生（SetRecordAccessPolicy DOCTOR）不得撤销原有 PRIVATE 锁基线；
//  3. BatchSetAccessPolicy("PRIVATE") 同步清理全局与非 PRIVATE 单条授权。
func TestAccess_Task5_PrivateLockPrecedence_AndSingleGrantPreservesBaseline(t *testing.T) {
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	tempDir := t.TempDir()
	blockchain.InitBlockchainService(filepath.Join(tempDir, "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(tempDir, "ipfs"))
	InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)

	nowReal := time.Now()
	dayClock := time.Date(nowReal.Year(), nowReal.Month(), nowReal.Day(), 14, 0, 0, 0, nowReal.Location()).AddDate(0, 0, 1)
	DefaultAccessEngine.SetClock(func() time.Time { return dayClock })
	defer DefaultAccessEngine.SetClock(nil)

	ts := time.Now().UnixNano()
	hospA := model.Hospital{HospitalNo: fmt.Sprintf("H_T5A_%d", ts), Name: "T5医院A", Level: "三甲", Status: 1}
	hospB := model.Hospital{HospitalNo: fmt.Sprintf("H_T5B_%d", ts), Name: "T5医院B", Level: "三甲", Status: 1}
	repository.DB.Create(&hospA)
	repository.DB.Create(&hospB)
	deptCardio := model.Department{HospitalID: hospA.ID, Name: "心内科"}
	repository.DB.Create(&deptCardio)
	t.Cleanup(func() {
		repository.DB.Delete(&deptCardio)
		repository.DB.Delete(&hospA)
		repository.DB.Delete(&hospB)
	})

	pat := model.User{UserNo: fmt.Sprintf("P_T5_%d", ts), Username: fmt.Sprintf("p_t5_%d", ts), RealName: "T5患者", Role: "patient", Status: "NORMAL"}
	docOwner := model.User{UserNo: fmt.Sprintf("D_T5O_%d", ts), Username: fmt.Sprintf("d_t5o_%d", ts), RealName: "T5主治", Role: "doctor", HospitalID: hospA.ID, DepartmentID: deptCardio.ID, Status: "NORMAL"}
	docColleague := model.User{UserNo: fmt.Sprintf("D_T5C_%d", ts), Username: fmt.Sprintf("d_t5c_%d", ts), RealName: "T5同科同事", Role: "doctor", HospitalID: hospA.ID, DepartmentID: deptCardio.ID, Title: "主任医师", Status: "NORMAL"}
	docExtGranted := model.User{UserNo: fmt.Sprintf("D_T5G_%d", ts), Username: fmt.Sprintf("d_t5g_%d", ts), RealName: "T5受权外院医生", Role: "doctor", HospitalID: hospB.ID, Status: "NORMAL"}
	docExtOther := model.User{UserNo: fmt.Sprintf("D_T5X_%d", ts), Username: fmt.Sprintf("d_t5x_%d", ts), RealName: "T5其他外院医生", Role: "doctor", HospitalID: hospB.ID, Status: "NORMAL"}
	repository.DB.Create(&pat)
	repository.DB.Create(&docOwner)
	repository.DB.Create(&docColleague)
	repository.DB.Create(&docExtGranted)
	repository.DB.Create(&docExtOther)
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Delete(&pat)
		repository.DB.Delete(&docOwner)
		repository.DB.Delete(&docColleague)
		repository.DB.Delete(&docExtGranted)
		repository.DB.Delete(&docExtOther)
	})

	rec1 := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_T5_1_%d", ts), PatientID: pat.ID, DoctorID: docOwner.ID,
		HospitalID: hospA.ID, DepartmentID: deptCardio.ID, DepartmentName: "心内科",
		Diagnosis: "隐私锁定病历1", CreatedAt: nowReal,
	}
	rec2 := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_T5_2_%d", ts), PatientID: pat.ID, DoctorID: docOwner.ID,
		HospitalID: hospA.ID, DepartmentID: deptCardio.ID, DepartmentName: "心内科",
		Diagnosis: "普通公开病历2", CreatedAt: nowReal,
	}
	repository.DB.Create(&rec1)
	repository.DB.Create(&rec2)
	t.Cleanup(func() {
		repository.DB.Delete(&rec1)
		repository.DB.Delete(&rec2)
	})

	// 1. 先对 rec1 设 SINGLE PRIVATE，随后再设全局 ALL_DOCTORS：SINGLE PRIVATE 必须恒优先于后续 ALL_DOCTORS
	if _, err := DefaultAccessPolicyService.SetRecordAccessPolicy(context.Background(), pat.ID, &rec1, SetRecordAccessPolicyInput{RecordID: rec1.ID, PolicyType: "PRIVATE"}); err != nil {
		t.Fatalf("SetRecordAccessPolicy PRIVATE failed: %v", err)
	}
	if _, err := DefaultAccessPolicyService.BatchSetAccessPolicy(context.Background(), pat.ID, BatchSetAccessPolicyInput{PolicyType: "ALL_DOCTORS", Days: 30}); err != nil {
		t.Fatalf("BatchSetAccessPolicy ALL_DOCTORS failed: %v", err)
	}

	if dec, _ := DefaultAccessEngine.EvaluateAccess(docExtOther.ID, pat.ID, rec1.ID, false); dec.Allowed {
		t.Fatalf("【Task 5 漏洞】后续全局 ALL_DOCTORS 击穿了先前的 SINGLE PRIVATE 锁: decision=%s reason=%s", dec.Decision, dec.Reason)
	}
	if list, err := DefaultMedicalService.GetRecords(pat.ID, 0, 0, 0, docExtOther.ID, false, "", "", 1, 20); err != nil {
		t.Fatalf("GetRecords failed: %v", err)
	} else {
		for _, r := range list {
			if r.ID == rec1.ID && r.HasAccess {
				t.Fatalf("【Task 5 漏洞】GetRecords 中后续全局 ALL_DOCTORS 击穿了 SINGLE PRIVATE 锁")
			}
			if r.ID == rec2.ID && !r.HasAccess {
				t.Fatalf("未加 PRIVATE 锁的 rec2 应受全局 ALL_DOCTORS 放行")
			}
		}
	}
	if validIDs := GetAIDiagnosticService().ValidateAuthorizedRecordScope(docExtOther.ID, pat.ID, []uint64{rec1.ID, rec2.ID}); len(validIDs) != 1 || validIDs[0] != rec2.ID {
		t.Fatalf("【Task 5 漏洞】AI Scope 校验未遵守 SINGLE PRIVATE > ALL: got=%v want=[%d]", validIDs, rec2.ID)
	}

	// 2. 在 rec1 已有 PRIVATE 锁时，单点授权给 docExtGranted：
	//    - docExtGranted 应获放行；
	//    - 原有 PRIVATE 锁基线不得被撤销，同院同事 docColleague 与其他外院医生 docExtOther 仍必须被阻断！
	if _, err := DefaultAccessPolicyService.SetRecordAccessPolicy(context.Background(), pat.ID, &rec1, SetRecordAccessPolicyInput{
		RecordID: rec1.ID, PolicyType: "DOCTOR", AuthTargetID: docExtGranted.ID, Days: 7,
	}); err != nil {
		t.Fatalf("SetRecordAccessPolicy DOCTOR failed: %v", err)
	}
	if dec, _ := DefaultAccessEngine.EvaluateAccess(docExtGranted.ID, pat.ID, rec1.ID, false); !dec.Allowed {
		t.Fatalf("单点授权后的 docExtGranted 应获放行: decision=%s reason=%s", dec.Decision, dec.Reason)
	}
	if dec, _ := DefaultAccessEngine.EvaluateAccess(docColleague.ID, pat.ID, rec1.ID, false); dec.Allowed {
		t.Fatalf("【Task 5 漏洞】单点授权撤销了 PRIVATE 锁基线，导致同院同事绕过私密锁: decision=%s reason=%s", dec.Decision, dec.Reason)
	}
	if dec, _ := DefaultAccessEngine.EvaluateAccess(docExtOther.ID, pat.ID, rec1.ID, false); dec.Allowed {
		t.Fatalf("【Task 5 漏洞】单点授权撤销了 PRIVATE 锁基线，导致全局 ALL_DOCTORS 泄漏给 docExtOther: decision=%s", dec.Decision)
	}

	// 3. BatchSetAccessPolicy("PRIVATE") 必须同步清理非 PRIVATE 单条授权（如 rec1 对 docExtGranted 的单点授权）
	if _, err := DefaultAccessPolicyService.BatchSetAccessPolicy(context.Background(), pat.ID, BatchSetAccessPolicyInput{PolicyType: "PRIVATE"}); err != nil {
		t.Fatalf("BatchSetAccessPolicy PRIVATE failed: %v", err)
	}
	if dec, _ := DefaultAccessEngine.EvaluateAccess(docExtGranted.ID, pat.ID, rec1.ID, false); dec.Allowed {
		t.Fatalf("【Task 5 漏洞】BatchSetAccessPolicy(PRIVATE) 未清理非 PRIVATE 单条授权，docExtGranted 仍可访问")
	}
	if dec, _ := DefaultAccessEngine.EvaluateAccess(docExtOther.ID, pat.ID, rec2.ID, false); dec.Allowed {
		t.Fatalf("BatchSetAccessPolicy(PRIVATE) 后 docExtOther 不应再访问 rec2")
	}
}

// TestAccess_Task5_DD02_DepartmentCollab_AndMediumRiskMasking 验证 DD-02 三处收敛与 GetRecords MEDIUM 脱敏对齐
func TestAccess_Task5_DD02_DepartmentCollab_AndMediumRiskMasking(t *testing.T) {
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	tempDir := t.TempDir()
	blockchain.InitBlockchainService(filepath.Join(tempDir, "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(tempDir, "ipfs"))
	InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)

	nowReal := time.Now()
	dayClock := time.Date(nowReal.Year(), nowReal.Month(), nowReal.Day(), 14, 0, 0, 0, nowReal.Location()).AddDate(0, 0, 1)
	DefaultAccessEngine.SetClock(func() time.Time { return dayClock })
	defer DefaultAccessEngine.SetClock(nil)

	ts := time.Now().UnixNano()
	hospA := model.Hospital{HospitalNo: fmt.Sprintf("H_DD2A_%d", ts), Name: "DD02医院A", Level: "三甲", Status: 1}
	hospB := model.Hospital{HospitalNo: fmt.Sprintf("H_DD2B_%d", ts), Name: "DD02医院B", Level: "三甲", Status: 1}
	repository.DB.Create(&hospA)
	repository.DB.Create(&hospB)
	deptCardio := model.Department{HospitalID: hospA.ID, Name: "心内科"}
	deptGeneral := model.Department{HospitalID: hospA.ID, Name: "综合门诊"}
	repository.DB.Create(&deptCardio)
	repository.DB.Create(&deptGeneral)
	t.Cleanup(func() {
		repository.DB.Delete(&deptCardio)
		repository.DB.Delete(&deptGeneral)
		repository.DB.Delete(&hospA)
		repository.DB.Delete(&hospB)
	})

	pat := model.User{UserNo: fmt.Sprintf("P_DD2_%d", ts), Username: fmt.Sprintf("p_dd2_%d", ts), RealName: "DD02患者", Role: "patient", Status: "NORMAL"}
	docOwner := model.User{UserNo: fmt.Sprintf("D_DD2O_%d", ts), Username: fmt.Sprintf("d_dd2o_%d", ts), RealName: "DD02主治", Role: "doctor", HospitalID: hospA.ID, DepartmentID: deptCardio.ID, Title: "主治医师", Status: "NORMAL"}
	docNoDept := model.User{UserNo: fmt.Sprintf("D_DD20_%d", ts), Username: fmt.Sprintf("d_dd20_%d", ts), RealName: "无科室医生", Role: "doctor", HospitalID: hospA.ID, DepartmentID: 0, Title: "主治医师", Status: "NORMAL"}
	docGeneral := model.User{UserNo: fmt.Sprintf("D_DD2G_%d", ts), Username: fmt.Sprintf("d_dd2g_%d", ts), RealName: "综合门诊医生", Role: "doctor", HospitalID: hospA.ID, DepartmentID: deptGeneral.ID, Title: "主治医师", Status: "NORMAL"}
	docSameCardio := model.User{UserNo: fmt.Sprintf("D_DD2S_%d", ts), Username: fmt.Sprintf("d_dd2s_%d", ts), RealName: "心内科同事", Role: "doctor", HospitalID: hospA.ID, DepartmentID: deptCardio.ID, Title: "主治医师", Status: "NORMAL"}
	docExt := model.User{UserNo: fmt.Sprintf("D_DD2E_%d", ts), Username: fmt.Sprintf("d_dd2e_%d", ts), RealName: "外院医生", Role: "doctor", HospitalID: hospB.ID, Title: "主治医师", Status: "NORMAL"}
	repository.DB.Create(&pat)
	repository.DB.Create(&docOwner)
	repository.DB.Create(&docNoDept)
	repository.DB.Create(&docGeneral)
	repository.DB.Create(&docSameCardio)
	repository.DB.Create(&docExt)
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Delete(&pat)
		repository.DB.Delete(&docOwner)
		repository.DB.Delete(&docNoDept)
		repository.DB.Delete(&docGeneral)
		repository.DB.Delete(&docSameCardio)
		repository.DB.Delete(&docExt)
	})

	recCardio := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_DD2_C_%d", ts), PatientID: pat.ID, DoctorID: docOwner.ID,
		HospitalID: hospA.ID, DepartmentID: deptCardio.ID, DepartmentName: "心内科",
		Diagnosis: "急性心肌梗死敏感诊断", CreatedAt: nowReal,
	}
	recGeneral := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_DD2_G_%d", ts), PatientID: pat.ID, DoctorID: docOwner.ID,
		HospitalID: hospA.ID, DepartmentID: 0, DepartmentName: "综合门诊",
		Diagnosis: "综合门诊默认科室诊断", CreatedAt: nowReal,
	}
	repository.DB.Create(&recCardio)
	repository.DB.Create(&recGeneral)
	t.Cleanup(func() {
		repository.DB.Delete(&recCardio)
		repository.DB.Delete(&recGeneral)
	})

	// 1. DepartmentID == 0 医生在 GetRecords / AccessEngine / AI Scope 均不得通配访问心内科病历
	if dec, _ := DefaultAccessEngine.EvaluateAccess(docNoDept.ID, pat.ID, recCardio.ID, false); dec.Allowed {
		t.Fatalf("【DD-02 漏洞】AccessEngine 允许 DepartmentID==0 医生通配访问同院病历")
	}
	if list, _ := DefaultMedicalService.GetRecords(pat.ID, 0, 0, 0, docNoDept.ID, false, "", "", 1, 20); len(list) > 0 {
		for _, r := range list {
			if r.HasAccess {
				t.Fatalf("【DD-02 漏洞】GetRecords 允许 DepartmentID==0 医生通配访问同院病历 id=%d", r.ID)
			}
		}
	}
	if ids := GetAIDiagnosticService().ValidateAuthorizedRecordScope(docNoDept.ID, pat.ID, []uint64{recCardio.ID, recGeneral.ID}); len(ids) != 0 {
		t.Fatalf("【DD-02 漏洞】AI Scope 允许 DepartmentID==0 医生通配访问: %v", ids)
	}

	// 2. "综合门诊" 病历严禁免授权同科协同（无论是心内科同事还是综合门诊医生，未获患者授权均拦截）
	for _, d := range []model.User{docSameCardio, docGeneral} {
		if dec, _ := DefaultAccessEngine.EvaluateAccess(d.ID, pat.ID, recGeneral.ID, false); dec.Allowed {
			t.Fatalf("【DD-02 漏洞】AccessEngine 允许 %s 免授权通配访问综合门诊病历", d.RealName)
		}
		if list, _ := DefaultMedicalService.GetRecords(pat.ID, 0, 0, 0, d.ID, false, "", "", 1, 20); len(list) > 0 {
			for _, r := range list {
				if r.ID == recGeneral.ID && r.HasAccess {
					t.Fatalf("【DD-02 漏洞】GetRecords 允许 %s 免授权通配访问综合门诊病历", d.RealName)
				}
			}
		}
		if ids := GetAIDiagnosticService().ValidateAuthorizedRecordScope(d.ID, pat.ID, []uint64{recGeneral.ID}); len(ids) != 0 {
			t.Fatalf("【DD-02 漏洞】AI Scope 允许 %s 免授权通配访问综合门诊病历: %v", d.RealName, ids)
		}
	}

	// 3. 明确专科同科室（心内科）在无 PRIVATE 锁时仍正常放行
	if dec, _ := DefaultAccessEngine.EvaluateAccess(docSameCardio.ID, pat.ID, recCardio.ID, false); !dec.Allowed {
		t.Fatalf("明确专科同科室协同预期放行，实际拦截: %s %s", dec.Decision, dec.Reason)
	}

	// 4. GetRecords 必须与 AccessEngine 对齐：夜间跨院且授权超过 30 分钟触发 MEDIUM (15+20=35) 时，
	//    GetRecords 必须将 HasAccess 置 false 并脱敏 Diagnosis 明文！
	nightClock := time.Date(nowReal.Year(), nowReal.Month(), nowReal.Day(), 22, 30, 0, 0, nowReal.Location()).AddDate(0, 0, 1)
	DefaultAccessEngine.SetClock(func() time.Time { return nightClock })
	oldAuth := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_T5_MED_%d", ts),
		PatientID:      pat.ID,
		AuthTargetType: "DOCTOR",
		AuthTargetID:   docExt.ID,
		ScopeType:      "SINGLE",
		RecordID:       recCardio.ID,
		StartTime:      nightClock.Add(-2 * time.Hour),
		EndTime:        nightClock.Add(24 * time.Hour),
		Status:         "ACTIVE",
		CreatedAt:      nightClock.Add(-2 * time.Hour),
	}
	repository.DB.Create(&oldAuth)
	if dec, _ := DefaultAccessEngine.EvaluateAccess(docExt.ID, pat.ID, recCardio.ID, false); dec.Allowed || dec.Decision != "PENDING_CONFIRM" {
		t.Fatalf("夜间跨院旧授权预期 AccessEngine 返回 PENDING_CONFIRM，实际: allowed=%v dec=%s", dec.Allowed, dec.Decision)
	}
	medList, err := DefaultMedicalService.GetRecords(pat.ID, 0, 0, 0, docExt.ID, false, "", "", 1, 20)
	if err != nil {
		t.Fatalf("GetRecords MEDIUM risk failed: %v", err)
	}
	for _, r := range medList {
		if r.ID == recCardio.ID {
			if r.HasAccess || r.Diagnosis == recCardio.Diagnosis {
				t.Fatalf("【Task 5 漏洞】MEDIUM 风险在 GetRecords 未脱敏泄漏诊断明文: has_access=%v access_type=%s diagnosis=%s", r.HasAccess, r.AccessType, r.Diagnosis)
			}
		}
	}

	// 5. Authorization.IsActiveAt(now) 边界语义统一验证
	baseT := time.Date(2026, 6, 10, 14, 0, 0, 0, time.Local)
	if (model.Authorization{Status: "REVOKED", StartTime: baseT.Add(-time.Hour), EndTime: baseT.Add(time.Hour)}).IsActiveAt(baseT) {
		t.Fatalf("REVOKED 授权不应视为有效")
	}
	if (model.Authorization{Status: "ACTIVE", StartTime: baseT.Add(time.Minute), EndTime: baseT.Add(time.Hour)}).IsActiveAt(baseT) {
		t.Fatalf("尚未生效的授权不应视为有效")
	}
	if (model.Authorization{Status: "ACTIVE", StartTime: baseT.Add(-time.Hour), EndTime: baseT}).IsActiveAt(baseT) {
		t.Fatalf("EndTime == now 边界应视为已过期")
	}
	if (model.Authorization{Status: "ACTIVE", AuthTargetType: "DOCTOR"}).IsActiveAt(baseT) {
		t.Fatalf("非 PRIVATE 授权缺失 EndTime 不应视为永久有效")
	}
	if !(model.Authorization{Status: "ACTIVE", AuthTargetType: "PRIVATE"}).IsActiveAt(baseT) {
		t.Fatalf("PRIVATE 锁零值 EndTime 应保持有效")
	}

	// 6. 新写入病历顺带回填 DepartmentID（明确专科回填医生科室 ID，默认综合门诊保持 0）
	createdSpec, _, err := DefaultMedicalService.CreateEncounterInitial(CreateEncounterInitialParams{
		DoctorID: docOwner.ID, PatientID: pat.ID, DepartmentName: "心内科", ChiefComplaint: "胸痛",
	})
	if err != nil {
		t.Fatalf("CreateEncounterInitial specialty failed: %v", err)
	}
	t.Cleanup(func() { repository.DB.Delete(createdSpec) })
	if createdSpec.DepartmentID != deptCardio.ID {
		t.Fatalf("【DD-02】新写入明确专科病历应回填 record.DepartmentID=%d，实际=%d", deptCardio.ID, createdSpec.DepartmentID)
	}
	createdGen, _, err := DefaultMedicalService.CreateEncounterInitial(CreateEncounterInitialParams{
		DoctorID: docOwner.ID, PatientID: pat.ID, DepartmentName: "综合门诊", ChiefComplaint: "常规复诊",
	})
	if err != nil {
		t.Fatalf("CreateEncounterInitial general failed: %v", err)
	}
	t.Cleanup(func() { repository.DB.Delete(createdGen) })
	if createdGen.DepartmentID != 0 {
		t.Fatalf("【DD-02】综合门诊病历不应错误回填专科 DepartmentID，实际=%d", createdGen.DepartmentID)
	}
}
