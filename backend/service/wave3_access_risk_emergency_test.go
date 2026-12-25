package service_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func setupWave3ServiceEnv(t *testing.T) {
	t.Helper()
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	tmp := t.TempDir()
	blockchain.InitBlockchainService(filepath.Join(tmp, "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	service.InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(tmp, "ipfs"))
	service.InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)
}

func TestWave3_Decision1_MediumWaiverAndRestrictedRedLine(t *testing.T) {
	setupWave3ServiceEnv(t)
	ts := time.Now().UnixNano()
	loc, _ := time.LoadLocation("Asia/Shanghai")
	if loc == nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	dayClock := time.Date(2026, 6, 20, 14, 0, 0, 0, loc)
	nightClock := time.Date(2026, 6, 20, 22, 0, 0, 0, loc)
	service.DefaultAccessEngine.SetClock(func() time.Time { return dayClock })
	t.Cleanup(func() { service.DefaultAccessEngine.SetClock(nil) })

	hospA := model.Hospital{HospitalNo: fmt.Sprintf("H_W3A_%d", ts), Name: "W3医院A", Level: "三甲", Status: 1}
	hospB := model.Hospital{HospitalNo: fmt.Sprintf("H_W3B_%d", ts), Name: "W3医院B", Level: "三甲", Status: 1}
	repository.DB.Create(&hospA)
	repository.DB.Create(&hospB)
	deptCardio := model.Department{HospitalID: hospA.ID, Name: "心血管内科"}
	repository.DB.Create(&deptCardio)

	pat := model.User{UserNo: fmt.Sprintf("P_W3_%d", ts), Username: fmt.Sprintf("p_w3_%d", ts), RealName: "W3患者", Role: "patient", Status: "NORMAL"}
	docOwner := model.User{UserNo: fmt.Sprintf("D_W3O_%d", ts), Username: fmt.Sprintf("d_w3o_%d", ts), RealName: "W3主治", Role: "doctor", HospitalID: hospA.ID, DepartmentID: deptCardio.ID, Status: "NORMAL"}
	docLifted := model.User{UserNo: fmt.Sprintf("D_W3L_%d", ts), Username: fmt.Sprintf("d_w3l_%d", ts), RealName: "W3解封医生", Role: "doctor", HospitalID: hospB.ID, Status: "NORMAL"}
	docRestrSame := model.User{UserNo: fmt.Sprintf("D_W3RS_%d", ts), Username: fmt.Sprintf("d_w3rs_%d", ts), RealName: "W3本院受限医生", Role: "doctor", HospitalID: hospA.ID, DepartmentID: deptCardio.ID, Status: "RESTRICTED"}
	docRestrCross := model.User{UserNo: fmt.Sprintf("D_W3RC_%d", ts), Username: fmt.Sprintf("d_w3rc_%d", ts), RealName: "W3跨院受限医生", Role: "doctor", HospitalID: hospB.ID, Status: "RESTRICTED"}
	for _, u := range []*model.User{&pat, &docOwner, &docLifted, &docRestrSame, &docRestrCross} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}

	recOpen := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W3O_%d", ts), PatientID: pat.ID, DoctorID: docOwner.ID,
		HospitalID: hospA.ID, DepartmentID: deptCardio.ID, DepartmentName: "心血管内科",
		Diagnosis: "普通公开病历诊断", Status: "COMPLETED", CreatedAt: dayClock,
	}
	recPriv := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W3P_%d", ts), PatientID: pat.ID, DoctorID: docOwner.ID,
		HospitalID: hospA.ID, DepartmentID: deptCardio.ID, DepartmentName: "心血管内科",
		Diagnosis: "私密病历诊断", Status: "COMPLETED", CreatedAt: dayClock,
	}
	repository.DB.Create(&recOpen)
	repository.DB.Create(&recPriv)
	privLock := model.Authorization{
		AuthNo: fmt.Sprintf("AUTHPRIV_W3_%d", ts), PatientID: pat.ID,
		AuthTargetType: "PRIVATE", ScopeType: "SINGLE", RecordID: recPriv.ID,
		StartTime: dayClock.Add(-time.Hour), EndTime: dayClock.Add(365 * 24 * time.Hour),
		Status: "ACTIVE", CreatedAt: dayClock.Add(-time.Hour),
	}
	repository.DB.Create(&privLock)

	// 历史违规（30 天内观察期 -> RULE-H1 +35）
	viol := model.EmergencyAccessEvent{
		EventNo: fmt.Sprintf("EA_W3H1_%d", ts), DoctorID: docLifted.ID, PatientID: pat.ID, RecordID: recOpen.ID,
		SourceHospitalID: hospB.ID, TargetHospitalID: hospA.ID, EmergencyReason: "OTHER",
		AuditStatus: "CLOSED_VIOLATION", PatientFeedback: "OBJECTED",
		CreatedAt: time.Now().Add(-24 * time.Hour), UpdatedAt: time.Now().Add(-24 * time.Hour),
	}
	repository.DB.Create(&viol)

	t.Cleanup(func() {
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Where("target_id IN ?", []string{recOpen.RecordNo, recPriv.RecordNo}).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&recOpen)
		repository.DB.Unscoped().Delete(&recPriv)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docOwner)
		repository.DB.Unscoped().Delete(&docLifted)
		repository.DB.Unscoped().Delete(&docRestrSame)
		repository.DB.Unscoped().Delete(&docRestrCross)
		repository.DB.Unscoped().Delete(&deptCardio)
		repository.DB.Unscoped().Delete(&hospA)
		repository.DB.Unscoped().Delete(&hospB)
	})

	// 1. 超过 30 分钟的旧授权 + RULE-D1(15) + RULE-H1(35) = 50 (MEDIUM) -> PENDING_CONFIRM
	oldAuth := model.Authorization{
		AuthNo: fmt.Sprintf("AUTH_W3OLD_%d", ts), PatientID: pat.ID,
		AuthTargetType: "DOCTOR", AuthTargetID: docLifted.ID, ScopeType: "SINGLE", RecordID: recOpen.ID,
		StartTime: dayClock.Add(-2 * time.Hour), EndTime: dayClock.Add(24 * time.Hour),
		Status: "ACTIVE", CreatedAt: dayClock.Add(-2 * time.Hour),
	}
	repository.DB.Create(&oldAuth)
	if dec, _ := service.DefaultAccessEngine.EvaluateAccess(docLifted.ID, pat.ID, recOpen.ID, false); dec.Allowed || dec.Decision != "PENDING_CONFIRM" {
		t.Fatalf("预期旧授权 + H1 + D1 返回 PENDING_CONFIRM，实际 allowed=%v dec=%s score=%d", dec.Allowed, dec.Decision, dec.RiskScore)
	}

	// 2. 30 分钟内显式确认/密钥解锁 + RULE-D1(15) + RULE-H1(35) = 50 (MEDIUM) -> AccessEngine & GetRecords 均放行
	freshKeyAuth := model.Authorization{
		AuthNo: fmt.Sprintf("AUTH-KEY-W3-%d", ts), PatientID: pat.ID,
		AuthTargetType: "DOCTOR", AuthTargetID: docLifted.ID, ScopeType: "SINGLE", RecordID: recOpen.ID,
		StartTime: dayClock.Add(-5 * time.Minute), EndTime: dayClock.Add(24 * time.Hour),
		Status: "ACTIVE", CreatedAt: dayClock.Add(-5 * time.Minute),
	}
	repository.DB.Create(&freshKeyAuth)
	if dec, _ := service.DefaultAccessEngine.EvaluateAccess(docLifted.ID, pat.ID, recOpen.ID, false); !dec.Allowed {
		t.Fatalf("决策 1 预期 30 分钟内显式确认豁免 H1+D1 MEDIUM 放行，实际 allowed=%v dec=%s reason=%s", dec.Allowed, dec.Decision, dec.Reason)
	}
	list, err := service.DefaultMedicalService.GetRecords(pat.ID, 0, 0, 0, docLifted.ID, false, "", "", 1, 20)
	if err != nil {
		t.Fatalf("GetRecords failed: %v", err)
	}
	foundAllowed := false
	for _, r := range list {
		if r.ID == recOpen.ID && r.HasAccess {
			foundAllowed = true
		}
	}
	if !foundAllowed {
		t.Fatalf("决策 1 GetRecords 列表未与 AccessEngine 对齐放行 H1+D1+recentConfirm")
	}

	// 3. 夜间叠加：H1(35) + D1(15) + T1(20) = 70 (HIGH) -> 即使有 5 分钟内新授权也必须强制阻断
	freshNightAuth := model.Authorization{
		AuthNo: fmt.Sprintf("AUTH-KEY-W3N-%d", ts), PatientID: pat.ID,
		AuthTargetType: "DOCTOR", AuthTargetID: docLifted.ID, ScopeType: "SINGLE", RecordID: recOpen.ID,
		StartTime: nightClock.Add(-5 * time.Minute), EndTime: nightClock.Add(24 * time.Hour),
		Status: "ACTIVE", CreatedAt: nightClock.Add(-5 * time.Minute),
	}
	repository.DB.Create(&freshNightAuth)
	service.DefaultAccessEngine.SetClock(func() time.Time { return nightClock })
	if dec, _ := service.DefaultAccessEngine.EvaluateAccess(docLifted.ID, pat.ID, recOpen.ID, false); dec.Allowed || dec.RiskLevel != "HIGH" {
		t.Fatalf("决策 1 红线：HIGH (>=60) 即使存在新确认仍须阻断，实际 allowed=%v level=%s score=%d", dec.Allowed, dec.RiskLevel, dec.RiskScore)
	}

	// 4. RESTRICTED 本院同科协同（白天，仅 RULE-S1=30）非私密放行；私密锁阻断；夜间阻断；跨院即使有新确认也严禁放行
	service.DefaultAccessEngine.SetClock(func() time.Time { return dayClock })
	if dec, _ := service.DefaultAccessEngine.EvaluateAccess(docRestrSame.ID, pat.ID, recOpen.ID, false); !dec.Allowed {
		t.Fatalf("决策 1 预期本院受限医生白天非私密同科协同放行，实际 allowed=%v dec=%s reason=%s", dec.Allowed, dec.Decision, dec.Reason)
	}
	if dec, _ := service.DefaultAccessEngine.EvaluateAccess(docRestrSame.ID, pat.ID, recPriv.ID, false); dec.Allowed {
		t.Fatalf("决策 1 预期本院受限医生对 PRIVATE 锁病历仍被阻断")
	}
	service.DefaultAccessEngine.SetClock(func() time.Time { return nightClock })
	if dec, _ := service.DefaultAccessEngine.EvaluateAccess(docRestrSame.ID, pat.ID, recOpen.ID, false); dec.Allowed {
		t.Fatalf("决策 1 预期本院受限医生夜间(S1+T1=50)仍被阻断")
	}
	// 跨院受限医生即使刚获得显式授权，仍严禁放行
	service.DefaultAccessEngine.SetClock(func() time.Time { return dayClock })
	crossFreshAuth := model.Authorization{
		AuthNo: fmt.Sprintf("AUTH-KEY-W3C-%d", ts), PatientID: pat.ID,
		AuthTargetType: "DOCTOR", AuthTargetID: docRestrCross.ID, ScopeType: "SINGLE", RecordID: recOpen.ID,
		StartTime: dayClock.Add(-2 * time.Minute), EndTime: dayClock.Add(24 * time.Hour),
		Status: "ACTIVE", CreatedAt: dayClock.Add(-2 * time.Minute),
	}
	repository.DB.Create(&crossFreshAuth)
	if dec, _ := service.DefaultAccessEngine.EvaluateAccess(docRestrCross.ID, pat.ID, recOpen.ID, false); dec.Allowed {
		t.Fatalf("决策 1 红线：RESTRICTED 医生跨院即使有患者新确认仍必须严格禁止")
	}
}

