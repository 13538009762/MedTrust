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

	"github.com/gin-gonic/gin"
	"medtrust-backend/config"
	"medtrust-backend/controller"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func setupP2SupEnv(t *testing.T) *gin.Engine {
	t.Helper()
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()
	service.InitMedicalService()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	v1 := r.Group("/api/v1")
	auth := v1.Group("")
	auth.Use(middleware.JWTAuthMiddleware())
	{
		auth.POST("/encounters/initial", middleware.RequireRoles("doctor"), controller.DefaultMedicalController.CreateEncounterInitial)
		auth.POST("/authorizations", middleware.RequireRoles("patient"), controller.DefaultAccessController.CreateAuthorization)
		auth.GET("/supervisor/overview", middleware.RequireRoles("supervisor", "admin"), controller.DefaultSupervisorController.Overview)
		auth.GET("/supervisor/audit-logs", middleware.RequireRoles("supervisor", "patient", "admin"), controller.DefaultSupervisorController.ListAuditLogs)
		auth.GET("/supervisor/emergency-events", middleware.RequireRoles("supervisor", "patient"), controller.DefaultSupervisorController.ListEmergencyEvents)
		auth.GET("/supervisor/verify/:record_id", middleware.RequireRoles("supervisor", "patient", "doctor", "admin"), controller.DefaultSupervisorController.VerifyRecord)
		auth.POST("/supervisor/tamper/:record_id", middleware.RequireRoles("supervisor"), controller.DefaultSupervisorController.SimulateTamper)
	}
	return r
}

