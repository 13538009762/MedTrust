package controller_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"medtrust-backend/config"
	"medtrust-backend/controller"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/security"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func setupP2FinalGovernanceEnv(t *testing.T) *gin.Engine {
	t.Helper()
	cfg, err := config.LoadConfig("../config/config.yaml")
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()
	tempDir := t.TempDir()
	ledgerDir := filepath.Join(tempDir, "fabric_ledger")
	ipfsDir := filepath.Join(tempDir, "ipfs_storage")
	blockchain.InitBlockchainService(ledgerDir, blockchain.FabricGatewayConfig{
		Mode:        "mock",
		Enabled:     false,
		ChannelID:   cfg.Blockchain.ChannelID,
		ChaincodeID: cfg.Blockchain.ChaincodeID,
	})
	service.InitMedicalService("mock", cfg.IPFS.APIURL, ipfsDir)
	service.InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)
	service.EnsureBaselineLedgerAnchored()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	v1 := r.Group("/api/v1")
	auth := v1.Group("")
	auth.Use(middleware.JWTAuthMiddleware())
	{
		auth.PUT("/auth/profile", controller.DefaultAuthController.UpdateProfile)
		auth.PUT("/auth/medical-key", middleware.RequireRoles("patient"), controller.DefaultAuthController.ChangeMedicalKey)
		auth.POST("/access/requests/:id/approve", middleware.RequireRoles("patient"), controller.DefaultAccessController.ApproveRequest)
		auth.GET("/notifications", controller.DefaultNotificationController.ListNotifications)
		auth.GET("/system/users", middleware.RequireRoles("admin", "supervisor"), controller.DefaultSystemController.ListUsers)
		auth.POST("/system/users", middleware.RequireRoles("admin"), controller.DefaultSystemController.CreateUser)
		auth.PUT("/system/users/:id/status", middleware.RequireRoles("admin"), controller.DefaultSystemController.UpdateUserStatus)
		auth.POST("/system/departments", middleware.RequireRoles("admin"), controller.DefaultSystemController.CreateDepartment)
		auth.PUT("/system/departments/:id", middleware.RequireRoles("admin"), controller.DefaultSystemController.UpdateDepartment)
	}
	return r
}

func makeAuthHeader(t *testing.T, u *model.User) string {
	t.Helper()
	tok, err := middleware.GenerateToken(u)
	if err != nil {
		t.Fatalf("生成测试 Token 失败: %v", err)
	}
	return "Bearer " + tok
}

