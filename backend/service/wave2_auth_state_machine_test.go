package service_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func TestWave2_LiftRestrictionCannotResurrectResignedAndLoginBlocksResigned(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}

	ts := time.Now().UnixNano()
	hash, _ := bcrypt.GenerateFromPassword([]byte("StrongPass2026!"), bcrypt.DefaultCost)

	// 1. 并发执行 LiftDoctorRestriction 与 AdminDirectResign，绝不允许出现 status=NORMAL && deactivated_reason=RESIGNED
	doc := model.User{
		UserNo:       fmt.Sprintf("DOC_W2_RACE_%d", ts),
		Username:     fmt.Sprintf("doc_w2_race_%d", ts),
		RealName:     "并发离职解限医生",
		PasswordHash: string(hash),
		Role:         "doctor",
		HospitalID:   1,
		Status:       "RESTRICTED",
	}
	if err := repository.DB.Create(&doc).Error; err != nil {
		t.Fatalf("create doc failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&doc)
	})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = service.DefaultEmergencyService.LiftDoctorRestriction(1, doc.ID, "并发解除限制")
	}()
	go func() {
		defer wg.Done()
		_, _ = service.DefaultAccountGovernanceService.AdminDirectResign(doc.ID, 1, service.AdminResignInput{
			Reason:       "并发离职归档",
			ForceConfirm: true,
		}, "127.0.0.1", "wave2-test")
	}()
	wg.Wait()

	var after model.User
	repository.DB.First(&after, doc.ID)
	if after.DeactivatedReason == service.DeactivatedReasonResigned && after.Status != "DISABLED" {
		t.Fatalf("【严重漏洞】离职账号被并发 LiftDoctorRestriction 复活! status=%s reason=%s", after.Status, after.DeactivatedReason)
	}

	// 2. 即使库中异常出现 status=NORMAL + deactivated_reason=RESIGNED，LoginWithContext 仍必须无条件拦截
	resignedAnomaly := model.User{
		UserNo:            fmt.Sprintf("DOC_W2_RES_%d", ts),
		Username:          fmt.Sprintf("doc_w2_res_%d", ts),
		RealName:          "异常离职态测试",
		PasswordHash:      string(hash),
		Role:              "doctor",
		HospitalID:        1,
		Status:            "NORMAL",
		DeactivatedReason: service.DeactivatedReasonResigned,
	}
	repository.DB.Create(&resignedAnomaly)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&resignedAnomaly)
	})
	if tok, _, err := service.DefaultAuthService.Login(resignedAnomaly.Username, "StrongPass2026!"); err == nil || tok != "" {
		t.Fatalf("【严重漏洞】离职归档账号在异常 status=NORMAL 下竟仍可登录")
	}
	if err := service.DefaultEmergencyService.LiftDoctorRestriction(1, resignedAnomaly.ID, "拒绝复活"); err == nil {
		t.Fatalf("LiftDoctorRestriction must reject RESIGNED account")
	}
}

func TestWave2_RegisterPatientChecksUserNoPhoneAndTrim(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	ts := time.Now().UnixNano()
	existingUserNo := fmt.Sprintf("STAFF_UNO_%d", ts)
	existingPhone := fmt.Sprintf("139%08d", ts%100000000)

	existing := model.User{
		UserNo:   existingUserNo,
		Username: fmt.Sprintf("staff_u_%d", ts),
		RealName: "存量员工",
		Role:     "doctor",
		Phone:    existingPhone,
		Status:   "NORMAL",
	}
	repository.DB.Create(&existing)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&existing)
	})

	// 1. 用户名与既有 user_no 碰撞必须被拒绝
	if _, err := service.DefaultAuthService.RegisterPatient("  "+existingUserNo+"  ", "StrongPass2026!", "碰撞患者", "", ""); err == nil {
		t.Fatalf("RegisterPatient MUST reject username colliding with existing user_no")
	}

	// 2. 手机号重复必须被拒绝
	if _, err := service.DefaultAuthService.RegisterPatient(fmt.Sprintf("pat_dupph_%d", ts), "StrongPass2026!", "重号患者", "", existingPhone); err == nil {
		t.Fatalf("RegisterPatient MUST reject duplicate phone number")
	}

	// 3. 首尾带空格的合法用户名应被 trim 后落库
	okUserName := fmt.Sprintf("pat_trim_%d", ts)
	created, err := service.DefaultAuthService.RegisterPatient("  "+okUserName+"  ", "StrongPass2026!", "合法患者", "", "")
	if err != nil {
		t.Fatalf("valid RegisterPatient failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&model.User{}, created.ID)
	})
	if created.Username != okUserName {
		t.Fatalf("expected trimmed username %q, got %q", okUserName, created.Username)
	}
}

func TestWave2_AuditEventDisabledBumpsPwdChangedAndFixedWindowTTL(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	ts := time.Now().UnixNano()
	doc := model.User{
		UserNo:              fmt.Sprintf("DOC_W2_AUD_%d", ts),
		Username:            fmt.Sprintf("doc_w2_aud_%d", ts),
		RealName:            "惩戒吊销会话医生",
		Role:                "doctor",
		HospitalID:          1,
		Status:              "NORMAL",
		PasswordChangedAtNs: time.Now().Add(1 * time.Hour).UnixNano(), // 模拟未来时钟戳测试单调递增
	}
	repository.DB.Create(&doc)
	prevNs := doc.PasswordChangedAtNs

	ev := model.EmergencyAccessEvent{
		EventNo:         fmt.Sprintf("EA_W2_DIS_%d", ts),
		DoctorID:        doc.ID,
		PatientID:       1,
		RecordID:        1,
		EmergencyReason: "RESCUE",
		Description:     "违规测试",
		AuditStatus:     "PENDING_AUDIT",
		CreatedAt:       time.Now(),
	}
	repository.DB.Create(&ev)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&ev)
		repository.DB.Unscoped().Delete(&doc)
	})

	if err := service.DefaultEmergencyService.AuditEvent(1, ev.EventNo, "CLOSED_VIOLATION", "严重违规停用", "DISABLED"); err != nil {
		t.Fatalf("AuditEvent DISABLED failed: %v", err)
	}
	var after model.User
	repository.DB.First(&after, doc.ID)
	if after.Status != "DISABLED" || after.DeactivatedReason != "SUPERVISOR_DISABLED" || after.DeactivatedAt == nil {
		t.Fatalf("expected DISABLED + SUPERVISOR_DISABLED + deactivated_at, got status=%s reason=%s at=%v", after.Status, after.DeactivatedReason, after.DeactivatedAt)
	}
	if after.PasswordChangedAtNs <= prevNs {
		t.Fatalf("expected monotonic password_changed_at_ns > %d, got %d", prevNs, after.PasswordChangedAtNs)
	}

	// 验证 MemoryCache.IncrFixedWindow 固定窗口不重置过期时间
	c := repository.NewMemoryCacheWithCap(1*time.Minute, 10)
	defer c.Close()
	if got := c.IncrFixedWindow("fw:k", 80*time.Millisecond); got != 1 {
		t.Fatalf("expected 1, got %d", got)
	}
	time.Sleep(50 * time.Millisecond)
	if got := c.IncrFixedWindow("fw:k", 80*time.Millisecond); got != 2 {
		t.Fatalf("expected 2, got %d", got)
	}
	time.Sleep(45 * time.Millisecond) // 距首次写入已过 95ms > 80ms，若被错误重置则会仍为 2
	if got := c.IncrFixedWindow("fw:k", 80*time.Millisecond); got != 1 {
		t.Fatalf("expected fixed window to expire and reset to 1, got %d", got)
	}
}
