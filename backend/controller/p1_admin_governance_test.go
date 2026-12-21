package controller_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"medtrust-backend/config"
	"medtrust-backend/controller"
	"medtrust-backend/middleware"
	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/service"
)

func setupAdminGovEnv(t *testing.T) *gin.Engine {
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
	v1.POST("/auth/login", controller.DefaultAuthController.Login)

	authGroup := v1.Group("")
	authGroup.Use(middleware.JWTAuthMiddleware())
	{
		authGroup.GET("/auth/profile", controller.DefaultAuthController.Profile)

		authGroup.POST("/system/users", middleware.RequireRoles("admin"), controller.DefaultSystemController.CreateUser)
		authGroup.PUT("/system/users/:id", middleware.RequireRoles("admin"), controller.DefaultSystemController.UpdateUser)
		authGroup.POST("/system/users/:id/unlock", middleware.RequireRoles("admin"), controller.DefaultSystemController.UnlockUser)

		authGroup.GET("/medical-records", middleware.RequireRoles("doctor", "patient", "supervisor"), controller.DefaultMedicalController.List)
		authGroup.POST("/medical-records/upload", middleware.RequireRoles("doctor"), controller.DefaultMedicalController.Upload)
		authGroup.GET("/patients", middleware.RequireRoles("doctor", "supervisor"), controller.DefaultMedicalController.ListPatients)
		authGroup.POST("/encounters/initial", middleware.RequireRoles("doctor"), controller.DefaultMedicalController.CreateEncounterInitial)
		authGroup.POST("/encounters/:id/complete", middleware.RequireRoles("doctor"), controller.DefaultMedicalController.CompleteEncounterFinal)
		authGroup.GET("/exam-orders", middleware.RequireRoles("doctor", "technician", "patient", "supervisor"), controller.DefaultMedicalController.ListExamOrders)
		authGroup.POST("/exam-orders/:id/process", middleware.RequireRoles("doctor", "technician"), controller.DefaultMedicalController.ProcessExamOrder)
		authGroup.POST("/exam-orders/:id/complete", middleware.RequireRoles("doctor", "technician"), controller.DefaultMedicalController.CompleteExamOrder)
		authGroup.GET("/medical-files/:id/view", controller.DefaultMedicalController.ViewMedicalFile)
	}
	return r
}

func makeGovToken(t *testing.T, u *model.User) string {
	t.Helper()
	repository.InvalidateUserStatus(u.ID)
	repository.InvalidateUserMustChangePwd(u.ID)
	tok, err := middleware.GenerateToken(u)
	if err != nil {
		t.Fatalf("签发测试令牌失败: %v", err)
	}
	return tok
}