func TestPAT10_ProfileHasMedicalKey_ApproveCustomDays_KeyRoutePatientOnly(t *testing.T) {
	r := setupP2FinalGovernanceEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{
		UserNo:         fmt.Sprintf("PAT10_%d", ts),
		Username:       fmt.Sprintf("pat10_%d", ts),
		RealName:       "测试患者",
		Role:           "patient",
		Status:         "NORMAL",
		MedicalKeyHash: "hashed_key_placeholder",
	}
	doc := model.User{
		UserNo:       fmt.Sprintf("DOC10_%d", ts),
		Username:     fmt.Sprintf("doc10_%d", ts),
		RealName:     "测试医生",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 2,
		Status:       "NORMAL",
	}
	for _, u := range []*model.User{&pat, &doc} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}
	req := model.AccessRequest{
		RequestNo: fmt.Sprintf("REQ_PAT10_%d", ts),
		PatientID: pat.ID,
		DoctorID:  doc.ID,
		ScopeType: "ALL",
		Days:      7,
		Purpose:   "跨院复诊核验",
		Status:    "PENDING",
		ExpireAt:  time.Now().Add(24 * time.Hour),
		CreatedAt: time.Now(),
	}
	if err := repository.DB.Create(&req).Error; err != nil {
		t.Fatalf("创建申请失败: %v", err)
	}
	defer func() {
		repository.DB.Unscoped().Where("patient_id = ? AND auth_target_id = ?", pat.ID, doc.ID).Delete(&model.Authorization{})
		repository.DB.Unscoped().Delete(&req)
		repository.InvalidateUserStatus(pat.ID)
		repository.InvalidateUserStatus(doc.ID)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
	}()

	// 1. UpdateProfile returns has_medical_key=true and strips secrets
	profBody, _ := json.Marshal(map[string]string{"real_name": "测试患者新名"})
	w := httptest.NewRecorder()
	httpReq := httptest.NewRequest(http.MethodPut, "/api/v1/auth/profile", bytes.NewReader(profBody))
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", makeAuthHeader(t, &pat))
	r.ServeHTTP(w, httpReq)
	if w.Code != http.StatusOK {
		t.Fatalf("UpdateProfile 应返回 200, got %d body=%s", w.Code, w.Body.String())
	}
	var profResp struct {
		Code int                    `json:"code"`
		Data map[string]interface{} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &profResp)
	if hasKey, _ := profResp.Data["has_medical_key"].(bool); !hasKey {
		t.Fatalf("UpdateProfile 应回填 has_medical_key=true, got %#v", profResp.Data["has_medical_key"])
	}
	if _, exists := profResp.Data["medical_key_hash"]; exists && profResp.Data["medical_key_hash"] != "" {
		t.Fatalf("UpdateProfile 不得返回 medical_key_hash")
	}

	// 2. Doctor cannot access PUT /auth/medical-key
	keyBody, _ := json.Marshal(map[string]string{"new_key": "654321"})
	wKey := httptest.NewRecorder()
	keyReq := httptest.NewRequest(http.MethodPut, "/api/v1/auth/medical-key", bytes.NewReader(keyBody))
	keyReq.Header.Set("Content-Type", "application/json")
	keyReq.Header.Set("Authorization", makeAuthHeader(t, &doc))
	r.ServeHTTP(wKey, keyReq)
	if wKey.Code != http.StatusForbidden {
		t.Fatalf("非患者调用 PUT /auth/medical-key 应返回 403, got %d body=%s", wKey.Code, wKey.Body.String())
	}

	// 3. ApproveRequest rejects negative days
	badApprove, _ := json.Marshal(map[string]int{"days": -3})
	wBad := httptest.NewRecorder()
	badReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/access/requests/%d/approve", req.ID), bytes.NewReader(badApprove))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("Authorization", makeAuthHeader(t, &pat))
	r.ServeHTTP(wBad, badReq)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("负天数核准应返回 400, got %d body=%s", wBad.Code, wBad.Body.String())
	}

	// 4. ApproveRequest accepts custom days=14
	okApprove, _ := json.Marshal(map[string]int{"days": 14})
	wOk := httptest.NewRecorder()
	okReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/access/requests/%d/approve", req.ID), bytes.NewReader(okApprove))
	okReq.Header.Set("Content-Type", "application/json")
	okReq.Header.Set("Authorization", makeAuthHeader(t, &pat))
	r.ServeHTTP(wOk, okReq)
	if wOk.Code != http.StatusOK {
		t.Fatalf("自定义天数核准应返回 200, got %d body=%s", wOk.Code, wOk.Body.String())
	}
	var granted model.Authorization
	if err := repository.DB.Where("patient_id = ? AND auth_target_id = ?", pat.ID, doc.ID).Order("id desc").First(&granted).Error; err != nil {
		t.Fatalf("未生成授权记录: %v", err)
	}
	diffDays := granted.EndTime.Sub(granted.StartTime).Hours() / 24
	if diffDays < 13.5 || diffDays > 14.5 {
		t.Fatalf("授权有效期应约为 14 天, got %.2f 天", diffDays)
	}
}