func TestWave3_AuditDedupAntiBlindAndKeyUnlockSuccess(t *testing.T) {
	setupWave3ServiceEnv(t)
	ts := time.Now().UnixNano()
	pat := model.User{UserNo: fmt.Sprintf("P_W3A_%d", ts), Username: fmt.Sprintf("p_w3a_%d", ts), RealName: "去重患者", Role: "patient", Status: "NORMAL"}
	doc := model.User{UserNo: fmt.Sprintf("D_W3A_%d", ts), Username: fmt.Sprintf("d_w3a_%d", ts), RealName: "去重医生", Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	repository.DB.Create(&pat)
	repository.DB.Create(&doc)
	rec := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W3A_%d", ts), PatientID: pat.ID, DoctorID: doc.ID, HospitalID: 1, Diagnosis: "去重测试", Status: "COMPLETED", CreatedAt: time.Now(),
	}
	repository.DB.Create(&rec)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("user_id = ?", doc.ID).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
	})

	now := time.Now()
	// 注入 520 条聚集在 120 秒前的瞬间洪峰日志，验证不会被 ASC LIMIT 500 致盲后续 60 秒的访问
	spam := make([]model.AuditLog, 0, 520)
	for i := 0; i < 520; i++ {
		spam = append(spam, model.AuditLog{
			LogID: fmt.Sprintf("LOG_W3_SPAM_%d_%d", ts, i), UserID: doc.ID,
			OperationType: "ACCESS_EVALUATE", TargetType: "RECORD", TargetID: rec.RecordNo,
			Result: "ALLOWED", CreatedAt: now.Add(-120 * time.Second),
		})
	}
	if err := repository.DB.CreateInBatches(&spam, 200).Error; err != nil {
		t.Fatalf("insert spam logs failed: %v", err)
	}
	// 追加 60 秒前的患者级 KEY_UNLOCK_SUCCESS 和当前的病历级 KEY_UNLOCK_SUCCESS
	keyLogs := []model.AuditLog{
		{
			LogID: fmt.Sprintf("LOG_W3_KP_%d", ts), UserID: doc.ID,
			OperationType: "KEY_UNLOCK_SUCCESS", TargetType: "PATIENT", TargetID: pat.UserNo,
			Result: "SUCCESS", CreatedAt: now.Add(-60 * time.Second),
		},
		{
			LogID: fmt.Sprintf("LOG_W3_KR_%d", ts), UserID: doc.ID,
			OperationType: "KEY_UNLOCK_SUCCESS", TargetType: "RECORD", TargetID: rec.RecordNo,
			Result: "SUCCESS", CreatedAt: now.Add(-5 * time.Second),
		},
	}
	for i := range keyLogs {
		if err := repository.DB.Create(&keyLogs[i]).Error; err != nil {
			t.Fatalf("insert key log failed: %v", err)
		}
	}

	cnt, err := repository.DefaultAuditRepository.RecentAuditAccessCountWithErr(doc.ID, pat.ID, 5*time.Minute)
	if err != nil {
		t.Fatalf("RecentAuditAccessCountWithErr failed: %v", err)
	}
	if cnt != 3 {
		t.Fatalf("预期去重计次=3（-120s 洪峰 + -60s 患者级密钥解锁 + -5s 记录级密钥解锁），实际=%d", cnt)
	}
	distinctCnt, err := repository.DefaultAuditRepository.DistinctPatientsAccessedByDoctorWithErr(doc.ID, 5*time.Minute)
	if err != nil || distinctCnt != 1 {
		t.Fatalf("预期去重患者数=1，实际=%d err=%v", distinctCnt, err)
	}
}

