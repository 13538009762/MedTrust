package service

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

func initWave5ServiceEnv(t *testing.T) {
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
	InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(tmp, "ipfs"))
	InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)
}

func TestWave5_AuditTruncationAndDrainToConsistency(t *testing.T) {
	initWave5ServiceEnv(t)
	ts := time.Now().UnixNano()

	longReason := strings.Repeat("中", 400)
	longUA := strings.Repeat("A", 400)
	targetID := fmt.Sprintf("W5_AUD_%d", ts)

	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        1,
		OperationType: "WAVE5_TRUNC_TEST",
		TargetType:    "RECORD",
		TargetID:      targetID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		Source:        "WEB",
		Reason:        longReason,
		UserAgent:     longUA,
	})
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("target_id = ?", targetID).Delete(&model.AuditLog{})
	})

	var dbLog model.AuditLog
	if err := repository.DB.Where("target_id = ?", targetID).First(&dbLog).Error; err != nil {
		t.Fatalf("expected truncated audit log persisted in MySQL, got err: %v", err)
	}
	if !utf8.ValidString(dbLog.Reason) || utf8.RuneCountInString(dbLog.Reason) != 255 {
		t.Fatalf("expected valid UTF-8 Reason truncated to 255 runes, got runes=%d valid=%v", utf8.RuneCountInString(dbLog.Reason), utf8.ValidString(dbLog.Reason))
	}
	if len(dbLog.UserAgent) != 255 {
		t.Fatalf("expected UserAgent truncated to 255, got %d", len(dbLog.UserAgent))
	}

	// 测试隔离通道 drainRemainingAuditJobsToConsistency（绝不关闭全局 auditChainQueue）
	logID1 := fmt.Sprintf("LOG-W5-D1-%d", ts)
	logID2 := fmt.Sprintf("LOG-W5-D2-%d", ts)
	ch := make(chan auditChainJob, 4)
	ch <- auditChainJob{logID: logID1, payload: map[string]interface{}{"k": "v1"}}
	ch <- auditChainJob{logID: logID2, payload: map[string]interface{}{"k": "v2"}}
	t.Cleanup(func() {
		repository.DB.Unscoped().Where("business_id IN ?", []string{logID1, logID2}).Delete(&model.ConsistencyTask{})
	})

	drained := drainRemainingAuditJobsToConsistency(ch, "测试停机排空")
	if drained != 2 {
		t.Fatalf("expected drained=2, got %d", drained)
	}
	var cnt int64
	repository.DB.Model(&model.ConsistencyTask{}).Where("business_id IN ? AND status = ?", []string{logID1, logID2}, "PENDING_RETRY").Count(&cnt)
	if cnt != 2 {
		t.Fatalf("expected 2 PENDING_RETRY tasks in consistency_tasks, got %d", cnt)
	}
}

