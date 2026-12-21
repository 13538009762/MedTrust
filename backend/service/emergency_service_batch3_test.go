package service_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestBatch3_EmergencyAuthAnchoredAndAuditEventHardened(t *testing.T) {
	_, _ = config.LoadConfig("../config/config.yaml")
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	blockchain.InitBlockchainService(t.TempDir(), blockchain.FabricGatewayConfig{Mode: "local"})

	unique := time.Now().UnixNano()
	doc := model.User{
		UserNo:     fmt.Sprintf("DOC_B3_EMG_%d", unique),
		Username:   fmt.Sprintf("doc_b3_emg_%d", unique),
		RealName:   "急诊测试医生",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	disabledDoc := model.User{
		UserNo:     fmt.Sprintf("DOC_B3_DIS_%d", unique),
		Username:   fmt.Sprintf("doc_b3_dis_%d", unique),
		RealName:   "已封禁医生",
		Role:       "doctor",
		HospitalID: 2,
		Status:     "DISABLED",
	}
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_B3_EMG_%d", unique),
		Username: fmt.Sprintf("pat_b3_emg_%d", unique),
		RealName: "急诊测试患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	sup := model.User{
		UserNo:   fmt.Sprintf("SUP_B3_EMG_%d", unique),
		Username: fmt.Sprintf("sup_b3_emg_%d", unique),
		RealName: "监管专员",
		Role:     "supervisor",
		Status:   "NORMAL",
	}
	repository.DB.Create(&doc)
	repository.DB.Create(&disabledDoc)
	repository.DB.Create(&pat)
	repository.DB.Create(&sup)
	defer func() {
		repository.DB.Delete(&doc)
		repository.DB.Delete(&disabledDoc)
		repository.DB.Delete(&pat)
		repository.DB.Delete(&sup)
	}()

	rec := model.MedicalRecord{
		RecordNo:   fmt.Sprintf("REC_B3_EMG_%d", unique),
		PatientID:  pat.ID,
		DoctorID:   doc.ID,
		HospitalID: doc.HospitalID,
		Status:     "COMPLETED",
		Diagnosis:  "急诊外伤",
		CreatedAt:  time.Now(),
	}
	repository.DB.Create(&rec)
	defer repository.DB.Delete(&rec)

	// 1. SubmitEmergencyAccess must anchor AUTH_EMG* onto blockchain alongside emergency event
	ev, err := service.DefaultEmergencyService.SubmitEmergencyAccess(doc.ID, rec.ID, "SHOCK", "抢救", true)
	if err != nil {
		t.Fatalf("SubmitEmergencyAccess failed: %v", err)
	}
	var emgAuth model.Authorization
	if err := repository.DB.Where("patient_id = ? AND auth_target_id = ? AND auth_no LIKE 'AUTH_EMG%'", pat.ID, doc.ID).First(&emgAuth).Error; err != nil {
		t.Fatalf("expected AUTH_EMG authorization created in DB: %v", err)
	}
	defer func() {
		repository.DB.Where("patient_id = ? AND auth_target_id = ?", pat.ID, doc.ID).Delete(&model.Authorization{})
		repository.DB.Where("event_no = ?", ev.EventNo).Delete(&model.EmergencyAccessEvent{})
	}()

	if _, ok := blockchain.DefaultService.QueryAsset(emgAuth.AuthNo); !ok {
		t.Fatalf("expected emergency authorization %s to be anchored on blockchain for future revocation", emgAuth.AuthNo)
	}

	// 2. AuditEvent rejects invalid audit_status / punishment
	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, ev.EventNo, "BOGUS", "c", ""); err == nil {
		t.Fatalf("expected invalid audit_status error")
	}
	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, ev.EventNo, "CLOSED_VIOLATION", "c", "INVALID_PUNISHMENT"); err == nil {
		t.Fatalf("expected invalid punishment error")
	}

	// 3. AuditEvent must NOT downgrade admin-DISABLED doctor to RESTRICTED
	evDis := model.EmergencyAccessEvent{
		EventNo:          fmt.Sprintf("EA_DIS_%d", unique),
		DoctorID:         disabledDoc.ID,
		PatientID:        pat.ID,
		RecordID:         rec.ID,
		SourceHospitalID: disabledDoc.HospitalID,
		TargetHospitalID: rec.HospitalID,
		EmergencyReason:  "OTHER",
		AuditStatus:      "PENDING_AUDIT",
		CreatedAt:        time.Now(),
		UpdatedAt:        time.Now(),
	}
	repository.DB.Create(&evDis)
	defer repository.DB.Where("event_no = ?", evDis.EventNo).Delete(&model.EmergencyAccessEvent{})

	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, evDis.EventNo, "CLOSED_VIOLATION", "违规", "RESTRICTED"); err != nil {
		t.Fatalf("AuditEvent for disabled doctor failed: %v", err)
	}
	var reloadedDisabled model.User
	repository.DB.First(&reloadedDisabled, disabledDoc.ID)
	if reloadedDisabled.Status != "DISABLED" {
		t.Fatalf("expected DISABLED doctor status preserved, got %q", reloadedDisabled.Status)
	}

	// 4. Terminal verdict lock: re-auditing CLOSED_VIOLATION fails
	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, evDis.EventNo, "CLOSED_APPROVED", "flip", ""); err == nil {
		t.Fatalf("expected error when modifying already-closed emergency event")
	}
}

