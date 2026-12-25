package controller_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/repository"
)

func TestWave5_RouterRBACLimitsAdminIsolationAndListUsersFilters(t *testing.T) {
	r := initHighVulnTestEnv(t)
	ts := time.Now().UnixNano()

	adm := model.User{UserNo: fmt.Sprintf("ADM_W5_%d", ts), Username: fmt.Sprintf("adm_w5_%d", ts), RealName: "W5管理员", Role: "admin", Status: "NORMAL"}
	sup := model.User{UserNo: fmt.Sprintf("SUP_W5_%d", ts), Username: fmt.Sprintf("sup_w5_%d", ts), RealName: "W5监管", Role: "supervisor", Status: "NORMAL"}
	pat := model.User{UserNo: fmt.Sprintf("PAT_W5_%d", ts), Username: fmt.Sprintf("pat_w5_%d", ts), RealName: "张三丰", Role: "patient", Status: "NORMAL"}
	docNorm := model.User{UserNo: fmt.Sprintf("DOCN_W5_%d", ts), Username: fmt.Sprintf("docn_w5_%d", ts), RealName: fmt.Sprintf("W5正常医生_%d", ts), Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	docRestr := model.User{UserNo: fmt.Sprintf("DOCR_W5_%d", ts), Username: fmt.Sprintf("docr_w5_%d", ts), RealName: fmt.Sprintf("W5受限医生_%d", ts), Role: "doctor", HospitalID: 1, Status: "RESTRICTED"}
	for _, u := range []*model.User{&adm, &sup, &pat, &docNorm, &docRestr} {
		repository.DB.Create(u)
	}
	ev := model.EmergencyAccessEvent{
		EventNo: fmt.Sprintf("EA_W5_%d", ts), DoctorID: docNorm.ID, PatientID: pat.ID, RecordID: 1,
		SourceHospitalID: 2, TargetHospitalID: 1, EmergencyReason: "COMA",
		Description: "机密临床抢救叙述_ABC", PatientComment: "患者机密申诉_XYZ",
		AuditStatus: "PENDING_AUDIT", PatientFeedback: "OBJECTED", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	repository.DB.Create(&ev)
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&ev)
		for _, u := range []*model.User{&adm, &sup, &pat, &docNorm, &docRestr} {
			repository.DB.Unscoped().Delete(u)
		}
	})

	// 1. supervisor 访问 /medical-records/:id/download 直接在路由中间件拦截 403
	reqDL := httptest.NewRequest(http.MethodGet, "/api/v1/medical-records/1/download", nil)
	reqDL.Header.Set("Authorization", authHeader(t, &sup))
	wDL := httptest.NewRecorder()
	r.ServeHTTP(wDL, reqDL)
	if wDL.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for supervisor download at router layer, got %d body=%s", wDL.Code, wDL.Body.String())
	}

	// 2. admin 查看 /supervisor/emergency-events 必须隔离临床叙述并脱敏患者姓名
	reqAdmEv := httptest.NewRequest(http.MethodGet, "/api/v1/supervisor/emergency-events", nil)
	reqAdmEv.Header.Set("Authorization", authHeader(t, &adm))
	wAdmEv := httptest.NewRecorder()
	r.ServeHTTP(wAdmEv, reqAdmEv)
	if wAdmEv.Code != http.StatusOK {
		t.Fatalf("admin list emergency events expected 200, got %d", wAdmEv.Code)
	}
	if strings.Contains(wAdmEv.Body.String(), "机密临床抢救叙述_ABC") || strings.Contains(wAdmEv.Body.String(), "患者机密申诉_XYZ") || strings.Contains(wAdmEv.Body.String(), "张三丰") {
		t.Fatalf("admin response leaked clinical narrative or full patient name: %s", wAdmEv.Body.String())
	}

	// supervisor 仍可看到完整叙述
	reqSupEv := httptest.NewRequest(http.MethodGet, "/api/v1/supervisor/emergency-events", nil)
	reqSupEv.Header.Set("Authorization", authHeader(t, &sup))
	wSupEv := httptest.NewRecorder()
	r.ServeHTTP(wSupEv, reqSupEv)
	if !strings.Contains(wSupEv.Body.String(), "机密临床抢救叙述_ABC") {
		t.Fatalf("supervisor should still see emergency event description")
	}

	// 3. POST /api/v1/csp-report 超 64KiB 返回 413 且带限流响应头
	bigBody := bytes.Repeat([]byte("x"), 65*1024)
	reqCSP := httptest.NewRequest(http.MethodPost, "/api/v1/csp-report", bytes.NewReader(bigBody))
	reqCSP.Header.Set("Content-Type", "application/json")
	wCSP := httptest.NewRecorder()
	r.ServeHTTP(wCSP, reqCSP)
	if wCSP.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized csp-report, got %d", wCSP.Code)
	}
	if wCSP.Header().Get("X-RateLimit-Limit") == "" {
		t.Fatalf("expected X-RateLimit-Limit header on csp-report")
	}

	// 4. 无分页 GET /api/v1/system/users 支持 role/status/keyword 过滤
	url := fmt.Sprintf("/api/v1/system/users?role=doctor&status=RESTRICTED&keyword=%s", docRestr.RealName)
	reqU := httptest.NewRequest(http.MethodGet, url, nil)
	reqU.Header.Set("Authorization", authHeader(t, &adm))
	wU := httptest.NewRecorder()
	r.ServeHTTP(wU, reqU)
	if wU.Code != http.StatusOK {
		t.Fatalf("unpaginated ListUsers expected 200, got %d body=%s", wU.Code, wU.Body.String())
	}
	var resp struct {
		Data []model.User `json:"data"`
	}
	if err := json.Unmarshal(wU.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal users failed: %v", err)
	}
	if len(resp.Data) != 1 || resp.Data[0].ID != docRestr.ID {
		t.Fatalf("expected exactly 1 filtered restricted doctor %d, got %+v", docRestr.ID, resp.Data)
	}
}