func TestWave5_AccountGovernanceConcurrencyDiffAndResign(t *testing.T) {
	initWave5ServiceEnv(t)
	ts := time.Now().UnixNano()

	hosp := model.Hospital{HospitalNo: fmt.Sprintf("H_W5G_%d", ts), Name: "W5治理医院", Level: "三甲", Status: 1}
	repository.DB.Create(&hosp)
	adm := model.User{UserNo: fmt.Sprintf("ADM_W5G_%d", ts), Username: fmt.Sprintf("adm_w5g_%d", ts), RealName: "W5管理员", Role: "admin", Status: "NORMAL"}
	doc := model.User{UserNo: fmt.Sprintf("DOC_W5G_%d", ts), Username: fmt.Sprintf("doc_w5g_%d", ts), RealName: "原名张", IDCard: "110101199001011234", Role: "doctor", HospitalID: hosp.ID, Status: "NORMAL"}
	tech := model.User{UserNo: fmt.Sprintf("TECH_W5G_%d", ts), Username: fmt.Sprintf("tech_w5g_%d", ts), RealName: "W5技师", Role: "technician", HospitalID: hosp.ID, Status: "NORMAL"}
	pat := model.User{UserNo: fmt.Sprintf("PAT_W5G_%d", ts), Username: fmt.Sprintf("pat_w5g_%d", ts), RealName: "W5患者", Role: "patient", Status: "NORMAL"}
	for _, u := range []*model.User{&adm, &doc, &tech, &pat} {
		repository.DB.Create(u)
	}

	// 1. 并发提交 8 个相同工单 -> 最多允许 1 条 PENDING
	var wg sync.WaitGroup
	var okCnt, dupCnt int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := DefaultAccountGovernanceService.SubmitRequest(doc.ID, SubmitAccountRequestInput{
				RequestType: AccountRequestTypeIdentityUpdate,
				NewRealName: "新名张",
				Reason:      "户籍更名并发测试",
			}, "127.0.0.1", "test")
			if err == nil {
				atomic.AddInt32(&okCnt, 1)
			} else if errors.Is(err, ErrDuplicatePendingAccountRequest) {
				atomic.AddInt32(&dupCnt, 1)
			}
		}()
	}
	wg.Wait()
	if okCnt != 1 || dupCnt != 7 {
		t.Fatalf("expected exactly 1 ok and 7 duplicate errors, got ok=%d dup=%d", okCnt, dupCnt)
	}

	var acr model.AccountChangeRequest
	repository.DB.Where("user_id = ? AND status = ?", doc.ID, AccountRequestStatusPending).First(&acr)

	// 2. 审批前管理员并发更新了 doc.IDCard -> diff-only 实名审批仅改 real_name，不覆写 id_card
	updatedIDCard := "110101199001018888"
	repository.DB.Model(&doc).Update("id_card", updatedIDCard)
	if _, _, err := DefaultAccountGovernanceService.ReviewRequest(acr.ID, adm.ID, ReviewAccountRequestInput{
		Decision:      AccountRequestStatusApproved,
		ReviewComment: "同意更名",
	}, "127.0.0.1", "test"); err != nil {
		t.Fatalf("ReviewRequest IDENTITY_UPDATE failed: %v", err)
	}
	var docAfter model.User
	repository.DB.First(&docAfter, doc.ID)
	if docAfter.RealName != "新名张" || docAfter.IDCard != updatedIDCard {
		t.Fatalf("expected diff-only update (RealName=新名张, IDCard=%s), got RealName=%s IDCard=%s", updatedIDCard, docAfter.RealName, docAfter.IDCard)
	}

	// 3. 离职：技师持有 PROCESSING 检查单 -> ForceConfirm=false 触发 409；true 时释放检查单为 PENDING 且回写授权 revoke_tx_id
	rec := model.MedicalRecord{
		RecordNo: fmt.Sprintf("REC_W5G_%d", ts), PatientID: pat.ID, DoctorID: doc.ID, HospitalID: hosp.ID,
		Status: "PROCESSING_EXAM", CreatedAt: time.Now(),
	}
	repository.DB.Create(&rec)
	ord := model.MedicalExamOrder{
		OrderNo: fmt.Sprintf("ORD_W5G_%d", ts), RecordID: rec.ID, PatientID: pat.ID, DoctorID: doc.ID,
		HospitalID: hosp.ID, ExamItem: "血常规", Status: "PROCESSING", TechnicianID: tech.ID, TechnicianName: tech.RealName,
		CreatedAt: time.Now(),
	}
	repository.DB.Create(&ord)
	auth := model.Authorization{
		AuthNo: fmt.Sprintf("AUTH_W5G_%d", ts), PatientID: pat.ID, AuthTargetType: "DOCTOR", AuthTargetID: tech.ID,
		ScopeType: "ALL", StartTime: time.Now().Add(-time.Hour), EndTime: time.Now().Add(24 * time.Hour),
		Status: "ACTIVE", CreatedAt: time.Now().Add(-time.Hour),
	}
	repository.DB.Create(&auth)

	t.Cleanup(func() {
		repository.DB.Unscoped().Where("user_id IN ?", []uint64{doc.ID, tech.ID}).Delete(&model.AccountChangeRequest{})
		repository.DB.Unscoped().Delete(&ord)
		repository.DB.Unscoped().Delete(&auth)
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Where("target_id IN ?", []string{acr.RequestNo, tech.UserNo}).Delete(&model.AuditLog{})
		repository.DB.Unscoped().Delete(&adm)
		repository.DB.Unscoped().Delete(&doc)
		repository.DB.Unscoped().Delete(&tech)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&hosp)
	})

	if _, err := DefaultAccountGovernanceService.AdminDirectResign(tech.ID, adm.ID, AdminResignInput{
		Reason: "调离岗位测试", ForceConfirm: false,
	}, "127.0.0.1", "test"); err == nil || !errors.Is(err, ErrOffboardingHandoverRequired) {
		t.Fatalf("expected ErrOffboardingHandoverRequired for technician with PROCESSING order, got %v", err)
	}

	if _, err := DefaultAccountGovernanceService.AdminDirectResign(tech.ID, adm.ID, AdminResignInput{
		Reason: "确认交接离职", ForceConfirm: true,
	}, "127.0.0.1", "test"); err != nil {
		t.Fatalf("AdminDirectResign with ForceConfirm failed: %v", err)
	}

	var ordAfter model.MedicalExamOrder
	repository.DB.First(&ordAfter, ord.ID)
	if ordAfter.Status != "PENDING" || ordAfter.TechnicianID != 0 || ordAfter.TechnicianName != "" {
		t.Fatalf("expected PROCESSING exam order released back to PENDING/0, got %+v", ordAfter)
	}
	var authAfter model.Authorization
	repository.DB.First(&authAfter, auth.ID)
	if authAfter.Status != "REVOKED" || authAfter.RevokeTxID == "" {
		t.Fatalf("expected revoked authorization to persist revoke_tx_id, got status=%s tx=%q", authAfter.Status, authAfter.RevokeTxID)
	}
}