func TestADM02_CreatePatientClearsDirtyHospitalAndCrossHospitalExamOrdersVisible(t *testing.T) {
	r := setupAdminGovEnv(t)
	ts := time.Now().UnixNano()

	admin := model.User{
		UserNo:   fmt.Sprintf("ADM_GOV2_%d", ts),
		Username: fmt.Sprintf("adm_gov2_%d", ts),
		RealName: "治理管理员",
		Role:     "admin",
		Status:   "NORMAL",
	}
	if err := repository.DB.Create(&admin).Error; err != nil {
		t.Fatalf("创建管理员失败: %v", err)
	}
	defer func() {
		repository.InvalidateUserStatus(admin.ID)
		repository.DB.Unscoped().Delete(&admin)
	}()
	adminTok := makeGovToken(t, &admin)

	// 管理员建患者时故意带入脏机构、科室与职称字段
	payload, _ := json.Marshal(map[string]interface{}{
		"username":      fmt.Sprintf("pat_dirty_%d", ts),
		"password":      "PatDirty2026!",
		"real_name":     "跨院检查患者",
		"role":          "patient",
		"hospital_id":   1,
		"department_id": 1,
		"title":         "主治医师",
		"phone":         fmt.Sprintf("139%08d", ts%100000000),
		"id_card":       fmt.Sprintf("1101011990%08d", ts%100000000),
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/system/users", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+adminTok)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("创建患者失败: %d %s", w.Code, w.Body.String())
	}

	var createResp struct {
		Data struct {
			User model.User `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("解析响应失败: %v", err)
	}
	pat := createResp.Data.User
	defer func() {
		repository.InvalidateUserStatus(pat.ID)
		repository.DB.Unscoped().Delete(&pat)
	}()
	if pat.HospitalID != 0 || pat.DepartmentID != 0 || pat.Title != "" {
		t.Fatalf("ADM-02 失败：患者应被强制清零院科与职称，实际 hospital_id=%d dept_id=%d title=%q", pat.HospitalID, pat.DepartmentID, pat.Title)
	}

	// 在医院 1 与医院 2 各创建一张检查单，患者查询必须跨全网返回全部两张
	ord1 := model.MedicalExamOrder{
		OrderNo:    fmt.Sprintf("ORD_H1_%d", ts),
		PatientID:  pat.ID,
		HospitalID: 1,
		ExamItem:   "血常规",
		Status:     "PENDING",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	ord2 := model.MedicalExamOrder{
		OrderNo:    fmt.Sprintf("ORD_H2_%d", ts),
		PatientID:  pat.ID,
		HospitalID: 2,
		ExamItem:   "胸部CT",
		Status:     "PENDING",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	if err := repository.DB.Create(&ord1).Error; err != nil {
		t.Fatalf("创建检查单1失败: %v", err)
	}
	if err := repository.DB.Create(&ord2).Error; err != nil {
		t.Fatalf("创建检查单2失败: %v", err)
	}
	defer func() {
		repository.DB.Unscoped().Delete(&ord1)
		repository.DB.Unscoped().Delete(&ord2)
	}()

	patTok := makeGovToken(t, &pat)
	reqOrd := httptest.NewRequest(http.MethodGet, "/api/v1/exam-orders", nil)
	reqOrd.Header.Set("Authorization", "Bearer "+patTok)
	wOrd := httptest.NewRecorder()
	r.ServeHTTP(wOrd, reqOrd)
	if wOrd.Code != http.StatusOK {
		t.Fatalf("患者查询检查单失败: %d %s", wOrd.Code, wOrd.Body.String())
	}
	var ordResp struct {
		Data []model.MedicalExamOrder `json:"data"`
	}
	if err := json.Unmarshal(wOrd.Body.Bytes(), &ordResp); err != nil {
		t.Fatalf("解析检查单响应失败: %v", err)
	}
	if len(ordResp.Data) != 2 {
		t.Fatalf("ADM-02 失败：患者应看到跨院全部 2 张检查单，实际 %d", len(ordResp.Data))
	}
}

func TestADM03_CreateUpdateAndUnlockUserGovernance(t *testing.T) {
	r := setupAdminGovEnv(t)
	ts := time.Now().UnixNano()

	admin := model.User{
		UserNo:   fmt.Sprintf("ADM_GOV3_%d", ts),
		Username: fmt.Sprintf("adm_gov3_%d", ts),
		RealName: "管理员3",
		Role:     "admin",
		Status:   "NORMAL",
	}
	repository.DB.Create(&admin)
	defer func() {
		repository.InvalidateUserStatus(admin.ID)
		repository.DB.Unscoped().Delete(&admin)
	}()
	adminTok := makeGovToken(t, &admin)

	// 准备启用医院 A、停用医院 B 及医院 A 下的两个科室、医院 B 下的科室
	hospA := model.Hospital{HospitalNo: fmt.Sprintf("HA_%d", ts%1000000), Name: fmt.Sprintf("启用医院_%d", ts%10000), Status: 1}
	hospB := model.Hospital{HospitalNo: fmt.Sprintf("HB_%d", ts%1000000), Name: fmt.Sprintf("停用医院_%d", ts%10000), Status: 1}
	repository.DB.Create(&hospA)
	repository.DB.Create(&hospB)
	repository.DB.Model(&hospB).Update("status", 0) // GORM default:1 需显式置 0
	deptA1 := model.Department{HospitalID: hospA.ID, Name: "心内科", DeptNo: fmt.Sprintf("DA1_%d", ts%100000)}
	deptA2 := model.Department{HospitalID: hospA.ID, Name: "检验科", DeptNo: fmt.Sprintf("DA2_%d", ts%100000)}
	deptB1 := model.Department{HospitalID: hospB.ID, Name: "停用院科室", DeptNo: fmt.Sprintf("DB1_%d", ts%100000)}
	repository.DB.Create(&deptA1)
	repository.DB.Create(&deptA2)
	repository.DB.Create(&deptB1)
	defer func() {
		repository.DB.Unscoped().Delete(&deptA1)
		repository.DB.Unscoped().Delete(&deptA2)
		repository.DB.Unscoped().Delete(&deptB1)
		repository.DB.Unscoped().Delete(&hospA)
		repository.DB.Unscoped().Delete(&hospB)
	}()

	postCreate := func(body map[string]interface{}) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/system/users", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminTok)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// 1. 禁止向停用医院建医生或技师 (400)
	if w := postCreate(map[string]interface{}{
		"username": fmt.Sprintf("doc_dish_%d", ts), "real_name": "停用院医生", "role": "doctor",
		"hospital_id": hospB.ID, "department_id": deptB1.ID, "password": "DocPass2026!",
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("向停用医院建医生应返回 400，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := postCreate(map[string]interface{}{
		"username": fmt.Sprintf("tech_dish_%d", ts), "real_name": "停用院技师", "role": "technician",
		"hospital_id": hospB.ID, "department_id": deptB1.ID, "password": "TechPass2026!",
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("向停用医院建技师应返回 400，实际 %d: %s", w.Code, w.Body.String())
	}

	// 2. 禁止跨院绑定科室 (400)
	if w := postCreate(map[string]interface{}{
		"username": fmt.Sprintf("doc_crossd_%d", ts), "real_name": "跨院科室医生", "role": "doctor",
		"hospital_id": hospA.ID, "department_id": deptB1.ID, "password": "DocPass2026!",
	}); w.Code != http.StatusBadRequest {
		t.Fatalf("跨院绑定科室应返回 400，实际 %d: %s", w.Code, w.Body.String())
	}

	// 3. 合法创建医生
	phone := fmt.Sprintf("138%08d", ts%100000000)
	idCard := fmt.Sprintf("1101011991%08d", ts%100000000)
	docPwd := "DocValid2026!"
	wOk := postCreate(map[string]interface{}{
		"username": fmt.Sprintf("doc_ok_%d", ts), "real_name": "合规医生", "role": "doctor",
		"hospital_id": hospA.ID, "department_id": deptA1.ID, "title": "主治医师",
		"phone": phone, "id_card": idCard, "password": docPwd,
	})
	if wOk.Code != http.StatusOK {
		t.Fatalf("合法创建医生应返回 200，实际 %d: %s", wOk.Code, wOk.Body.String())
	}
	var createResp struct {
		Data struct {
			User model.User `json:"user"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wOk.Body.Bytes(), &createResp)
	doc := createResp.Data.User
	defer func() {
		repository.InvalidateUserStatus(doc.ID)
		repository.DB.Unscoped().Delete(&doc)
	}()

	// 4. 重复用户名/手机号/身份证应返回 409
	if w := postCreate(map[string]interface{}{
		"username": doc.Username, "real_name": "重名", "role": "patient", "password": "DocValid2026!",
	}); w.Code != http.StatusConflict {
		t.Fatalf("重复用户名应返回 409，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := postCreate(map[string]interface{}{
		"username": fmt.Sprintf("dup_ph_%d", ts), "real_name": "重手机", "role": "patient",
		"phone": phone, "password": "DocValid2026!",
	}); w.Code != http.StatusConflict {
		t.Fatalf("重复手机号应返回 409，实际 %d: %s", w.Code, w.Body.String())
	}
	if w := postCreate(map[string]interface{}{
		"username": fmt.Sprintf("dup_id_%d", ts), "real_name": "重身份证", "role": "patient",
		"id_card": idCard, "password": "DocValid2026!",
	}); w.Code != http.StatusConflict {
		t.Fatalf("重复身份证应返回 409，实际 %d: %s", w.Code, w.Body.String())
	}

	// 5. 非管理员调用编辑/解锁应返回 403
	docTok := makeGovToken(t, &doc)
	editBody, _ := json.Marshal(map[string]interface{}{"title": "越权修改"})
	reqForbEdit := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/system/users/%d", doc.ID), bytes.NewReader(editBody))
	reqForbEdit.Header.Set("Content-Type", "application/json")
	reqForbEdit.Header.Set("Authorization", "Bearer "+docTok)
	wForbEdit := httptest.NewRecorder()
	r.ServeHTTP(wForbEdit, reqForbEdit)
	if wForbEdit.Code != http.StatusForbidden {
		t.Fatalf("非管理员 PUT /system/users/:id 应返回 403，实际 %d", wForbEdit.Code)
	}
	reqForbUnlock := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/system/users/%d/unlock", doc.ID), nil)
	reqForbUnlock.Header.Set("Authorization", "Bearer "+docTok)
	wForbUnlock := httptest.NewRecorder()
	r.ServeHTTP(wForbUnlock, reqForbUnlock)
	if wForbUnlock.Code != http.StatusForbidden {
		t.Fatalf("非管理员 POST /system/users/:id/unlock 应返回 403，实际 %d", wForbUnlock.Code)
	}

	// 6. 管理员编辑医生科室、职称与手机号
	newPhone := fmt.Sprintf("137%08d", ts%100000000)
	admEditBody, _ := json.Marshal(map[string]interface{}{
		"department_id": deptA2.ID,
		"title":         "副主任医师",
		"phone":         newPhone,
	})
	reqEdit := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/v1/system/users/%d", doc.ID), bytes.NewReader(admEditBody))
	reqEdit.Header.Set("Content-Type", "application/json")
	reqEdit.Header.Set("Authorization", "Bearer "+adminTok)
	wEdit := httptest.NewRecorder()
	r.ServeHTTP(wEdit, reqEdit)
	if wEdit.Code != http.StatusOK {
		t.Fatalf("管理员编辑用户失败: %d %s", wEdit.Code, wEdit.Body.String())
	}
	updatedDoc, _ := repository.DefaultUserRepository.FindByID(doc.ID)
	if updatedDoc.DepartmentID != deptA2.ID || updatedDoc.Title != "副主任医师" || updatedDoc.Phone != newPhone {
		t.Fatalf("编辑用户字段未正确落库: dept=%d title=%q phone=%q", updatedDoc.DepartmentID, updatedDoc.Title, updatedDoc.Phone)
	}

	// 7. 连续 5 次输错密码触发锁定 -> 正确密码被拒 (401) -> 管理员解锁 (200) -> 正确密码登录成功 (200)
	for i := 0; i < 5; i++ {
		badLogin, _ := json.Marshal(map[string]string{"username": doc.Username, "password": "WrongPassword999!"})
		reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(badLogin))
		reqBad.Header.Set("Content-Type", "application/json")
		wBad := httptest.NewRecorder()
		r.ServeHTTP(wBad, reqBad)
	}
	goodLogin, _ := json.Marshal(map[string]string{"username": doc.Username, "password": docPwd})
	reqLocked := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(goodLogin))
	reqLocked.Header.Set("Content-Type", "application/json")
	wLocked := httptest.NewRecorder()
	r.ServeHTTP(wLocked, reqLocked)
	if wLocked.Code != http.StatusUnauthorized {
		t.Fatalf("连续 5 次输错后正确密码应被锁定拦截返回 401，实际 %d: %s", wLocked.Code, wLocked.Body.String())
	}

	reqUnlock := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/system/users/%d/unlock", doc.ID), nil)
	reqUnlock.Header.Set("Authorization", "Bearer "+adminTok)
	wUnlock := httptest.NewRecorder()
	r.ServeHTTP(wUnlock, reqUnlock)
	if wUnlock.Code != http.StatusOK {
		t.Fatalf("管理员解锁账号失败: %d %s", wUnlock.Code, wUnlock.Body.String())
	}

	reqAfterUnlock := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(goodLogin))
	reqAfterUnlock.Header.Set("Content-Type", "application/json")
	wAfterUnlock := httptest.NewRecorder()
	r.ServeHTTP(wAfterUnlock, reqAfterUnlock)
	if wAfterUnlock.Code != http.StatusOK {
		t.Fatalf("解锁后正确密码登录应返回 200，实际 %d: %s", wAfterUnlock.Code, wAfterUnlock.Body.String())
	}
}