func waitForAuditLog(t *testing.T, opType, targetID string, actorID uint64) *model.AuditLog {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var row model.AuditLog
		err := repository.DB.Where("operation_type = ? AND target_id = ? AND user_id = ?", opType, targetID, actorID).
			Order("id DESC").First(&row).Error
		if err == nil {
			return &row
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

func TestSUP05_SUP07_EncounterVerifyAuditAndUnanchoredTamperGuard(t *testing.T) {
	r := setupP2SupEnv(t)
	ts := time.Now().UnixNano()

	doc := model.User{
		UserNo:       fmt.Sprintf("DOC_P2_%d", ts),
		Username:     fmt.Sprintf("doc_p2_%d", ts),
		RealName:     "二阶段医生",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 1,
		Status:       "NORMAL",
	}
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_P2_%d", ts),
		Username: fmt.Sprintf("pat_p2_%d", ts),
		RealName: "二阶段患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	sup := model.User{
		UserNo:   fmt.Sprintf("SUP_P2_%d", ts),
		Username: fmt.Sprintf("sup_p2_%d", ts),
		RealName: "二阶段监管",
		Role:     "supervisor",
		Status:   "NORMAL",
	}
	for _, u := range []*model.User{&doc, &pat, &sup} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("创建测试账号失败: %v", err)
		}
	}
	var createdRecID uint64
	var createdRecNo string
	defer func() {
		if createdRecID > 0 {
			targets := []string{fmt.Sprintf("%d", createdRecID)}
			if createdRecNo != "" {
				targets = append(targets, createdRecNo)
			}
			repository.DB.Unscoped().Where("target_id IN ?", targets).Delete(&model.AuditLog{})
			repository.DB.Unscoped().Where("id = ?", createdRecID).Delete(&model.MedicalRecord{})
		}
		repository.DB.Unscoped().Where("user_id IN ?", []uint64{doc.ID, pat.ID, sup.ID}).Delete(&model.AuditLog{})
		for _, u := range []*model.User{&doc, &pat, &sup} {
			repository.InvalidateUserStatus(u.ID)
			repository.DB.Unscoped().Delete(u)
		}
	}()

	docTok := makeGovToken(t, &doc)
	supTok := makeGovToken(t, &sup)

	// 1. SUP-05: CreateEncounterInitial records CREATE_ENCOUNTER with real actor & IP
	body, _ := json.Marshal(map[string]interface{}{
		"patient_id":        pat.ID,
		"department_name":   "心内科",
		"encounter_type":    "OUTPATIENT",
		"chief_complaint":   "胸闷二日",
		"initial_diagnosis": "冠心病待查",
		"need_exam":         false,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/encounters/initial", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+docTok)
	req.RemoteAddr = "198.51.100.12:4321"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("初诊建档失败: code=%d body=%s", w.Code, w.Body.String())
	}
	var createResp struct {
		Data struct {
			Record struct {
				ID       uint64 `json:"id"`
				RecordNo string `json:"record_no"`
			} `json:"record"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createResp); err != nil || createResp.Data.Record.ID == 0 {
		t.Fatalf("解析初诊返回失败: %s", w.Body.String())
	}
	createdRecID = createResp.Data.Record.ID
	createdRecNo = createResp.Data.Record.RecordNo
	if logRow := waitForAuditLog(t, "CREATE_ENCOUNTER", createdRecNo, doc.ID); logRow == nil {
		t.Fatalf("未找到 CREATE_ENCOUNTER 审计日志 (actor=%d target=%s)", doc.ID, createdRecNo)
	} else {
		repository.DB.Unscoped().Delete(logRow)
		if logRow.IPAddress == "" {
			t.Fatalf("CREATE_ENCOUNTER 审计日志缺少 IPAddress")
		}
	}

	// 2. SUP-07: SimulateTamper rejects unanchored draft with 400
	tReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/supervisor/tamper/%d", createdRecID), nil)
	tReq.Header.Set("Authorization", "Bearer "+supTok)
	tW := httptest.NewRecorder()
	r.ServeHTTP(tW, tReq)
	if tW.Code != http.StatusBadRequest {
		t.Fatalf("未归档病历模拟篡改应返回 400, 实际=%d body=%s", tW.Code, tW.Body.String())
	}

	// 3. SUP-05 + SUP-07: VerifyRecord records real supervisor ID and returns 3-state flags (not tampered)
	vReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/supervisor/verify/%d", createdRecID), nil)
	vReq.Header.Set("Authorization", "Bearer "+supTok)
	vW := httptest.NewRecorder()
	r.ServeHTTP(vW, vReq)
	if vW.Code != http.StatusOK {
		t.Fatalf("核验未归档草稿失败: code=%d body=%s", vW.Code, vW.Body.String())
	}
	var verifyResp struct {
		Data struct {
			Verified   bool   `json:"verified"`
			IsTampered *bool  `json:"is_tampered"`
			SyncStatus string `json:"sync_status"`
		} `json:"data"`
	}
	if err := json.Unmarshal(vW.Body.Bytes(), &verifyResp); err != nil {
		t.Fatalf("解析核验返回失败: %v", err)
	}
	if verifyResp.Data.Verified {
		t.Fatalf("未归档草稿不应返回 verified=true")
	}
	if verifyResp.Data.IsTampered == nil || *verifyResp.Data.IsTampered {
		t.Fatalf("未归档草稿应返回 is_tampered=false, 实际=%v", verifyResp.Data.IsTampered)
	}
	if verifyResp.Data.SyncStatus == "" {
		t.Fatalf("核验返回应包含 sync_status")
	}
	if logRow := waitForAuditLog(t, "VERIFY", createdRecNo, sup.ID); logRow == nil {
		t.Fatalf("未找到 VERIFY 真实操作人审计日志 (actor=%d target=%s)", sup.ID, createdRecNo)
	} else if logRow.IPAddress == "" {
		t.Fatalf("VERIFY 审计日志缺少 IPAddress")
	}
}

func TestSUP06_AuditLogsPaginationAndArrayBackwardCompat(t *testing.T) {
	r := setupP2SupEnv(t)
	ts := time.Now().UnixNano()
	sup := model.User{
		UserNo:   fmt.Sprintf("SUP_P6_%d", ts),
		Username: fmt.Sprintf("sup_p6_%d", ts),
		RealName: "分页监管",
		Role:     "supervisor",
		Status:   "NORMAL",
	}
	if err := repository.DB.Create(&sup).Error; err != nil {
		t.Fatalf("创建监管账号失败: %v", err)
	}
	marker := fmt.Sprintf("SUP06_KW_%d", ts)
	l1 := model.AuditLog{LogID: fmt.Sprintf("LOG_P6_1_%d", ts), UserID: sup.ID, OperationType: "VERIFY_RECORD", TargetType: "RECORD", TargetID: marker + "_1", Result: "SUCCESS", RiskLevel: "LOW", CreatedAt: time.Now()}
	l2 := model.AuditLog{LogID: fmt.Sprintf("LOG_P6_2_%d", ts), UserID: sup.ID, OperationType: "VERIFY_RECORD", TargetType: "RECORD", TargetID: marker + "_2", Result: "SUCCESS", RiskLevel: "LOW", CreatedAt: time.Now()}
	if err := repository.DB.Create(&l1).Error; err != nil {
		t.Fatalf("创建审计日志 l1 失败: %v", err)
	}
	if err := repository.DB.Create(&l2).Error; err != nil {
		t.Fatalf("创建审计日志 l2 失败: %v", err)
	}
	defer func() {
		repository.DB.Unscoped().Delete(&l1)
		repository.DB.Unscoped().Delete(&l2)
		repository.InvalidateUserStatus(sup.ID)
		repository.DB.Unscoped().Delete(&sup)
	}()
	tok := makeGovToken(t, &sup)

	// Unpaginated -> returns array for backward compatibility
	uReq := httptest.NewRequest(http.MethodGet, "/api/v1/supervisor/audit-logs", nil)
	uReq.Header.Set("Authorization", "Bearer "+tok)
	uW := httptest.NewRecorder()
	r.ServeHTTP(uW, uReq)
	if uW.Code != http.StatusOK {
		t.Fatalf("未分页查询失败: %d %s", uW.Code, uW.Body.String())
	}
	var unpagedResp struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(uW.Body.Bytes(), &unpagedResp); err != nil {
		t.Fatalf("解析未分页返回失败: %v", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(string(unpagedResp.Data)), "[") {
		t.Fatalf("未传分页参数应保持返回数组, 实际=%s", string(unpagedResp.Data))
	}

	// Paginated + keyword filter
	pReq := httptest.NewRequest(http.MethodGet, "/api/v1/supervisor/audit-logs?page=1&page_size=1&keyword="+marker, nil)
	pReq.Header.Set("Authorization", "Bearer "+tok)
	pW := httptest.NewRecorder()
	r.ServeHTTP(pW, pReq)
	if pW.Code != http.StatusOK {
		t.Fatalf("分页搜索失败: %d %s", pW.Code, pW.Body.String())
	}
	var pagedResp struct {
		Data struct {
			List     []model.AuditLog `json:"list"`
			Total    int64            `json:"total"`
			Page     int              `json:"page"`
			PageSize int              `json:"page_size"`
		} `json:"data"`
	}
	if err := json.Unmarshal(pW.Body.Bytes(), &pagedResp); err != nil {
		t.Fatalf("解析分页返回失败: %v", err)
	}
	if pagedResp.Data.Total != 2 || len(pagedResp.Data.List) != 1 || pagedResp.Data.Page != 1 || pagedResp.Data.PageSize != 1 {
		t.Fatalf("分页结果不符合预期: %+v", pagedResp.Data)
	}
}

func TestSUP08_AuthorizationAnchoringIncludesExpireTime(t *testing.T) {
	r := setupP2SupEnv(t)
	ts := time.Now().UnixNano()
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_P8_%d", ts),
		Username: fmt.Sprintf("pat_p8_%d", ts),
		RealName: "上链患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	doc := model.User{
		UserNo:       fmt.Sprintf("DOC_P8_%d", ts),
		Username:     fmt.Sprintf("doc_p8_%d", ts),
		RealName:     "上链医生",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 1,
		Status:       "NORMAL",
	}
	repository.DB.Create(&pat)
	repository.DB.Create(&doc)
	var createdAuthNo string
	defer func() {
		if createdAuthNo != "" {
			repository.DB.Unscoped().Where("auth_no = ?", createdAuthNo).Delete(&model.Authorization{})
		}
		repository.DB.Unscoped().Where("user_id IN ?", []uint64{pat.ID, doc.ID}).Delete(&model.AuditLog{})
		repository.InvalidateUserStatus(pat.ID)
		repository.InvalidateUserStatus(doc.ID)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
	}()

	patTok := makeGovToken(t, &pat)
	body, _ := json.Marshal(map[string]interface{}{
		"auth_target_type": "DOCTOR",
		"auth_target_id":   doc.ID,
		"scope_type":       "ALL",
		"days":             7,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/authorizations", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+patTok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("创建授权失败: %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			AuthNo string `json:"auth_no"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Data.AuthNo == "" {
		t.Fatalf("解析授权返回失败: %s", w.Body.String())
	}
	createdAuthNo = resp.Data.AuthNo
	asset, ok := blockchain.DefaultService.QueryAsset("AUTH_" + createdAuthNo)
	if !ok {
		t.Fatalf("链上未查询到授权资产 %s", createdAuthNo)
	}
	expireStr, _ := asset["expire_time"].(string)
	if _, err := time.Parse(time.RFC3339, expireStr); err != nil {
		t.Fatalf("链上授权资产缺少合法 RFC3339 expire_time: %v (asset=%+v)", expireStr, asset)
	}
}

func TestSUP09_EmergencyAuditGuardComparisonSummaryAndOverview(t *testing.T) {
	r := setupP2SupEnv(t)
	ts := time.Now().UnixNano()
	sup := model.User{UserNo: fmt.Sprintf("SUP_P9_%d", ts), Username: fmt.Sprintf("sup_p9_%d", ts), RealName: "大屏监管", Role: "supervisor", Status: "NORMAL"}
	pat := model.User{UserNo: fmt.Sprintf("PAT_P9_%d", ts), Username: fmt.Sprintf("pat_p9_%d", ts), RealName: "脱敏患者", Role: "patient", Status: "NORMAL"}
	doc := model.User{UserNo: fmt.Sprintf("DOC_P9_%d", ts), Username: fmt.Sprintf("doc_p9_%d", ts), RealName: "急诊医生", Role: "doctor", HospitalID: 1, DepartmentID: 1, Status: "NORMAL"}
	repository.DB.Create(&sup)
	repository.DB.Create(&pat)
	repository.DB.Create(&doc)
	evt := model.EmergencyAccessEvent{
		EventNo:         fmt.Sprintf("EMG_P9_%d", ts),
		PatientID:       pat.ID,
		DoctorID:        doc.ID,
		EmergencyReason: "急性胸痛抢救",
		AuditStatus:     "PENDING_AUDIT",
		PatientFeedback: "CONFIRMED",
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	repository.DB.Create(&evt)
	defer func() {
		repository.DB.Unscoped().Delete(&evt)
		repository.InvalidateUserStatus(sup.ID)
		repository.InvalidateUserStatus(pat.ID)
		repository.InvalidateUserStatus(doc.ID)
		repository.DB.Unscoped().Delete(&sup)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
	}()

	// 1. AuditEvent rejects invalid punishment combinations
	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, evt.EventNo, "CLOSED_APPROVED", "合规", "RESTRICTED"); err == nil {
		t.Fatalf("CLOSED_APPROVED 不得允许 RESTRICTED 惩戒")
	}
	if err := service.DefaultEmergencyService.AuditEvent(sup.ID, evt.EventNo, "UNDER_INVESTIGATION", "调查中", "DISABLED"); err == nil {
		t.Fatalf("UNDER_INVESTIGATION 不得允许 DISABLED 惩戒")
	}

	// 2. GenerateAuditComparisonSummary is truthful for CONFIRMED & PENDING
	confSummary := service.DefaultEmergencyService.GenerateAuditComparisonSummary(&evt)
	if strings.Contains(confSummary, "患者异议申诉") || !strings.Contains(confSummary, "无异议") {
		t.Fatalf("CONFIRMED 对比摘要不应虚构异议: %s", confSummary)
	}
	pendingEvt := evt
	pendingEvt.PatientFeedback = "PENDING"
	pendSummary := service.DefaultEmergencyService.GenerateAuditComparisonSummary(&pendingEvt)
	if !strings.Contains(pendSummary, "尚未收到患者异议申诉") {
		t.Fatalf("PENDING 对比摘要应如实提示等待反馈: %s", pendSummary)
	}

	// 3. ListEmergencyEvents hides internal risk fields from patient
	patTok := makeGovToken(t, &pat)
	eReq := httptest.NewRequest(http.MethodGet, "/api/v1/supervisor/emergency-events", nil)
	eReq.Header.Set("Authorization", "Bearer "+patTok)
	eW := httptest.NewRecorder()
	r.ServeHTTP(eW, eReq)
	if eW.Code != http.StatusOK {
		t.Fatalf("患者查询紧急事件失败: %d %s", eW.Code, eW.Body.String())
	}
	var eResp struct {
		Data []map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(eW.Body.Bytes(), &eResp); err != nil || len(eResp.Data) == 0 {
		t.Fatalf("解析紧急事件失败: %s", eW.Body.String())
	}
	if v, _ := eResp.Data[0]["rule_pre_screen"].(string); v != "" {
		t.Fatalf("患者视角不应泄露 rule_pre_screen, 实际=%q", v)
	}
	if v, _ := eResp.Data[0]["audit_comparison_summary"].(string); v != "" {
		t.Fatalf("患者视角不应泄露 audit_comparison_summary, 实际=%q", v)
	}

	// 4. Overview verified_count matches CountAnchoredVerified()
	supTok := makeGovToken(t, &sup)
	oReq := httptest.NewRequest(http.MethodGet, "/api/v1/supervisor/overview", nil)
	oReq.Header.Set("Authorization", "Bearer "+supTok)
	oW := httptest.NewRecorder()
	r.ServeHTTP(oW, oReq)
	if oW.Code != http.StatusOK {
		t.Fatalf("监管总览接口失败: %d %s", oW.Code, oW.Body.String())
	}
	var oResp struct {
		Data struct {
			VerifiedCount int64 `json:"verified_count"`
		} `json:"data"`
	}
	if err := json.Unmarshal(oW.Body.Bytes(), &oResp); err != nil {
		t.Fatalf("解析监管总览失败: %v", err)
	}
	expectedVerified := repository.DefaultMedicalRepository.CountAnchoredVerified()
	if oResp.Data.VerifiedCount != expectedVerified {
		t.Fatalf("overview verified_count(%d) != CountAnchoredVerified(%d)", oResp.Data.VerifiedCount, expectedVerified)
	}
}
