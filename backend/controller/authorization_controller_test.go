package controller_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/config"
	"medtrust-backend/controller"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func initControllerAuthTestDB(t *testing.T) {
	t.Helper()
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("load config failed: %v", err)
	}
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("init db failed: %v", err)
	}
	blockchain.InitBlockchainService(filepath.Join(t.TempDir(), "fabric_ledger"), blockchain.FabricGatewayConfig{
		Mode:    "mock",
		Enabled: false,
	})
}

func TestCreateAuthorization_OwnershipAndValidation(t *testing.T) {
	initControllerAuthTestDB(t)

	nowSuffix := time.Now().UnixNano()
	patA := model.User{
		UserNo:   fmt.Sprintf("PAT_OWN_A_%d", nowSuffix),
		Username: fmt.Sprintf("pat_own_a_%d", nowSuffix),
		RealName: "归属患者A",
		Role:     "patient",
		Status:   "NORMAL",
	}
	patB := model.User{
		UserNo:   fmt.Sprintf("PAT_OWN_B_%d", nowSuffix),
		Username: fmt.Sprintf("pat_own_b_%d", nowSuffix),
		RealName: "归属患者B",
		Role:     "patient",
		Status:   "NORMAL",
	}
	doc := model.User{
		UserNo:     fmt.Sprintf("DOC_OWN_%d", nowSuffix),
		Username:   fmt.Sprintf("doc_own_%d", nowSuffix),
		RealName:   "测试医生",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	if err := repository.DB.Create(&patA).Error; err != nil {
		t.Fatalf("create patA failed: %v", err)
	}
	defer repository.DB.Delete(&patA)
	if err := repository.DB.Create(&patB).Error; err != nil {
		t.Fatalf("create patB failed: %v", err)
	}
	defer repository.DB.Delete(&patB)
	if err := repository.DB.Create(&doc).Error; err != nil {
		t.Fatalf("create doc failed: %v", err)
	}
	defer repository.DB.Delete(&doc)

	recB := model.MedicalRecord{
		RecordNo:        fmt.Sprintf("REC-OWN-%d", nowSuffix),
		PatientID:       patB.ID,
		DoctorID:        doc.ID,
		HospitalID:      1,
		DataType:        "EMR",
		Diagnosis:       "测试病历",
		IntegrityStatus: "VERIFIED",
		SyncStatus:      service.SyncStatusCompleted,
		CreatedAt:       time.Now(),
	}
	if err := repository.DB.Create(&recB).Error; err != nil {
		t.Fatalf("create recB failed: %v", err)
	}
	defer repository.DB.Delete(&recB)
	defer repository.DB.Where("record_id = ?", recB.ID).Delete(&model.Authorization{})
	defer repository.DB.Where("user_id IN ?", []uint64{patA.ID, patB.ID}).Delete(&model.AuditLog{})

	newRouter := func(userID uint64, role string) *gin.Engine {
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set("user_id", userID)
			c.Set("role", role)
			c.Set("hospital_id", uint64(1))
			c.Next()
		})
		r.POST("/api/v1/authorizations", controller.DefaultAccessController.CreateAuthorization)
		return r
	}

	rPatA := newRouter(patA.ID, "patient")
	rPatB := newRouter(patB.ID, "patient")

	// 1. Cross-patient authorization must return 403 Forbidden
	crossPayload := fmt.Sprintf(`{"auth_target_type":"DOCTOR","auth_target_id":%d,"scope_type":"SINGLE","record_id":%d,"days":7}`, doc.ID, recB.ID)
	reqCross := httptest.NewRequest(http.MethodPost, "/api/v1/authorizations", bytes.NewBufferString(crossPayload))
	reqCross.Header.Set("Content-Type", "application/json")
	wCross := httptest.NewRecorder()
	rPatA.ServeHTTP(wCross, reqCross)
	if wCross.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-patient CreateAuthorization, got %d body=%s", wCross.Code, wCross.Body.String())
	}

	// 2. Non-existent record must return 404
	missingPayload := fmt.Sprintf(`{"auth_target_type":"DOCTOR","auth_target_id":%d,"scope_type":"SINGLE","record_id":999999999,"days":7}`, doc.ID)
	reqMissing := httptest.NewRequest(http.MethodPost, "/api/v1/authorizations", bytes.NewBufferString(missingPayload))
	reqMissing.Header.Set("Content-Type", "application/json")
	wMissing := httptest.NewRecorder()
	rPatA.ServeHTTP(wMissing, reqMissing)
	if wMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for nonexistent record, got %d body=%s", wMissing.Code, wMissing.Body.String())
	}

	// 3. Invalid AuthTargetType must return 400
	badEnumPayload := `{"auth_target_type":"HACKER","auth_target_id":1,"scope_type":"ALL","days":7}`
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/authorizations", bytes.NewBufferString(badEnumPayload))
	reqBad.Header.Set("Content-Type", "application/json")
	wBad := httptest.NewRecorder()
	rPatA.ServeHTTP(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid auth_target_type, got %d body=%s", wBad.Code, wBad.Body.String())
	}

	// 4. Owner patient B succeeds with 200
	ownPayload := fmt.Sprintf(`{"auth_target_type":"DOCTOR","auth_target_id":%d,"scope_type":"SINGLE","record_id":%d,"days":7}`, doc.ID, recB.ID)
	reqOwn := httptest.NewRequest(http.MethodPost, "/api/v1/authorizations", bytes.NewBufferString(ownPayload))
	reqOwn.Header.Set("Content-Type", "application/json")
	wOwn := httptest.NewRecorder()
	rPatB.ServeHTTP(wOwn, reqOwn)
	if wOwn.Code != http.StatusOK {
		t.Fatalf("expected 200 for owner CreateAuthorization, got %d body=%s", wOwn.Code, wOwn.Body.String())
	}
}