func TestDisabledHospital_RedLine3_AllowsLoginAndProfile_BlocksClinicalWritesExamOrdersAndQueries(t *testing.T) {
	r := setupAdminGovEnv(t)
	ts := time.Now().UnixNano()
	rawPwd := "HospDis2026!"
	pwdHash, _ := bcrypt.GenerateFromPassword([]byte(rawPwd), bcrypt.DefaultCost)

	hosp := model.Hospital{HospitalNo: fmt.Sprintf("HDIS_%d", ts%1000000), Name: fmt.Sprintf("待停用测试院_%d", ts%10000), Status: 1}
	repository.DB.Create(&hosp)
	dept := model.Department{HospitalID: hosp.ID, Name: "检验科", DeptNo: fmt.Sprintf("DDIS_%d", ts%100000)}
	repository.DB.Create(&dept)

	doc := model.User{
		UserNo:       fmt.Sprintf("DOC_HD_%d", ts),
		Username:     fmt.Sprintf("doc_hd_%d", ts),
		PasswordHash: string(pwdHash),
		RealName:     "停用院医生",
		Role:         "doctor",
		HospitalID:   hosp.ID,
		DepartmentID: dept.ID,
		Status:       "NORMAL",
	}
	tech := model.User{
		UserNo:       fmt.Sprintf("TECH_HD_%d", ts),
		Username:     fmt.Sprintf("tech_hd_%d", ts),
		PasswordHash: string(pwdHash),
		RealName:     "停用院技师",
		Role:         "technician",
		HospitalID:   hosp.ID,
		DepartmentID: dept.ID,
		Status:       "NORMAL",
	}
	pat := model.User{
		UserNo:       fmt.Sprintf("PAT_HD_%d", ts),
		Username:     fmt.Sprintf("pat_hd_%d", ts),
		PasswordHash: string(pwdHash),
		RealName:     "停用院测试患者",
		Role:         "patient",
		Status:       "NORMAL",
	}
	repository.DB.Create(&doc)
	repository.DB.Create(&tech)
	repository.DB.Create(&pat)

	rec := model.MedicalRecord{
		RecordNo:   fmt.Sprintf("ENC_HD_%d", ts),
		PatientID:  pat.ID,
		DoctorID:   doc.ID,
		HospitalID: hosp.ID,
		DataType:   "EMR",
		Status:     "WAITING_EXAM",
		CreatedAt:  time.Now(),
	}
	repository.DB.Create(&rec)

	file := model.MedicalFile{
		RecordID:  rec.ID,
		FileName:  "lab_hd.txt",
		FileType:  "txt",
		IPFSCID:   fmt.Sprintf("QmTestHD%d", ts),
		CreatedAt: time.Now(),
	}
	repository.DB.Create(&file)

	ord := model.MedicalExamOrder{
		OrderNo:        fmt.Sprintf("ORD_HD_%d", ts),
		RecordID:       rec.ID,
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     hosp.ID,
		TechnicianID:   tech.ID,
		TechnicianName: tech.RealName,
		ExamItem:       "血常规",
		Status:         "PENDING",
		IPFSCID:        file.IPFSCID,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
	repository.DB.Create(&ord)

	defer func() {
		repository.DB.Unscoped().Delete(&ord)
		repository.DB.Unscoped().Delete(&file)
		repository.DB.Unscoped().Delete(&rec)
		repository.InvalidateUserStatus(doc.ID)
		repository.InvalidateUserStatus(tech.ID)
		repository.InvalidateUserStatus(pat.ID)
		repository.DB.Unscoped().Delete(&doc)
		repository.DB.Unscoped().Delete(&tech)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&dept)
		repository.DB.Unscoped().Delete(&hosp)
	}()

	// 停用该医院（GORM default:1 需显式 Update）
	if err := repository.DB.Model(&hosp).Update("status", 0).Error; err != nil {
		t.Fatalf("停用医院失败: %v", err)
	}

	assertLoginAndProfile := func(label, username string) string {
		loginBody, _ := json.Marshal(map[string]string{"username": username, "password": rawPwd})
		reqL := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
		reqL.Header.Set("Content-Type", "application/json")
		wL := httptest.NewRecorder()
		r.ServeHTTP(wL, reqL)
		if wL.Code != http.StatusOK {
			t.Fatalf("红线 3 违规：%s 在停用医院后应仍允许登录(200)，实际 %d: %s", label, wL.Code, wL.Body.String())
		}
		var lResp struct {
			Data struct {
				Token string     `json:"token"`
				User  model.User `json:"user"`
			} `json:"data"`
		}
		if err := json.Unmarshal(wL.Body.Bytes(), &lResp); err != nil || lResp.Data.Token == "" {
			t.Fatalf("解析 %s 登录响应失败: %v", label, err)
		}
		if lResp.Data.User.HospitalStatus == nil || *lResp.Data.User.HospitalStatus != 0 {
			t.Fatalf("%s 登录响应 hospital_status 应为 0，实际 %v", label, lResp.Data.User.HospitalStatus)
		}

		reqP := httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
		reqP.Header.Set("Authorization", "Bearer "+lResp.Data.Token)
		wP := httptest.NewRecorder()
		r.ServeHTTP(wP, reqP)
		if wP.Code != http.StatusOK {
			t.Fatalf("红线 3 违规：%s 在停用医院后 /auth/profile 应返回 200，实际 %d: %s", label, wP.Code, wP.Body.String())
		}
		var pResp struct {
			Data model.User `json:"data"`
		}
		_ = json.Unmarshal(wP.Body.Bytes(), &pResp)
		if pResp.Data.HospitalStatus == nil || *pResp.Data.HospitalStatus != 0 {
			t.Fatalf("%s /auth/profile hospital_status 应为 0，实际 %v", label, pResp.Data.HospitalStatus)
		}
		return lResp.Data.Token
	}

	docTok := assertLoginAndProfile("医生", doc.Username)
	techTok := assertLoginAndProfile("技师", tech.Username)

	assertStatus := func(label, method, path, tok string, body []byte, contentType string, want int) {
		var req *http.Request
		if body != nil {
			req = httptest.NewRequest(method, path, bytes.NewReader(body))
		} else {
			req = httptest.NewRequest(method, path, nil)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s 期望 HTTP %d，实际 %d: %s", label, want, w.Code, w.Body.String())
		}
	}

	// 医生业务写与调阅全部拦截 403
	initBody, _ := json.Marshal(map[string]interface{}{"patient_id": pat.ID, "chief_complaint": "头痛"})
	assertStatus("医生初诊", http.MethodPost, "/api/v1/encounters/initial", docTok, initBody, "application/json", http.StatusForbidden)

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("patient_id", fmt.Sprintf("%d", pat.ID))
	_ = mw.WriteField("diagnosis", "感冒")
	_ = mw.Close()
	assertStatus("医生直传", http.MethodPost, "/api/v1/medical-records/upload", docTok, mpBuf.Bytes(), mw.FormDataContentType(), http.StatusForbidden)

	compBody, _ := json.Marshal(map[string]interface{}{"diagnosis": "终诊", "treatment_plan": "观察"})
	assertStatus("医生终诊", http.MethodPost, fmt.Sprintf("/api/v1/encounters/%d/complete", rec.ID), docTok, compBody, "application/json", http.StatusForbidden)
	assertStatus("医生病历列表", http.MethodGet, "/api/v1/medical-records", docTok, nil, "", http.StatusForbidden)
	assertStatus("医生患者目录", http.MethodGet, "/api/v1/patients", docTok, nil, "", http.StatusForbidden)
	assertStatus("医生检查单列表", http.MethodGet, "/api/v1/exam-orders", docTok, nil, "", http.StatusForbidden)

	// 技师检查单与附件查阅全部拦截 403
	assertStatus("技师检查单列表", http.MethodGet, "/api/v1/exam-orders", techTok, nil, "", http.StatusForbidden)
	assertStatus("技师接单", http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/process", ord.ID), techTok, nil, "", http.StatusForbidden)
	assertStatus("技师回传", http.MethodPost, fmt.Sprintf("/api/v1/exam-orders/%d/complete", ord.ID), techTok, nil, "", http.StatusForbidden)
	assertStatus("技师附件查阅", http.MethodGet, fmt.Sprintf("/api/v1/medical-files/%d/view", file.ID), techTok, nil, "", http.StatusForbidden)
}
