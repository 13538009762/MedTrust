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
	"golang.org/x/crypto/bcrypt"
	"medtrust-backend/config"
	"medtrust-backend/controller"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/repository"
)

func buildGovernanceTestEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	v1 := r.Group("/api/v1")
	{
		v1.POST("/auth/login", controller.DefaultAuthController.Login)

		authGroup := v1.Group("")
		authGroup.Use(middleware.JWTAuthMiddleware())
		{
			authGroup.GET("/auth/profile", controller.DefaultAuthController.Profile)
			authGroup.PUT("/auth/profile", controller.DefaultAuthController.UpdateProfile)
			authGroup.GET("/auth/account-requests", middleware.RequireRoles("doctor", "technician", "supervisor"), controller.DefaultAccountGovernanceController.ListMyRequests)
			authGroup.POST("/auth/account-requests", middleware.RequireRoles("doctor", "technician", "supervisor"), controller.DefaultAccountGovernanceController.SubmitMyRequest)
			authGroup.POST("/auth/account-requests/:id/cancel", middleware.RequireRoles("doctor", "technician", "supervisor"), controller.DefaultAccountGovernanceController.CancelMyRequest)

			authGroup.GET("/system/account-requests", middleware.RequireRoles("admin"), controller.DefaultAccountGovernanceController.ListAllRequests)
			authGroup.POST("/system/account-requests/:id/review", middleware.RequireRoles("admin"), controller.DefaultAccountGovernanceController.ReviewRequest)
			authGroup.GET("/system/users/:id/offboarding-summary", middleware.RequireRoles("admin"), controller.DefaultAccountGovernanceController.GetOffboardingSummary)
			authGroup.POST("/system/users/:id/resign", middleware.RequireRoles("admin"), controller.DefaultAccountGovernanceController.ResignUser)
			authGroup.PUT("/system/users/:id/status", middleware.RequireRoles("admin"), controller.DefaultSystemController.UpdateUserStatus)
			authGroup.PUT("/system/users/:id", middleware.RequireRoles("admin"), controller.DefaultSystemController.UpdateUser)
			authGroup.POST("/system/users/:id/reset-password", middleware.RequireRoles("admin"), controller.DefaultSystemController.ResetUserPassword)
		}
	}
	return r
}