// TestEmergency_Task6_BreakGlassHardening 验证 Task 6 破窗闭环加固：
//  1. SubmitPatientFeedback 校验枚举与终态不可逆 + 同步 REVOKE_AUTH 上链；
//  2. 患者 OBJECTED 后 24h 内禁止同一医生重复破窗（AccessEngine 与 SubmitEmergencyAccess 双端阻断）；
//  3. EvaluateRulePreScreenWithCount 修复死分支：非危重理由必报 RULE_WARN_SUSPICIOUS；
//  4. AuditEvent 并发 CAS 裁决仅允许一个成功。
func TestEmergency_Task6_BreakGlassHardening(t *testing.T) {
	cfg, _ := config.LoadConfig("../config/config.yaml")
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	blockchain.InitBlockchainService(filepath.Join(t.TempDir(), "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	service.InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)

	ts := time.Now().UnixNano()
	doc := model.User{UserNo: fmt.Sprintf("D_T6BG_%d", ts), Username: fmt.Sprintf("d_t6bg_%d", ts), RealName: "T6破窗医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	pat := model.User{UserNo: fmt.Sprintf("P_T6BG_%d", ts), Username: fmt.Sprintf("p_t6bg_%d", ts), RealName: "T6破窗患者", Role: "patient", Status: "NORMAL"}
	sup := model.User{UserNo: fmt.Sprintf("S_T6BG_%d", ts), Username: fmt.Sprintf("s_t6bg_%d", ts), RealName: "T6监管员", Role: "supervisor", Status: "NORMAL"}
	repository.DB.Create(&doc)
	repository.DB.Create(&pat)
	repository.DB.Create(&sup)
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Delete(&doc)
		repository.DB.Delete(&pat)
		repository.DB.Delete(&sup)
	})

	rec := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_T6BG_%d", ts), PatientID: pat.ID, DoctorID: 1,
		HospitalID: 1, DepartmentName: "心内科", Diagnosis: "破窗防重测试", Status: "COMPLETED", CreatedAt: time.Now(),
	}
	repository.DB.Create(&rec)
	t.Cleanup(func() { repository.DB.Delete(&rec) })

	// 1. 首次破窗成功
	ev, err := service.DefaultEmergencyService.SubmitEmergencyAccess(doc.ID, rec.ID, "SHOCK", "患者休克意识丧失急诊抢救", true)
	if err != nil {
		t.Fatalf("first SubmitEmergencyAccess failed: %v", err)
	}
	var emgAuth model.Authorization
	if err := repository.DB.Where("patient_id = ? AND auth_target_id = ? AND record_id = ? AND auth_no LIKE 'AUTH_EMG%'", pat.ID, doc.ID, rec.ID).First(&emgAuth).Error; err != nil {
		t.Fatalf("AUTH_EMG not found: %v", err)
	}

	// 2. SubmitPatientFeedback 枚举校验：非法值必须拒绝
	if err := service.DefaultEmergencyService.SubmitPatientFeedback(pat.ID, ev.EventNo, "BOGUS_STATUS", "test"); err == nil {
		t.Fatalf("【Task 6 漏洞】SubmitPatientFeedback 未拦截非法 feedback 枚举值")
	}

	// 3. 患者提交 OBJECTED：DB 与区块链均必须撤销 AUTH_EMG*，且终态不可逆
	if err := service.DefaultEmergencyService.SubmitPatientFeedback(pat.ID, ev.EventNo, "OBJECTED", "当日并未前往该院急诊"); err != nil {
		t.Fatalf("SubmitPatientFeedback OBJECTED failed: %v", err)
	}
	if err := service.DefaultEmergencyService.SubmitPatientFeedback(pat.ID, ev.EventNo, "CONFIRMED", "尝试篡改终态"); err == nil {
		t.Fatalf("【Task 6 漏洞】SubmitPatientFeedback 未阻止覆写已终态反馈 OBJECTED -> CONFIRMED")
	}
	if asset, ok := blockchain.DefaultService.QueryAsset(emgAuth.AuthNo); !ok || !strings.Contains(strings.ToUpper(fmt.Sprintf("%v", asset)), "REVOKED") {
		t.Fatalf("【Task 6 漏洞】患者 OBJECTED 后未同步 REVOKE_AUTH 上链: ok=%v asset=%+v", ok, asset)
	}

	// 4. 24h 内禁止同医生重破窗（AccessEngine 与 SubmitEmergencyAccess 均阻断）
	if dec, _ := service.DefaultAccessEngine.EvaluateAccess(doc.ID, pat.ID, rec.ID, true); dec.Allowed {
		t.Fatalf("【Task 6 漏洞】患者 OBJECTED 后 24h 内 AccessEngine 仍放行同医生重破窗: decision=%s", dec.Decision)
	}
	if _, err := service.DefaultEmergencyService.SubmitEmergencyAccess(doc.ID, rec.ID, "COMA", "再次尝试强行破窗抢救测试说明", true); err == nil {
		t.Fatalf("【Task 6 漏洞】患者 OBJECTED 后 24h 内 SubmitEmergencyAccess 仍允许同医生重破窗")
	}

	// 5. EvaluateRulePreScreenWithCount 修复死分支：非危重理由必须报 RULE_WARN_SUSPICIOUS
	nonCritical := &model.EmergencyAccessEvent{
		EmergencyReason: "ROUTINE_FOLLOWUP",
		Description:     "门诊常规病历参考阅读",
		PatientFeedback: "PENDING",
	}
	code, _ := service.DefaultEmergencyService.EvaluateRulePreScreenWithCount(nonCritical, 1)
	if code != "RULE_WARN_SUSPICIOUS" {
		t.Fatalf("【Task 6 漏洞】非危重理由初筛仍命中死分支返回 %s，预期 RULE_WARN_SUSPICIOUS", code)
	}

	// 6. AuditEvent 并发 CAS：多协程同时裁决同一待审事件，严格仅 1 次成功
	evCas := model.EmergencyAccessEvent{
		EventNo: fmt.Sprintf("EA_CAS_%d", ts), DoctorID: doc.ID, PatientID: pat.ID, RecordID: rec.ID,
		SourceHospitalID: 2, TargetHospitalID: 1, EmergencyReason: "SHOCK",
		AuditStatus: "PENDING_AUDIT", PatientFeedback: "PENDING", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	repository.DB.Create(&evCas)
	var auditWins int32
	var wg sync.WaitGroup
	statuses := []string{"CLOSED_APPROVED", "CLOSED_VIOLATION", "CLOSED_APPROVED", "CLOSED_VIOLATION"}
	for _, st := range statuses {
		wg.Add(1)
		go func(targetStatus string) {
			defer wg.Done()
			if err := service.DefaultEmergencyService.AuditEvent(sup.ID, evCas.EventNo, targetStatus, "并发裁决", ""); err == nil {
				atomic.AddInt32(&auditWins, 1)
			}
		}(st)
	}
	wg.Wait()
	if auditWins != 1 {
		t.Fatalf("【Task 6 漏洞】AuditEvent 并发 CAS 失效，预期仅 1 次终态裁决成功，实际成功 %d 次", auditWins)
	}
}

// TestEmergency_Task6_AccessRequestAndKeyUnlockHardening 验证 Task 6 调阅申请与密钥解锁加固
func TestEmergency_Task6_AccessRequestAndKeyUnlockHardening(t *testing.T) {
	cfg, _ := config.LoadConfig("../config/config.yaml")
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	blockchain.InitBlockchainService(filepath.Join(t.TempDir(), "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	service.InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(t.TempDir(), "ipfs"))
	service.InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)

	daytime := time.Date(2026, 6, 10, 14, 0, 0, 0, time.Local)
	service.DefaultAccessEngine.GetRiskEngine().SetClock(func() time.Time { return daytime })
	defer service.DefaultAccessEngine.GetRiskEngine().SetClock(nil)

	ts := time.Now().UnixNano()
	patNo := fmt.Sprintf("P_T6KU_%d", ts)
	pat := model.User{
		UserNo: patNo, Username: patNo, RealName: "T6密钥患者", Role: "patient", Status: "NORMAL",
		MedicalKeyHash: service.HashMedicalKey("778899", patNo),
	}
	docRestricted := model.User{UserNo: fmt.Sprintf("D_T6R_%d", ts), Username: fmt.Sprintf("d_t6r_%d", ts), RealName: "T6受限医生", Role: "doctor", HospitalID: 2, Status: "RESTRICTED"}
	docNormalA := model.User{UserNo: fmt.Sprintf("D_T6A_%d", ts), Username: fmt.Sprintf("d_t6a_%d", ts), RealName: "T6正常医生A", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	docNormalB := model.User{UserNo: fmt.Sprintf("D_T6B_%d", ts), Username: fmt.Sprintf("d_t6b_%d", ts), RealName: "T6正常医生B", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	docHighRisk := model.User{UserNo: fmt.Sprintf("D_T6H_%d", ts), Username: fmt.Sprintf("d_t6h_%d", ts), RealName: "T6高危医生", Role: "doctor", HospitalID: 2, Status: "NORMAL"}
	repository.DB.Create(&pat)
	repository.DB.Create(&docRestricted)
	repository.DB.Create(&docNormalA)
	repository.DB.Create(&docNormalB)
	repository.DB.Create(&docHighRisk)
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.AccessRequest{})
		repository.DB.Where("doctor_id = ?", docHighRisk.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Delete(&pat)
		repository.DB.Delete(&docRestricted)
		repository.DB.Delete(&docNormalA)
		repository.DB.Delete(&docNormalB)
		repository.DB.Delete(&docHighRisk)
	})

	rec := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_T6KU_%d", ts), PatientID: pat.ID, DoctorID: 1,
		HospitalID: 1, DepartmentName: "心内科", Diagnosis: "密钥与申请加固测试", Status: "COMPLETED", CreatedAt: time.Now(),
	}
	repository.DB.Create(&rec)
	t.Cleanup(func() { repository.DB.Delete(&rec) })

	// 1. AccessRequestService: RESTRICTED 医生禁止发起 ApplyConsent / BatchApplyConsent
	if _, err := service.DefaultAccessRequestService.ApplyConsent(context.Background(), docRestricted.ID, service.ApplyConsentInput{
		RecordID: rec.ID, Purpose: "测试受限申请", Days: 7,
	}); err == nil {
		t.Fatalf("【Task 6 漏洞】RESTRICTED 医生仍可发起 ApplyConsent")
	}

	// 2. AccessRequestService: RecordID > 0 即使客户端传 ScopeType=ALL 也必须强设 SINGLE，且计算真实风险分（非硬编码 15）
	ar, err := service.DefaultAccessRequestService.ApplyConsent(context.Background(), docNormalA.ID, service.ApplyConsentInput{
		RecordID: rec.ID, ScopeType: "ALL", Purpose: "测试越权范围与真实风控分", Days: 7,
	})
	if err != nil {
		t.Fatalf("ApplyConsent failed: %v", err)
	}
	if ar.ScopeType != "SINGLE" {
		t.Fatalf("【Task 6 漏洞】RecordID>0 时未强制 ScopeType=SINGLE，存在单条扩权全档漏洞: got=%s", ar.ScopeType)
	}
	if ar.RiskScore < 45 {
		t.Fatalf("【Task 6 漏洞】跨院无授权申请仍使用硬编码低分而非真实 RiskEngine 评分: got score=%d level=%s", ar.RiskScore, ar.RiskLevel)
	}

	// 3. AccessRequestService: 过期申请拒绝审批 + 并发审批 CAS 防重
	expiredReq := model.AccessRequest{
		RequestNo: fmt.Sprintf("REQ_EXP_%d", ts), DoctorID: docNormalA.ID, PatientID: pat.ID, RecordID: rec.ID,
		ScopeType: "SINGLE", Status: "PENDING", Days: 7, ExpireAt: time.Now().Add(-1 * time.Hour), CreatedAt: time.Now().Add(-2 * time.Hour),
	}
	repository.DB.Create(&expiredReq)
	if _, err := service.DefaultAccessRequestService.ApproveRequest(context.Background(), pat.ID, &expiredReq); err == nil {
		t.Fatalf("【Task 6 漏洞】ApproveRequest 未拦截已过期调阅申请")
	}

	casReq := model.AccessRequest{
		RequestNo: fmt.Sprintf("REQ_CAS_%d", ts), DoctorID: docNormalA.ID, PatientID: pat.ID, RecordID: rec.ID,
		ScopeType: "SINGLE", Status: "PENDING", Days: 7, ExpireAt: time.Now().Add(24 * time.Hour), CreatedAt: time.Now(),
	}
	repository.DB.Create(&casReq)
	var approveWins int32
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reqCopy := casReq
			if _, err := service.DefaultAccessRequestService.ApproveRequest(context.Background(), pat.ID, &reqCopy); err == nil {
				atomic.AddInt32(&approveWins, 1)
			}
		}()
	}
	wg.Wait()
	if approveWins != 1 {
		t.Fatalf("【Task 6 漏洞】ApproveRequest 并发 CAS 防重失效，预期成功 1 次，实际 %d 次", approveWins)
	}

	// 4. KeyUnlockService: 超过 30 天必须拒绝
	if _, _, err := service.DefaultKeyUnlockService.UnlockPatientByKey(context.Background(), docNormalA.ID, service.UnlockPatientByKeyInput{
		PatientID: pat.ID, MedicalKey: "778899", Days: 60,
	}); err == nil {
		t.Fatalf("【Task 6 漏洞】KeyUnlockService 允许 Days=60 突破 30 天上限")
	}

	// 5. KeyUnlockService: 并发错误密钥严格 5 次锁定单医生，且严禁跨医生误锁患者 (docNormalB 仍可正常解锁 + 推送患者 SSE)
	var wrongFails, lockedHits int32
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, uErr := service.DefaultKeyUnlockService.UnlockPatientByKey(context.Background(), docNormalA.ID, service.UnlockPatientByKeyInput{
				PatientID: pat.ID, MedicalKey: "000000", Days: 7,
			})
			if uErr != nil {
				if strings.Contains(uErr.Error(), "锁定") || strings.Contains(uErr.Error(), "5 次") {
					atomic.AddInt32(&lockedHits, 1)
				} else {
					atomic.AddInt32(&wrongFails, 1)
				}
			}
		}()
	}
	wg.Wait()
	if wrongFails > 4 || lockedHits == 0 {
		t.Fatalf("【Task 6 漏洞】并发密钥解锁未按单医生串行严格 5 次锁定: wrongFails=%d lockedHits=%d", wrongFails, lockedHits)
	}
	if locked, _ := service.IsKeyUnlockLocked(docNormalA.ID, pat.ID); !locked {
		t.Fatalf("docNormalA 连续错误 5 次后应处于锁定状态")
	}
	if locked, _ := service.IsKeyUnlockLocked(docNormalB.ID, pat.ID); locked {
		t.Fatalf("【Task 6 漏洞】docNormalA 触发锁定竟跨医生封锁了 docNormalB 对患者的合法解锁")
	}

	// 6. KeyUnlockService: docNormalB 正确解锁必须推送 SSE 通知患者
	ch := sse.Default.Subscribe(pat.ID)
	defer sse.Default.Unsubscribe(pat.ID, ch)
	if _, err := service.DefaultKeyUnlockService.UnlockByKey(context.Background(), docNormalB.ID, service.UnlockByKeyInput{
		RecordID: rec.ID, MedicalKey: "778899", Days: 7,
	}); err != nil {
		t.Fatalf("正常医生 docNormalB 合法解锁失败: %v", err)
	}
	select {
	case evt := <-ch:
		if evt.Type != "key_unlock" {
			t.Fatalf("预期患者收到 key_unlock SSE 通知，实际收到 type=%s", evt.Type)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("【Task 6 漏洞】密钥解锁成功后未向患者推送 SSE 实时通知")
	}

	// 7. KeyUnlockService: HIGH 风险医生（30天历史违规 + 批量跨患者访问 >= 60）必须被拦截
	repository.DB.Create(&model.EmergencyAccessEvent{
		EventNo: fmt.Sprintf("EA_VIOL_%d", ts), DoctorID: docHighRisk.ID, PatientID: pat.ID, RecordID: rec.ID,
		SourceHospitalID: 2, TargetHospitalID: 1, EmergencyReason: "OTHER",
		AuditStatus: "CLOSED_VIOLATION", PatientFeedback: "OBJECTED", CreatedAt: time.Now().Add(-2 * time.Hour), UpdatedAt: time.Now(),
	})
	for p := uint64(1); p <= 6; p++ {
		service.DefaultAccessEngine.RecordSuccessfulAccess(docHighRisk.ID, 50000+p)
	}
	// D1(15) + H1(35) + F2(20) = 70 (HIGH)
	if _, err := service.DefaultKeyUnlockService.UnlockByKey(context.Background(), docHighRisk.ID, service.UnlockByKeyInput{
		RecordID: rec.ID, MedicalKey: "778899", Days: 7,
	}); err == nil {
		t.Fatalf("【Task 6 漏洞】HIGH 风险医生仍通过 KeyUnlockService 绕过风控解锁病历")
	}

	// 8. AuditRepository.RecentAuditAccessCountWithErr 30s 同患者子资源 DB 级去重验证
	now := time.Now()
	auditBatch := []model.AuditLog{
		{UserID: docNormalB.ID, OperationType: "ACCESS_EVALUATE", TargetType: "RECORD", TargetID: rec.RecordNo, Result: "ALLOWED", CreatedAt: now.Add(-15 * time.Second)},
		{UserID: docNormalB.ID, OperationType: "ACCESS_EVALUATE", TargetType: "RECORD", TargetID: rec.RecordNo, Result: "ALLOWED", CreatedAt: now.Add(-14 * time.Second)},
		{UserID: docNormalB.ID, OperationType: "ACCESS_EVALUATE", TargetType: "RECORD", TargetID: rec.RecordNo, Result: "ALLOWED", CreatedAt: now.Add(-12 * time.Second)},
		{UserID: docNormalB.ID, OperationType: "ACCESS", TargetType: "RECORD", TargetID: rec.RecordNo, Result: "SUCCESS", CreatedAt: now.Add(-10 * time.Second)},
		{UserID: docNormalB.ID, OperationType: "ACCESS_EVALUATE", TargetType: "RECORD", TargetID: rec.RecordNo, Result: "ALLOWED", CreatedAt: now.Add(-8 * time.Second)},
	}
	for i := range auditBatch {
		repository.DB.Create(&auditBatch[i])
	}
	t.Cleanup(func() {
		repository.DB.Where("user_id = ? AND target_id = ?", docNormalB.ID, rec.RecordNo).Delete(&model.AuditLog{})
	})
	dedupCnt, dbErr := repository.DefaultAuditRepository.RecentAuditAccessCountWithErr(docNormalB.ID, pat.ID, 5*time.Minute)
	if dbErr != nil || dedupCnt != 1 {
		t.Fatalf("【Task 6 漏洞】DB 审计日志 30s 内 5 次同患者子资源加载未去重为 1 次: count=%d err=%v", dedupCnt, dbErr)
	}
}