func TestSystemListUsers_OmitsAvatarAndSupportsPagination(t *testing.T) {
	initControllerAuthTestDB(t)

	nowSuffix := time.Now().UnixNano()
	u := model.User{
		UserNo:   fmt.Sprintf("USR_PAGE_%d", nowSuffix),
		Username: fmt.Sprintf("usr_page_%d", nowSuffix),
		RealName: "分页头像测试",
		Role:     "patient",
		Status:   "NORMAL",
		Avatar:   "data:image/png;base64,FAKE_LARGE_AVATAR_PAYLOAD",
	}
	if err := repository.DB.Create(&u).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	defer repository.DB.Delete(&u)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("user_id", uint64(1))
		c.Set("role", "admin")
		c.Next()
	})
	r.GET("/api/v1/system/users", controller.DefaultSystemController.ListUsers)

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/system/users?page=1&page_size=5&keyword=%s", u.Username), nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 from ListUsers, got %d body=%s", w.Code, w.Body.String())
	}

	var resp struct {
		Code int `json:"code"`
		Data struct {
			List     []model.User `json:"list"`
			Total    int64        `json:"total"`
			Page     int          `json:"page"`
			PageSize int          `json:"page_size"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if len(resp.Data.List) != 1 || resp.Data.Total != 1 || resp.Data.Page != 1 || resp.Data.PageSize != 5 {
		t.Fatalf("unexpected paginated ListUsers data: %+v", resp.Data)
	}
	if resp.Data.List[0].Avatar != "" {
		t.Fatalf("expected avatar to be omitted in ListUsers, got len=%d", len(resp.Data.List[0].Avatar))
	}
}

func TestCreateAuthorization_AllScopeRejectsRecordID_AndListNeverLeaksForeignRecord(t *testing.T) {
	initControllerAuthTestDB(t)

	nowSuffix := time.Now().UnixNano()
	patA := model.User{UserNo: fmt.Sprintf("PAT_IDOR_A_%d", nowSuffix), Username: fmt.Sprintf("pat_idor_a_%d", nowSuffix), RealName: "患者A", Role: "patient", Status: "NORMAL"}
	patB := model.User{UserNo: fmt.Sprintf("PAT_IDOR_B_%d", nowSuffix), Username: fmt.Sprintf("pat_idor_b_%d", nowSuffix), RealName: "患者B", Role: "patient", Status: "NORMAL"}
	doc := model.User{UserNo: fmt.Sprintf("DOC_IDOR_%d", nowSuffix), Username: fmt.Sprintf("doc_idor_%d", nowSuffix), RealName: "王医生", Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	for _, u := range []*model.User{&patA, &patB, &doc} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}
	recB := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_SECRET_B_%d", nowSuffix),
		PatientID:      patB.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "精神心理科",
		DataType:       "EMR",
		Diagnosis:      "极度敏感隐私诊断_SECRET_B",
		Status:         "COMPLETED",
	}
	if err := repository.DB.Create(&recB).Error; err != nil {
		t.Fatalf("create recB failed: %v", err)
	}
	// 模拟历史脏数据：患者 A 的 ALL 授权被错误挂接了患者 B 的 record_id
	dirtyAuth := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_DIRTY_%d", nowSuffix),
		PatientID:      patA.ID,
		AuthTargetType: "ALL_DOCTORS",
		AuthTargetID:   0,
		ScopeType:      "ALL",
		RecordID:       recB.ID,
		StartTime:      time.Now().Add(-time.Hour),
		EndTime:        time.Now().Add(24 * time.Hour),
		Status:         "ACTIVE",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&dirtyAuth).Error; err != nil {
		t.Fatalf("create dirtyAuth failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", patA.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Delete(&recB)
		repository.DB.Unscoped().Delete(&patA)
		repository.DB.Unscoped().Delete(&patB)
		repository.DB.Unscoped().Delete(&doc)
	})

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("user_id", patA.ID)
		c.Set("role", "patient")
		c.Next()
	})
	r.POST("/api/v1/authorizations", controller.DefaultAccessController.CreateAuthorization)
	r.GET("/api/v1/authorizations", controller.DefaultAccessController.ListAuthorizations)

	// 1. 写入拦截：scope_type=ALL 携带非 0 record_id 必须返回 400
	payload := fmt.Sprintf(`{"auth_target_type":"DOCTOR","auth_target_id":%d,"scope_type":"ALL","record_id":%d,"days":7}`, doc.ID, recB.ID)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/authorizations", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when scope_type=ALL has non-zero record_id, got %d body=%s", w.Code, w.Body.String())
	}

	// 2. 读取隔离：即使历史库表存在脏 record_id，ListAuthorizations 也不得回填非本人病历诊断或病历号
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/authorizations", nil)
	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200 from ListAuthorizations, got %d body=%s", wList.Code, wList.Body.String())
	}
	bodyStr := wList.Body.String()
	if bytes.Contains(wList.Body.Bytes(), []byte(recB.Diagnosis)) || bytes.Contains(wList.Body.Bytes(), []byte(recB.RecordNo)) {
		t.Fatalf("ListAuthorizations leaked foreign patient record metadata: %s", bodyStr)
	}
}

func TestAuthorizations_PrivateLockHiddenFromPatientListAndBlockedFromRevoke(t *testing.T) {
	initControllerAuthTestDB(t)

	nowSuffix := time.Now().UnixNano()
	pat := model.User{UserNo: fmt.Sprintf("PAT_PRIV_%d", nowSuffix), Username: fmt.Sprintf("pat_priv_%d", nowSuffix), RealName: "隐私锁患者", Role: "patient", Status: "NORMAL"}
	doc := model.User{UserNo: fmt.Sprintf("DOC_PRIV_%d", nowSuffix), Username: fmt.Sprintf("doc_priv_%d", nowSuffix), RealName: "李医生", Role: "doctor", HospitalID: 1, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &doc} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}
	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_PRIV_%d", nowSuffix),
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		Diagnosis:      "加密测试诊断",
		Status:         "COMPLETED",
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create rec failed: %v", err)
	}
	privLock := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_PRIVLOCK_%d", nowSuffix),
		PatientID:      pat.ID,
		AuthTargetType: "PRIVATE",
		AuthTargetID:   0,
		ScopeType:      "SINGLE",
		RecordID:       rec.ID,
		StartTime:      time.Now().Add(-time.Hour),
		EndTime:        time.Now().Add(365 * 24 * time.Hour),
		Status:         "ACTIVE",
		CreatedAt:      time.Now(),
	}
	docGrant := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_DOCGRANT_%d", nowSuffix),
		PatientID:      pat.ID,
		AuthTargetType: "DOCTOR",
		AuthTargetID:   doc.ID,
		ScopeType:      "SINGLE",
		RecordID:       rec.ID,
		StartTime:      time.Now().Add(-time.Hour),
		EndTime:        time.Now().Add(7 * 24 * time.Hour),
		Status:         "ACTIVE",
		CreatedAt:      time.Now().Add(time.Second),
	}
	for _, a := range []*model.Authorization{&privLock, &docGrant} {
		if err := repository.DB.Create(a).Error; err != nil {
			t.Fatalf("create auth failed: %v", err)
		}
	}
	t.Cleanup(func() {
		repository.DB.Where("patient_id = ?", pat.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
	})

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("user_id", pat.ID)
		c.Set("role", "patient")
		c.Next()
	})
	r.GET("/api/v1/authorizations", controller.DefaultAccessController.ListAuthorizations)
	r.DELETE("/api/v1/authorizations/:id", controller.DefaultAccessController.RevokeAuthorization)

	// 1. 患者授权管理列表必须隐藏内部 PRIVATE 隐私锁，仅展示真实授权
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/authorizations", nil)
	wList := httptest.NewRecorder()
	r.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", wList.Code, wList.Body.String())
	}
	if bytes.Contains(wList.Body.Bytes(), []byte(privLock.AuthNo)) {
		t.Fatalf("patient ListAuthorizations must NOT expose PRIVATE lock %s: body=%s", privLock.AuthNo, wList.Body.String())
	}
	if !bytes.Contains(wList.Body.Bytes(), []byte(docGrant.AuthNo)) {
		t.Fatalf("patient ListAuthorizations must still include DOCTOR grant %s: body=%s", docGrant.AuthNo, wList.Body.String())
	}

	// 2. 尝试通过撤销接口撤销 PRIVATE 锁必须被 400 拒绝且保持 DB 状态 ACTIVE
	reqRev := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/v1/authorizations/%d", privLock.ID), nil)
	wRev := httptest.NewRecorder()
	r.ServeHTTP(wRev, reqRev)
	if wRev.Code != http.StatusBadRequest {
		t.Fatalf("revoking PRIVATE lock expected 400, got %d body=%s", wRev.Code, wRev.Body.String())
	}
	var refreshed model.Authorization
	if err := repository.DB.First(&refreshed, privLock.ID).Error; err != nil {
		t.Fatalf("reload privLock failed: %v", err)
	}
	if refreshed.Status != "ACTIVE" {
		t.Fatalf("PRIVATE lock must remain ACTIVE after blocked revoke attempt, got %s", refreshed.Status)
	}
}

func TestCreateAuthorization_RejectsInvalidTargetNegativeDaysInvertedWindowAndFiltersPatientList(t *testing.T) {
	initControllerAuthTestDB(t)
	ts := time.Now().UnixNano()

	disabledHosp := model.Hospital{
		HospitalNo: fmt.Sprintf("H_DIS_%d", ts),
		Name:       fmt.Sprintf("已停用医院_%d", ts),
		Status:     0,
	}
	repository.DB.Create(&disabledHosp)
	repository.DB.Model(&disabledHosp).Update("status", 0)
	defer repository.DB.Unscoped().Delete(&disabledHosp)

	pat := model.User{UserNo: fmt.Sprintf("PAT_P6_%d", ts), Username: fmt.Sprintf("pat_p6_%d", ts), RealName: "PAT06患者", Role: "patient", Status: "NORMAL"}
	docRestricted := model.User{UserNo: fmt.Sprintf("DOC_P6R_%d", ts), Username: fmt.Sprintf("doc_p6r_%d", ts), RealName: "受限医生", Role: "doctor", HospitalID: 1, Status: "RESTRICTED"}
	docDisabledHosp := model.User{UserNo: fmt.Sprintf("DOC_P6D_%d", ts), Username: fmt.Sprintf("doc_p6d_%d", ts), RealName: "停用院医生", Role: "doctor", HospitalID: disabledHosp.ID, Status: "NORMAL"}
	tech := model.User{UserNo: fmt.Sprintf("TECH_P6_%d", ts), Username: fmt.Sprintf("tech_p6_%d", ts), RealName: "技师账号", Role: "technician", HospitalID: 1, Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &docRestricted, &docDisabledHosp, &tech} {
		repository.DB.Create(u)
		defer repository.DB.Unscoped().Delete(u)
	}

	newRouter := func(role string) *gin.Engine {
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set("user_id", pat.ID)
			c.Set("role", role)
			c.Next()
		})
		r.POST("/api/v1/authorizations", controller.DefaultAccessController.CreateAuthorization)
		r.GET("/api/v1/system/hospitals", controller.DefaultSystemController.ListHospitals)
		r.GET("/api/v1/system/doctors", controller.DefaultSystemController.ListDoctors)
		return r
	}
	rPat := newRouter("patient")
	rSup := newRouter("supervisor")

	cases := []struct {
		name string
		body string
	}{
		{"negative_days", `{"auth_target_type":"ALL_DOCTORS","scope_type":"ALL","days":-5}`},
		{"inverted_window", fmt.Sprintf(`{"auth_target_type":"ALL_DOCTORS","scope_type":"ALL","start_time":%q,"end_time":%q}`, time.Now().Add(48*time.Hour).Format(time.RFC3339), time.Now().Add(24*time.Hour).Format(time.RFC3339))},
		{"non_doctor_target", fmt.Sprintf(`{"auth_target_type":"DOCTOR","auth_target_id":%d,"scope_type":"ALL","days":7}`, tech.ID)},
		{"restricted_doctor_target", fmt.Sprintf(`{"auth_target_type":"DOCTOR","auth_target_id":%d,"scope_type":"ALL","days":7}`, docRestricted.ID)},
		{"disabled_hospital_doctor", fmt.Sprintf(`{"auth_target_type":"DOCTOR","auth_target_id":%d,"scope_type":"ALL","days":7}`, docDisabledHosp.ID)},
		{"disabled_hospital_target", fmt.Sprintf(`{"auth_target_type":"HOSPITAL","auth_target_id":%d,"scope_type":"ALL","days":7}`, disabledHosp.ID)},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/authorizations", bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		rPat.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d body=%s", tc.name, w.Code, w.Body.String())
		}
	}

	// Patient hospital list excludes disabled hospital
	wHosp := httptest.NewRecorder()
	rPat.ServeHTTP(wHosp, httptest.NewRequest(http.MethodGet, "/api/v1/system/hospitals", nil))
	if bytes.Contains(wHosp.Body.Bytes(), []byte(disabledHosp.Name)) {
		t.Fatalf("PAT-06 patient hospital list must exclude disabled hospital")
	}
	// Patient doctor list excludes RESTRICTED & disabled hospital doctors
	wPatDoc := httptest.NewRecorder()
	rPat.ServeHTTP(wPatDoc, httptest.NewRequest(http.MethodGet, "/api/v1/system/doctors", nil))
	if bytes.Contains(wPatDoc.Body.Bytes(), []byte(docRestricted.Username)) || bytes.Contains(wPatDoc.Body.Bytes(), []byte(docDisabledHosp.Username)) {
		t.Fatalf("PAT-06 patient doctor list must exclude RESTRICTED/disabled-hospital doctors")
	}
	// Supervisor doctor list retains RESTRICTED doctor for lift-restriction workflow
	wSupDoc := httptest.NewRecorder()
	rSup.ServeHTTP(wSupDoc, httptest.NewRequest(http.MethodGet, "/api/v1/system/doctors", nil))
	if !bytes.Contains(wSupDoc.Body.Bytes(), []byte(docRestricted.Username)) {
		t.Fatalf("SUP-03 supervisor doctor list must retain RESTRICTED doctor")
	}
}