func TestG08_NotificationsMultiRoleAndRecordZeroCopy(t *testing.T) {
	r := setupP2FinalGovernanceEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{UserNo: fmt.Sprintf("PAT08_%d", ts), Username: fmt.Sprintf("pat08_%d", ts), RealName: "通知患者", Role: "patient", Status: "NORMAL"}
	doc := model.User{UserNo: fmt.Sprintf("DOC08_%d", ts), Username: fmt.Sprintf("doc08_%d", ts), RealName: "通知医生", Role: "doctor", HospitalID: 1, DepartmentID: 2, Status: "NORMAL"}
	tech := model.User{UserNo: fmt.Sprintf("TECH08_%d", ts), Username: fmt.Sprintf("tech08_%d", ts), RealName: "通知技师", Role: "technician", HospitalID: 1, DepartmentID: 3, Status: "NORMAL"}
	sup := model.User{UserNo: fmt.Sprintf("SUP08_%d", ts), Username: fmt.Sprintf("sup08_%d", ts), RealName: "通知监管", Role: "supervisor", Status: "NORMAL"}
	for _, u := range []*model.User{&pat, &doc, &tech, &sup} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}

	reqAll := model.AccessRequest{
		RequestNo: fmt.Sprintf("REQ08A_%d", ts),
		PatientID: pat.ID,
		DoctorID:  doc.ID,
		ScopeType: "ALL",
		RecordID:  0,
		Status:    "PENDING",
		ExpireAt:  time.Now().Add(24 * time.Hour),
		CreatedAt: time.Now(),
	}
	reqDone := model.AccessRequest{
		RequestNo: fmt.Sprintf("REQ08D_%d", ts),
		PatientID: pat.ID,
		DoctorID:  doc.ID,
		ScopeType: "ALL",
		Status:    "APPROVED",
		ExpireAt:  time.Now().Add(24 * time.Hour),
		CreatedAt: time.Now(),
	}
	order := model.MedicalExamOrder{
		OrderNo:    fmt.Sprintf("ORD08_%d", ts),
		RecordID:   1,
		RecordNo:   "REC20250501001",
		PatientID:  pat.ID,
		DoctorID:   doc.ID,
		HospitalID: 1,
		ExamItem:   "心电图检查",
		Status:     "PENDING",
		CreatedAt:  time.Now(),
	}
	ev := model.EmergencyAccessEvent{
		EventNo:         fmt.Sprintf("EMG08_%d", ts),
		DoctorID:        doc.ID,
		PatientID:       pat.ID,
		RecordID:        1,
		RecordNo:        "REC20250501001",
		EmergencyReason: "SHOCK",
		AuditStatus:     "PENDING_AUDIT",
		PatientFeedback: "PENDING",
		CreatedAt:       time.Now(),
	}
	_ = repository.DB.Create(&reqAll).Error
	_ = repository.DB.Create(&reqDone).Error
	_ = repository.DB.Create(&order).Error
	_ = repository.DB.Create(&ev).Error

	defer func() {
		repository.DB.Unscoped().Delete(&reqAll)
		repository.DB.Unscoped().Delete(&reqDone)
		repository.DB.Unscoped().Delete(&order)
		repository.DB.Unscoped().Delete(&ev)
		for _, u := range []*model.User{&pat, &doc, &tech, &sup} {
			repository.InvalidateUserStatus(u.ID)
			repository.DB.Unscoped().Delete(u)
		}
	}()

	fetch := func(u *model.User) []map[string]interface{} {
		w := httptest.NewRecorder()
		hReq := httptest.NewRequest(http.MethodGet, "/api/v1/notifications", nil)
		hReq.Header.Set("Authorization", makeAuthHeader(t, u))
		r.ServeHTTP(w, hReq)
		if w.Code != http.StatusOK {
			t.Fatalf("role=%s notifications 返回 %d: %s", u.Role, w.Code, w.Body.String())
		}
		var resp struct {
			Code int                      `json:"code"`
			Data []map[string]interface{} `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("解析响应失败: %v", err)
		}
		if resp.Data == nil {
			t.Fatalf("role=%s notifications data 不应为 null", u.Role)
		}
		return resp.Data
	}

	patItems := fetch(&pat)
	foundAll := false
	for _, it := range patItems {
		msg, _ := it["message"].(string)
		if strings.Contains(msg, "#0") {
			t.Fatalf("ALL 范围申请不应显示 #0: %s", msg)
		}
		if strings.Contains(msg, "全部健康档案") && it["biz_key"] != "" {
			foundAll = true
		}
	}
	if !foundAll {
		t.Fatalf("患者通知应包含全部健康档案申请且带 biz_key")
	}

	docItems := fetch(&doc)
	if len(docItems) == 0 {
		t.Fatalf("医生通知应返回近 7 天已审批结果")
	}
	techItems := fetch(&tech)
	foundOrder := false
	for _, it := range techItems {
		if it["type"] == "exam_order_pending" {
			foundOrder = true
		}
	}
	if !foundOrder {
		t.Fatalf("技师通知应包含本院待接单检查单 exam_order_pending")
	}
	supItems := fetch(&sup)
	foundAudit := false
	for _, it := range supItems {
		if it["type"] == "emergency_audit_pending" || it["type"] == "emergency_reopened" {
			foundAudit = true
		}
	}
	if !foundAudit {
		t.Fatalf("监管通知应包含待审核破窗事件")
	}
}

func TestG09_UserNoLogin_RunePassword_AndNonEmptyContactValidation(t *testing.T) {
	_ = setupP2FinalGovernanceEnv(t)
	ts := time.Now().UnixNano()

	// 1. Rune-based password check (6 Chinese chars = 18 bytes < 8 runes -> rejected; 8 chars -> accepted)
	if err := security.ValidatePasswordStrength("你好世界密码"); err == nil {
		t.Fatalf("6 个汉字密码应被按字符数判定为过短")
	}
	if err := security.ValidatePasswordStrength("密码测试Ab12"); err != nil {
		t.Fatalf("8 个字符强口令应通过校验: %v", err)
	}

	// 2. RegisterPatient validates non-empty phone/id_card format
	if _, err := service.DefaultAuthService.RegisterPatient(fmt.Sprintf("g09_badp_%d", ts), "Strong@123", "测试", "", "12345"); err == nil {
		t.Fatalf("非法非空手机号应被拒绝")
	}
	if _, err := service.DefaultAuthService.RegisterPatient(fmt.Sprintf("g09_badi_%d", ts), "Strong@123", "测试", "BADID", ""); err == nil {
		t.Fatalf("非法非空身份证号应被拒绝")
	}

	// 3. Login by user_no
	pat, err := service.DefaultAuthService.RegisterPatient(fmt.Sprintf("g09_ok_%d", ts), "Strong@123", "工号登录患者", "", "")
	if err != nil {
		t.Fatalf("合法注册失败: %v", err)
	}
	defer func() {
		repository.InvalidateUserStatus(pat.ID)
		repository.DB.Unscoped().Delete(pat)
	}()

	tok, loggedUser, err := service.DefaultAuthService.Login(pat.UserNo, "Strong@123")
	if err != nil || tok == "" || loggedUser.ID != pat.ID {
		t.Fatalf("使用 user_no (%s) 登录失败: err=%v", pat.UserNo, err)
	}
}

func TestADM06_ADM07_DeptDuplicate_UserStatusGuards_HospitalNoAndRoleCounts(t *testing.T) {
	r := setupP2FinalGovernanceEnv(t)
	ts := time.Now().UnixNano()

	admin, err := repository.DefaultUserRepository.FindByUsername("admin")
	if err != nil {
		t.Fatalf("未找到管理员账号: %v", err)
	}
	adminHeader := makeAuthHeader(t, admin)

	// 1. Paginated ListUsers returns hospital_no and role_counts
	wList := httptest.NewRecorder()
	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/system/users?page=1&page_size=50", nil)
	listReq.Header.Set("Authorization", adminHeader)
	r.ServeHTTP(wList, listReq)
	if wList.Code != http.StatusOK {
		t.Fatalf("ListUsers 返回 %d: %s", wList.Code, wList.Body.String())
	}
	var listResp struct {
		Code int `json:"code"`
		Data struct {
			List       []map[string]interface{} `json:"list"`
			RoleCounts map[string]int64         `json:"role_counts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("解析 ListUsers 失败: %v", err)
	}
	if listResp.Data.RoleCounts["total"] == 0 || listResp.Data.RoleCounts["doctor"] == 0 {
		t.Fatalf("role_counts 应返回全局统计: %#v", listResp.Data.RoleCounts)
	}
	foundHospNo := false
	for _, u := range listResp.Data.List {
		if u["role"] == "doctor" {
			if hn, _ := u["hospital_no"].(string); hn != "" {
				foundHospNo = true
			}
		}
	}
	if !foundHospNo {
		t.Fatalf("医生记录应返回真实 hospital_no")
	}

	// 2. Duplicate department name in same hospital -> 409
	dupDept, _ := json.Marshal(map[string]interface{}{
		"dept_no":     fmt.Sprintf("DUP_%d", ts),
		"hospital_id": 1,
		"name":        "急诊科",
	})
	wDup := httptest.NewRecorder()
	dupReq := httptest.NewRequest(http.MethodPost, "/api/v1/system/departments", bytes.NewReader(dupDept))
	dupReq.Header.Set("Content-Type", "application/json")
	dupReq.Header.Set("Authorization", adminHeader)
	r.ServeHTTP(wDup, dupReq)
	if wDup.Code != http.StatusConflict {
		t.Fatalf("同院重名科室应返回 409, got %d body=%s", wDup.Code, wDup.Body.String())
	}

	// 3. CreateUser rejects non-doctor RESTRICTED
	badUser, _ := json.Marshal(map[string]interface{}{
		"username":  fmt.Sprintf("adm06_pat_%d", ts),
		"password":  "Strong@123",
		"real_name": "非法状态患者",
		"role":      "patient",
		"status":    "RESTRICTED",
	})
	wBadU := httptest.NewRecorder()
	badUReq := httptest.NewRequest(http.MethodPost, "/api/v1/system/users", bytes.NewReader(badUser))
	badUReq.Header.Set("Content-Type", "application/json")
	badUReq.Header.Set("Authorization", adminHeader)
	r.ServeHTTP(wBadU, badUReq)
	if wBadU.Code != http.StatusBadRequest {
		t.Fatalf("患者设置 RESTRICTED 应返回 400, got %d body=%s", wBadU.Code, wBadU.Body.String())
	}

	// 4. Verify seeded doctors have no cross-hospital department mismatch
	var mismatchCount int64
	if err := repository.DB.Table("users u").
		Joins("JOIN departments d ON d.id = u.department_id").
		Where("u.role IN ('doctor', 'technician') AND u.hospital_id > 0 AND u.department_id > 0 AND u.hospital_id <> d.hospital_id").
		Count(&mismatchCount).Error; err != nil {
		t.Fatalf("检查跨院科室一致性失败: %v", err)
	}
	if mismatchCount != 0 {
		t.Fatalf("不应存在跨院错配科室的医生/技师, got %d", mismatchCount)
	}

	// 5. Seeded records REC20250501001, REC20250502002, REC20250503003 stay green
	for _, recNo := range []string{"REC20250501001", "REC20250502002", "REC20250503003"} {
		rec, err := repository.DefaultMedicalRepository.FindRecordByNo(recNo)
		if err != nil {
			t.Fatalf("未找到种子病历 %s: %v", recNo, err)
		}
		service.DefaultMedicalService.VerifyRecord(rec)
		if !rec.Verified || rec.IsTampered {
			t.Fatalf("种子病历 %s 验真应绿灯, got verified=%v tampered=%v reason=%s", recNo, rec.Verified, rec.IsTampered, rec.TamperReason)
		}
	}
}