func TestSUP02_PatientObjectionReopensClosedApprovedAndRevokes24hFollowup(t *testing.T) {
	_, _ = config.LoadConfig("../config/config.yaml")
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	blockchain.InitBlockchainService(t.TempDir(), blockchain.FabricGatewayConfig{Mode: "local"})

	ts := time.Now().UnixNano()
	doc := model.User{
		UserNo: fmt.Sprintf("DOC_S2_%d", ts), Username: fmt.Sprintf("doc_s2_%d", ts),
		RealName: "破窗重开医生", Role: "doctor", HospitalID: 2, Status: "NORMAL",
	}
	pat := model.User{
		UserNo: fmt.Sprintf("PAT_S2_%d", ts), Username: fmt.Sprintf("pat_s2_%d", ts),
		RealName: "破窗重开患者", Role: "patient", Status: "NORMAL",
	}
	sup := model.User{
		UserNo: fmt.Sprintf("SUP_S2_%d", ts), Username: fmt.Sprintf("sup_s2_%d", ts),
		RealName: "破窗重开监管", Role: "supervisor", Status: "NORMAL",
	}
	for _, u := range []*model.User{&doc, &pat, &sup} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}
	rec := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_S2_%d", ts), PatientID: pat.ID, DoctorID: 1,
		HospitalID: 1, DepartmentName: "心内科", Diagnosis: "SUP02测试", Status: "COMPLETED", CreatedAt: time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create rec failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.EmergencyAccessEvent{})
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Where("user_id IN ?", []uint64{doc.ID, pat.ID, sup.ID}).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&doc)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&sup)
	})

	// Subscribe supervisor SSE channel to assert emergency_reopened push
	supCh := sse.Default.Subscribe(sup.ID)
	defer sse.Default.Unsubscribe(sup.ID, supCh)

	ev, err := service.DefaultEmergencyService.SubmitEmergencyAccess(doc.ID, rec.ID, "SHOCK", "急危重症抢救需调阅过敏与用药史", true)
	if err != nil {
		t.Fatalf("SubmitEmergencyAccess failed: %v", err)
	}
	// Supervisor closes as CLOSED_APPROVED while patient feedback is still PENDING
	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, ev.EventNo, "CLOSED_APPROVED", "先行合规结案", "NORMAL"); err != nil {
		t.Fatalf("AuditEvent CLOSED_APPROVED failed: %v", err)
	}
	// Patient later submits OBJECTED -> must auto-reopen to UNDER_INVESTIGATION, revoke AUTH_EMG*, and push SSE
	reason := "本人当日未在该院就诊，申请监管重开核查"
	if err := service.DefaultEmergencyService.SubmitPatientFeedback(pat.ID, ev.EventNo, "OBJECTED", reason); err != nil {
		t.Fatalf("SubmitPatientFeedback OBJECTED failed: %v", err)
	}

	var refreshedEv model.EmergencyAccessEvent
	if err := repository.DB.Where("event_no = ?", ev.EventNo).First(&refreshedEv).Error; err != nil {
		t.Fatalf("reload event failed: %v", err)
	}
	if refreshedEv.AuditStatus != "UNDER_INVESTIGATION" {
		t.Fatalf("SUP-02 expected CLOSED_APPROVED -> UNDER_INVESTIGATION on OBJECTED, got %s", refreshedEv.AuditStatus)
	}
	if refreshedEv.PatientFeedback != "OBJECTED" {
		t.Fatalf("expected patient_feedback=OBJECTED, got %s", refreshedEv.PatientFeedback)
	}
	var activeEmgCnt int64
	repository.DB.Model(&model.Authorization{}).
		Where("patient_id = ? AND auth_target_id = ? AND record_id = ? AND auth_no LIKE 'AUTH_EMG%' AND status = 'ACTIVE'", pat.ID, doc.ID, rec.ID).
		Count(&activeEmgCnt)
	if activeEmgCnt != 0 {
		t.Fatalf("SUP-02 expected 24h AUTH_EMG* revoked on reopen, still found %d ACTIVE", activeEmgCnt)
	}
	if repository.DefaultEmergencyRepository.CountPendingAudits() == 0 {
		t.Fatalf("expected CountPendingAudits to include reopened UNDER_INVESTIGATION event")
	}

	select {
	case msg := <-supCh:
		if msg.Type != "emergency_reopened" {
			t.Fatalf("expected SSE type=emergency_reopened, got %s", msg.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("expected emergency_reopened SSE notification sent to supervisor")
	}

	// SUP-03: LiftDoctorRestriction persists comment in audit_logs.reason
	if err := repository.DefaultUserRepository.UpdateStatus(doc.ID, "RESTRICTED"); err != nil {
		t.Fatalf("restrict doctor failed: %v", err)
	}
	liftReason := "经核查整改完成并考核合格，准予复权"
	if err := service.DefaultEmergencyService.LiftDoctorRestriction(sup.ID, doc.ID, liftReason); err != nil {
		t.Fatalf("LiftDoctorRestriction failed: %v", err)
	}
	var liftLog model.AuditLog
	if err := repository.DB.Where("user_id = ? AND operation_type = 'UNRESTRICT_DOCTOR' AND target_id = ?", sup.ID, fmt.Sprintf("%d", doc.ID)).
		Order("id desc").First(&liftLog).Error; err != nil {
		t.Fatalf("expected UNRESTRICT_DOCTOR audit log persisted: %v", err)
	}
	if liftLog.Reason != liftReason {
		t.Fatalf("SUP-03 expected audit_logs.reason=%q, got %q", liftReason, liftLog.Reason)
	}
}