func TestWave5_AuditRepoFiltersAndFunnelStats(t *testing.T) {
	initWave5ServiceEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{UserNo: fmt.Sprintf("P_W5F_%d", ts), Username: fmt.Sprintf("p_w5f_%d", ts), RealName: "W5漏斗患者", Role: "patient", Status: "NORMAL"}
	repository.DB.Create(&pat)
	otherLog := model.AuditLog{
		LogID: fmt.Sprintf("LOG_W5O_%d", ts), UserID: 999999, OperationType: "TEST", TargetType: "PATIENT", TargetID: "", Result: "SUCCESS", RiskLevel: "LOW", CreatedAt: time.Now(),
	}
	authLog := model.AuditLog{
		LogID: fmt.Sprintf("LOG_W5A_%d", ts), UserID: 999999, OperationType: "AUTHORIZE", TargetType: "AUTHORIZATION", TargetID: fmt.Sprintf("AUTH_W5F_%d", ts), Result: "SUCCESS", RiskLevel: "LOW", CreatedAt: time.Now(),
	}
	futureAuth := model.Authorization{
		AuthNo: fmt.Sprintf("AUTH_W5FUT_%d", ts), PatientID: pat.ID, AuthTargetType: "DOCTOR", AuthTargetID: 1,
		ScopeType: "ALL", StartTime: time.Now().Add(24 * time.Hour), EndTime: time.Now().Add(48 * time.Hour),
		Status: "ACTIVE", CreatedAt: time.Now(),
	}
	repository.DB.Create(&otherLog)
	repository.DB.Create(&authLog)
	repository.DB.Create(&futureAuth)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&otherLog)
		repository.DB.Unscoped().Delete(&authLog)
		repository.DB.Unscoped().Delete(&futureAuth)
		repository.DB.Unscoped().Delete(&pat)
	})

	_, _, _, activeBefore := repository.DefaultAuditRepository.GetAuthFunnelStats()
	repository.DB.Model(&futureAuth).Update("start_time", time.Now().Add(-time.Hour))
	_, _, _, activeAfter := repository.DefaultAuditRepository.GetAuthFunnelStats()
	if activeAfter != activeBefore+1 {
		t.Fatalf("expected future-dated auth excluded from active funnel stats: before=%d after=%d", activeBefore, activeAfter)
	}

	filter := &repository.PatientAuditFilter{
		PatientID: pat.ID,
		UserNo:    "", // 刻意置空验证不会命中 target_id='' 的无关日志
		AuthNos:   []string{authLog.TargetID},
	}
	logs, err := repository.DefaultAuditRepository.ListAuditLogsWithFilter("", "", filter, 50)
	if err != nil {
		t.Fatalf("ListAuditLogsWithFilter failed: %v", err)
	}
	var sawAuth, sawOther bool
	for _, l := range logs {
		if l.LogID == authLog.LogID {
			sawAuth = true
		}
		if l.LogID == otherLog.LogID {
			sawOther = true
		}
	}
	if !sawAuth || sawOther {
		t.Fatalf("expected AUTHORIZATION log matched and blank target_id excluded, sawAuth=%v sawOther=%v", sawAuth, sawOther)
	}
}