func doJSONReq(engine *gin.Engine, method, path, token string, body interface{}) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func TestAccountGovernance_IdentityWorkflowAndResignationLifecycle(t *testing.T) {
	if _, err := config.LoadConfig("../config/config.yaml"); err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	db, err := repository.InitDB()
	if err != nil {
		t.Fatalf("连接数据库失败: %v", err)
	}
	repository.SeedInitialData(db)
	repository.InitRedis()

	engine := buildGovernanceTestEngine()
	ts := time.Now().UnixNano()
	pwd := "GovPass2026"
	hash, _ := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)

	admin := model.User{
		UserNo:       fmt.Sprintf("GOV_ADM_%d", ts),
		Username:     fmt.Sprintf("gov_adm_%d", ts),
		PasswordHash: string(hash),
		RealName:     "治理测试管理员",
		Role:         "admin",
		Status:       "NORMAL",
	}
	doc := model.User{
		UserNo:       fmt.Sprintf("GOV_DOC_%d", ts),
		Username:     fmt.Sprintf("gov_doc_%d", ts),
		PasswordHash: string(hash),
		RealName:     "林测试",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 2,
		Title:        "主治医师",
		Phone:        fmt.Sprintf("139%08d", ts%100000000),
		IDCard:       "110101198501011234",
		Status:       "NORMAL",
	}
	docDirect := model.User{
		UserNo:       fmt.Sprintf("GOV_DOC2_%d", ts),
		Username:     fmt.Sprintf("gov_doc2_%d", ts),
		PasswordHash: string(hash),
		RealName:     "周测试",
		Role:         "doctor",
		HospitalID:   1,
		DepartmentID: 2,
		Title:        "住院医师",
		Status:       "NORMAL",
	}
	pat := model.User{
		UserNo:       fmt.Sprintf("GOV_PAT_%d", ts),
		Username:     fmt.Sprintf("gov_pat_%d", ts),
		PasswordHash: string(hash),
		RealName:     "患者甲",
		Role:         "patient",
		Status:       "NORMAL",
	}

	for _, u := range []*model.User{&admin, &doc, &docDirect, &pat} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("创建测试用户失败: %v", err)
		}
	}
	defer func() {
		db.Unscoped().Where("user_id IN ?", []uint64{doc.ID, docDirect.ID, pat.ID}).Delete(&model.AccountChangeRequest{})
		db.Unscoped().Where("doctor_id IN ?", []uint64{doc.ID, docDirect.ID}).Delete(&model.MedicalRecord{})
		db.Unscoped().Where("auth_target_id IN ?", []uint64{doc.ID, docDirect.ID}).Delete(&model.Authorization{})
		db.Unscoped().Where("doctor_id IN ?", []uint64{doc.ID, docDirect.ID}).Delete(&model.AccessRequest{})
		db.Unscoped().Where("id IN ?", []uint64{admin.ID, doc.ID, docDirect.ID, pat.ID}).Delete(&model.User{})
	}()

	adminTok, _ := middleware.GenerateToken(&admin)
	docTok, _ := middleware.GenerateToken(&doc)
	patTok, _ := middleware.GenerateToken(&pat)

	// 1. 医生直接修改真实姓名/身份证必须被拒 (400)，修改手机号放行 (200)
	if w := doJSONReq(engine, http.MethodPut, "/api/v1/auth/profile", docTok, map[string]string{
		"real_name": "林改名",
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("医生直改姓名应返回 400，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := doJSONReq(engine, http.MethodPut, "/api/v1/auth/profile", docTok, map[string]string{
		"id_card": "110101199002021234",
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("医生直改身份证应返回 400，实际 %d: %s", w.Code, w.Body.String())
	}
	newPhone := fmt.Sprintf("137%08d", (ts+17)%100000000)
	if w := doJSONReq(engine, http.MethodPut, "/api/v1/auth/profile", docTok, map[string]string{
		"real_name": doc.RealName,
		"id_card":   doc.IDCard,
		"phone":     newPhone,
	}); w.Code != http.StatusOK {
		t.Fatalf("医生仅改手机号应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 2. 患者直接修改姓名仍正常放行 (200)
	if w := doJSONReq(engine, http.MethodPut, "/api/v1/auth/profile", patTok, map[string]string{
		"real_name": "患者乙",
	}); w.Code != http.StatusOK {
		t.Fatalf("患者直改姓名应返回 200，实际 %d: %s", w.Code, w.Body.String())
	}

	// 3. 实名变更工单闭环：提交 -> 防重(409) -> 撤回 -> 重提 -> 驳回(无意见400/有意见200) -> 重提 -> 通过生效
	wSub := doJSONReq(engine, http.MethodPost, "/api/v1/auth/account-requests", docTok, map[string]string{
		"request_type":  "IDENTITY_UPDATE",
		"new_real_name": "林正明",
		"new_id_card":   "110101198501015678",
		"reason":        "派出所户籍更名登记",
		"proof_note":    "HJ-2026-0091",
	})
	if wSub.Code != http.StatusOK {
		t.Fatalf("提交实名变更工单失败: %d %s", wSub.Code, wSub.Body.String())
	}
	var subResp struct {
		Data model.AccountChangeRequest `json:"data"`
	}
	_ = json.Unmarshal(wSub.Body.Bytes(), &subResp)
	req1ID := subResp.Data.ID

	if wDup := doJSONReq(engine, http.MethodPost, "/api/v1/auth/account-requests", docTok, map[string]string{
		"request_type":  "IDENTITY_UPDATE",
		"new_real_name": "林重复",
		"reason":        "重复提交测试",
	}); wDup.Code != http.StatusConflict {
		t.Fatalf("重复待审工单应返回 409，实际 %d: %s", wDup.Code, wDup.Body.String())
	}

	if wCan := doJSONReq(engine, http.MethodPost, fmt.Sprintf("/api/v1/auth/account-requests/%d/cancel", req1ID), docTok, nil); wCan.Code != http.StatusOK {
		t.Fatalf("撤回工单失败: %d %s", wCan.Code, wCan.Body.String())
	}

	wSub2 := doJSONReq(engine, http.MethodPost, "/api/v1/auth/account-requests", docTok, map[string]string{
		"request_type":  "IDENTITY_UPDATE",
		"new_real_name": "林正明",
		"reason":        "补交证明重新申请更名",
	})
	if wSub2.Code != http.StatusOK {
		t.Fatalf("重新提交工单失败: %d %s", wSub2.Code, wSub2.Body.String())
	}
	_ = json.Unmarshal(wSub2.Body.Bytes(), &subResp)
	req2ID := subResp.Data.ID

	if wRejEmpty := doJSONReq(engine, http.MethodPost, fmt.Sprintf("/api/v1/system/account-requests/%d/review", req2ID), adminTok, map[string]interface{}{
		"decision":       "REJECTED",
		"review_comment": "",
	}); wRejEmpty.Code != http.StatusBadRequest {
		t.Fatalf("无意见驳回应返回 400，实际 %d", wRejEmpty.Code)
	}
	if wRej := doJSONReq(engine, http.MethodPost, fmt.Sprintf("/api/v1/system/account-requests/%d/review", req2ID), adminTok, map[string]interface{}{
		"decision":       "REJECTED",
		"review_comment": "缺少证明材料编号",
	}); wRej.Code != http.StatusOK {
		t.Fatalf("驳回工单失败: %d %s", wRej.Code, wRej.Body.String())
	}

	wSub3 := doJSONReq(engine, http.MethodPost, "/api/v1/auth/account-requests", docTok, map[string]string{
		"request_type":  "IDENTITY_UPDATE",
		"new_real_name": "林正明",
		"new_id_card":   "110101198501015678",
		"reason":        "户籍更名正式审批",
		"proof_note":    "HJ-2026-0092",
	})
	if wSub3.Code != http.StatusOK {
		t.Fatalf("第三次提交实名工单失败: %d %s", wSub3.Code, wSub3.Body.String())
	}
	_ = json.Unmarshal(wSub3.Body.Bytes(), &subResp)
	req3ID := subResp.Data.ID

	if wApp := doJSONReq(engine, http.MethodPost, fmt.Sprintf("/api/v1/system/account-requests/%d/review", req3ID), adminTok, map[string]interface{}{
		"decision":       "APPROVED",
		"review_comment": "核验一致准予变更",
	}); wApp.Code != http.StatusOK {
		t.Fatalf("核准实名变更失败: %d %s", wApp.Code, wApp.Body.String())
	}

	var refreshedDoc model.User
	db.First(&refreshedDoc, doc.ID)
	if refreshedDoc.RealName != "林正明" || refreshedDoc.IDCard != "110101198501015678" {
		t.Fatalf("审批后用户档案未更新: real_name=%s id_card=%s", refreshedDoc.RealName, refreshedDoc.IDCard)
	}

	// 4. 构造在途未完结接诊、在途授权与待审跨院申请，验证离职注销工单审批闭环
	rec := model.MedicalRecord{
		RecordNo:   fmt.Sprintf("REC_GOV_%d", ts),
		PatientID:  pat.ID,
		DoctorID:   doc.ID,
		HospitalID: 1,
		DataType:   "EMR",
		Title:      "离职保留测试病历",
		Status:     "PENDING_EXAM",
		CreatedAt:  time.Now(),
	}
	authPolicy := model.Authorization{
		AuthNo:         fmt.Sprintf("AUTH_GOV_%d", ts),
		PatientID:      pat.ID,
		AuthTargetType: "DOCTOR",
		AuthTargetID:   doc.ID,
		ScopeType:      "ALL",
		StartTime:      time.Now().Add(-time.Hour),
		EndTime:        time.Now().Add(24 * time.Hour),
		Status:         "ACTIVE",
	}
	accessReq := model.AccessRequest{
		RequestNo:        fmt.Sprintf("REQ_GOV_%d", ts),
		DoctorID:         doc.ID,
		PatientID:        pat.ID,
		SourceHospitalID: 1,
		TargetHospitalID: 2,
		Purpose:          "跨院会诊",
		Status:           "PENDING",
		Decision:         "PENDING_CONFIRM",
		ExpireAt:         time.Now().Add(24 * time.Hour),
	}
	db.Create(&rec)
	db.Create(&authPolicy)
	db.Create(&accessReq)

	wResignSub := doJSONReq(engine, http.MethodPost, "/api/v1/auth/account-requests", docTok, map[string]string{
		"request_type":  "RESIGNATION_DEACTIVATE",
		"reason":        "调往其他省份医院任职",
		"handover_note": "科室患者交由主任跟进",
	})
	if wResignSub.Code != http.StatusOK {
		t.Fatalf("提交离职注销工单失败: %d %s", wResignSub.Code, wResignSub.Body.String())
	}
	_ = json.Unmarshal(wResignSub.Body.Bytes(), &subResp)
	resignReqID := subResp.Data.ID

	// 未勾选强制交接确认应返回 409
	wNeedConfirm := doJSONReq(engine, http.MethodPost, fmt.Sprintf("/api/v1/system/account-requests/%d/review", resignReqID), adminTok, map[string]interface{}{
		"decision":      "APPROVED",
		"force_confirm": false,
	})
	if wNeedConfirm.Code != http.StatusConflict {
		t.Fatalf("存在未完结接诊时未确认交接应返回 409，实际 %d: %s", wNeedConfirm.Code, wNeedConfirm.Body.String())
	}

	// 确认交接后核准离职注销应返回 200
	wResignOK := doJSONReq(engine, http.MethodPost, fmt.Sprintf("/api/v1/system/account-requests/%d/review", resignReqID), adminTok, map[string]interface{}{
		"decision":       "APPROVED",
		"review_comment": "已确认交接完成",
		"force_confirm":  true,
	})
	if wResignOK.Code != http.StatusOK {
		t.Fatalf("确认交接后核准离职注销失败: %d %s", wResignOK.Code, wResignOK.Body.String())
	}

	// 验证旧 JWT 立即失效
	if wOld := doJSONReq(engine, http.MethodGet, "/api/v1/auth/profile", docTok, nil); wOld.Code != http.StatusUnauthorized && wOld.Code != http.StatusForbidden {
		t.Fatalf("离职注销后旧 JWT 应被拦截(401/403)，实际 %d", wOld.Code)
	}

	// 验证登录返回离职注销提示
	wLogin := doJSONReq(engine, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": doc.Username,
		"password": pwd,
	})
	if wLogin.Code != http.StatusUnauthorized || !strings.Contains(wLogin.Body.String(), "离职注销") {
		t.Fatalf("离职注销账号登录应被拒并含离职注销提示，实际 %d: %s", wLogin.Code, wLogin.Body.String())
	}

	// 验证授权自动 REVOKED、申请自动 REJECTED、历史病历完好保留
	var gotAuth model.Authorization
	db.First(&gotAuth, authPolicy.ID)
	if gotAuth.Status != "REVOKED" {
		t.Fatalf("离职后在途授权应自动 REVOKED，实际 %s", gotAuth.Status)
	}
	var gotAccessReq model.AccessRequest
	db.First(&gotAccessReq, accessReq.ID)
	if gotAccessReq.Status != "REJECTED" {
		t.Fatalf("离职后待审调阅申请应自动 REJECTED，实际 %s", gotAccessReq.Status)
	}
	var recCount int64
	db.Model(&model.MedicalRecord{}).Where("id = ?", rec.ID).Count(&recCount)
	if recCount != 1 {
		t.Fatalf("离职注销严禁物理删除历史病历")
	}

	// 验证禁止直接恢复启用/修改资料/重置密码
	if w := doJSONReq(engine, http.MethodPut, fmt.Sprintf("/api/v1/system/users/%d/status", doc.ID), adminTok, map[string]string{"status": "NORMAL"}); w.Code != http.StatusBadRequest {
		t.Fatalf("已离职账号应禁止恢复启用(400)，实际 %d", w.Code)
	}
	if w := doJSONReq(engine, http.MethodPut, fmt.Sprintf("/api/v1/system/users/%d", doc.ID), adminTok, map[string]string{"real_name": "非法复写"}); w.Code != http.StatusBadRequest {
		t.Fatalf("已离职账号应禁止修改资料(400)，实际 %d", w.Code)
	}
	if w := doJSONReq(engine, http.MethodPost, fmt.Sprintf("/api/v1/system/users/%d/reset-password", doc.ID), adminTok, map[string]string{}); w.Code != http.StatusBadRequest {
		t.Fatalf("已离职账号应禁止重置密码(400)，实际 %d", w.Code)
	}

	// 5. 验证管理员直接办理离职注销闭环
	if wDirect := doJSONReq(engine, http.MethodPost, fmt.Sprintf("/api/v1/system/users/%d/resign", docDirect.ID), adminTok, map[string]interface{}{
		"reason":        "合同到期不再续签",
		"handover_note": "无待办患者",
	}); wDirect.Code != http.StatusOK {
		t.Fatalf("管理员直接办理离职注销失败: %d %s", wDirect.Code, wDirect.Body.String())
	}
	var gotDirect model.User
	db.First(&gotDirect, docDirect.ID)
	if gotDirect.Status != "DISABLED" || gotDirect.DeactivatedReason != "RESIGNED" {
		t.Fatalf("管理员直接离职注销状态异常: status=%s reason=%s", gotDirect.Status, gotDirect.DeactivatedReason)
	}
}