func TestWave3_ApproveRequestRevalidationAndDaysPersistence(t *testing.T) {
	setupWave3ServiceEnv(t)
	ts := time.Now().UnixNano()
	pat := model.User{UserNo: fmt.Sprintf("P_W3R_%d", ts), Username: fmt.Sprintf("p_w3r_%d", ts), RealName: "审批患者", Role: "patient", Status: "NORMAL"}
	docOk := model.User{UserNo: fmt.Sprintf("D_W3RO_%d", ts), Username: fmt.Sprintf("d_w3ro_%d", ts), RealName: "正常申请医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	docRst := model.User{UserNo: fmt.Sprintf("D_W3RR_%d", ts), Username: fmt.Sprintf("d_w3rr_%d", ts), RealName: "受限申请医生", Role: "doctor", HospitalID: 2, Status: "RESTRICTED"}
	repository.DB.Create(&pat)
	repository.DB.Create(&docOk)
	repository.DB.Create(&docRst)
	rec := model.MedicalRecord{RecordNo: fmt.Sprintf("REC_W3R_%d", ts), PatientID: pat.ID, DoctorID: 1, HospitalID: 1, Diagnosis: "审批测试", Status: "COMPLETED", CreatedAt: time.Now()}
	repository.DB.Create(&rec)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.AccessRequest{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docOk)
		repository.DB.Unscoped().Delete(&docRst)
	})

	// 1. 申请后医生变为 RESTRICTED -> 审批必须被拒绝
	reqRst := model.AccessRequest{
		RequestNo: fmt.Sprintf("REQ_W3R1_%d", ts), DoctorID: docRst.ID, PatientID: pat.ID, RecordID: rec.ID,
		TargetHospitalID: 1, ScopeType: "SINGLE", Status: "PENDING", Days: 7, ExpireAt: time.Now().Add(24 * time.Hour), CreatedAt: time.Now(),
	}
	repository.DB.Create(&reqRst)
	if _, err := service.DefaultAccessRequestService.ApproveRequest(context.Background(), pat.ID, &reqRst); err == nil {
		t.Fatalf("预期审批 RESTRICTED 医生的申请单被拒绝")
	}

	// 2. 零值/哨兵 ExpireAt <= 2000-01-01 不误判过期 + 自定义 days 持久化落库
	reqSentinel := model.AccessRequest{
		RequestNo: fmt.Sprintf("REQ_W3R2_%d", ts), DoctorID: docOk.ID, PatientID: pat.ID, RecordID: rec.ID,
		TargetHospitalID: 1, ScopeType: "SINGLE", Status: "PENDING", Days: 15, ExpireAt: time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC), CreatedAt: time.Now(),
	}
	repository.DB.Create(&reqSentinel)
	auth, err := service.DefaultAccessRequestService.ApproveRequest(context.Background(), pat.ID, &reqSentinel)
	if err != nil || auth == nil {
		t.Fatalf("哨兵 ExpireAt 申请单预期核准成功，实际 err=%v", err)
	}
	var reloaded model.AccessRequest
	repository.DB.First(&reloaded, reqSentinel.ID)
	if reloaded.Days != 15 || reloaded.Status != "APPROVED" {
		t.Fatalf("预期持久化 days=15 status=APPROVED，实际 days=%d status=%s", reloaded.Days, reloaded.Status)
	}
}

func TestWave3_AuditViolationBatchCascadeAndPolicyTargetValidationAndExpirePrivate(t *testing.T) {
	setupWave3ServiceEnv(t)
	ts := time.Now().UnixNano()
	hospDis := model.Hospital{HospitalNo: fmt.Sprintf("H_W3D_%d", ts), Name: "W3停用医院", Status: 0}
	repository.DB.Create(&hospDis)
	repository.DB.Model(&hospDis).Update("status", 0)

	pat := model.User{UserNo: fmt.Sprintf("P_W3B_%d", ts), Username: fmt.Sprintf("p_w3b_%d", ts), RealName: "批处理患者", Role: "patient", Status: "NORMAL"}
	docExt := model.User{UserNo: fmt.Sprintf("D_W3BE_%d", ts), Username: fmt.Sprintf("d_w3be_%d", ts), RealName: "批处理外院医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	docTech := model.User{UserNo: fmt.Sprintf("TECH_W3_%d", ts), Username: fmt.Sprintf("tech_w3_%d", ts), RealName: "伪装技师", Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	sup := model.User{UserNo: fmt.Sprintf("S_W3B_%d", ts), Username: fmt.Sprintf("s_w3b_%d", ts), RealName: "W3监管员", Role: "supervisor", Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docExt, &docTech, &sup} {
		repository.DB.Create(u)
	}
	rec1 := model.MedicalRecord{RecordNo: fmt.Sprintf("REC_W3B1_%d", ts), PatientID: pat.ID, DoctorID: 1, HospitalID: 1, Diagnosis: "批病历1", Status: "COMPLETED", CreatedAt: time.Now()}
	rec2 := model.MedicalRecord{RecordNo: fmt.Sprintf("REC_W3B2_%d", ts), PatientID: pat.ID, DoctorID: 1, HospitalID: 1, Diagnosis: "批病历2", Status: "COMPLETED", CreatedAt: time.Now()}
	repository.DB.Create(&rec1)
	repository.DB.Create(&rec2)
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Unscoped().Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Delete(&rec1)
		repository.DB.Unscoped().Delete(&rec2)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&docExt)
		repository.DB.Unscoped().Delete(&docTech)
		repository.DB.Unscoped().Delete(&sup)
		repository.DB.Unscoped().Delete(&hospDis)
	})

	// 1. PAT-06: 策略接口拒绝停用医院和 tech_* 账号
	if _, err := service.DefaultAccessPolicyService.SetRecordAccessPolicy(context.Background(), pat.ID, &rec1, service.SetRecordAccessPolicyInput{
		RecordID: rec1.ID, PolicyType: "HOSPITAL", AuthTargetID: hospDis.ID, Days: 7,
	}); err == nil {
		t.Fatalf("预期 SetRecordAccessPolicy 拒绝停用医院")
	}
	if _, err := service.DefaultAccessPolicyService.BatchSetAccessPolicy(context.Background(), pat.ID, service.BatchSetAccessPolicyInput{
		PolicyType: "DOCTOR", AuthTargetID: docTech.ID, Days: 7,
	}); err == nil {
		t.Fatalf("预期 BatchSetAccessPolicy 拒绝 tech_* 账号")
	}

	// 2. ExpireElapsedAuthorizations 不得过期 PRIVATE 隐私锁
	pastPriv := model.Authorization{
		AuthNo: fmt.Sprintf("AUTHPRIV_EXP_%d", ts), PatientID: pat.ID,
		AuthTargetType: "PRIVATE", ScopeType: "SINGLE", RecordID: rec1.ID,
		StartTime: time.Now().Add(-48 * time.Hour), EndTime: time.Now().Add(-1 * time.Hour),
		Status: "ACTIVE", CreatedAt: time.Now().Add(-48 * time.Hour),
	}
	repository.DB.Create(&pastPriv)
	if _, err := repository.DefaultAuthPolicyRepository.ExpireElapsedAuthorizations(time.Now()); err != nil {
		t.Fatalf("ExpireElapsedAuthorizations failed: %v", err)
	}
	var reloadedPriv model.Authorization
	repository.DB.First(&reloadedPriv, pastPriv.ID)
	if reloadedPriv.Status != "ACTIVE" {
		t.Fatalf("预期 PRIVATE 隐私锁不被自动过期，实际状态=%s", reloadedPriv.Status)
	}

	// 3. BatchNo 破窗违规裁决必须级联撤销同 BatchNo 全部病历的 AUTH_EMG*
	batchNo := fmt.Sprintf("BG-W3CASC-%d", ts)
	ev1, err := service.DefaultEmergencyService.SubmitEmergencyAccessWithBatch(docExt.ID, rec1.ID, "SHOCK", "急危重症抢救需调阅同批病历1", true, batchNo)
	if err != nil {
		t.Fatalf("ev1 failed: %v", err)
	}
	ev2, err := service.DefaultEmergencyService.SubmitEmergencyAccessWithBatch(docExt.ID, rec2.ID, "SHOCK", "急危重症抢救需调阅同批病历2", true, batchNo)
	if err != nil {
		t.Fatalf("ev2 failed: %v", err)
	}
	// 验证 FindRecentActiveEvent 确定性返回最新事件
	if latest, lErr := repository.DefaultEmergencyRepository.FindRecentActiveEvent(docExt.ID, pat.ID, rec2.ID, time.Now().Add(-time.Hour)); lErr != nil || latest.EventNo != ev2.EventNo {
		t.Fatalf("FindRecentActiveEvent 异常: got=%+v want=%s err=%v", latest, ev2.EventNo, lErr)
	}
	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, ev1.EventNo, "CLOSED_VIOLATION", "整批违规裁决", "RESTRICTED"); err != nil {
		t.Fatalf("AuditEvent CLOSED_VIOLATION failed: %v", err)
	}
	var activeCnt int64
	repository.DB.Model(&model.Authorization{}).
		Where("patient_id = ? AND auth_target_id = ? AND record_id IN ? AND auth_no LIKE 'AUTH_EMG%' AND status = 'ACTIVE'", pat.ID, docExt.ID, []uint64{rec1.ID, rec2.ID}).
		Count(&activeCnt)
	if activeCnt != 0 {
		t.Fatalf("预期 CLOSED_VIOLATION 级联撤销同 BatchNo 全部 AUTH_EMG*，仍活跃=%d", activeCnt)
	}
}
