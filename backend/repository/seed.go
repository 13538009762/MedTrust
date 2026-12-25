package repository

import (
	"crypto/sha256"
	"encoding/hex"
	"log"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"medtrust-backend/config"
	"medtrust-backend/model"
)

// SeedInitialData 启动时自动幂等写入指令书标准测试数据（生产环境自动禁用）
func SeedInitialData(db *gorm.DB) {
	if db == nil {
		return
	}
	if config.AppConfig.IsProduction() {
		log.Printf("[DB-Seed] 生产环境已禁用默认弱口令测试种子注入与锁定状态重置")
		return
	}

	// 1. 机构数据（与 init.sql / seed_db.py 统一单一真源）
	hospitals := []model.Hospital{
		{ID: 1, HospitalNo: "HOSP_A", Name: "第一人民医院", Level: "三甲", Address: "市中心解放路88号", Status: 1},
		{ID: 2, HospitalNo: "HOSP_B", Name: "省立中心医院", Level: "三甲", Address: "高新区科技大道120号", Status: 1},
		{ID: 3, HospitalNo: "HOSP_C", Name: "协和医学中心", Level: "三甲", Address: "大学城健康东路66号", Status: 1},
	}
	for _, h := range hospitals {
		db.Where("id = ? OR hospital_no = ?", h.ID, h.HospitalNo).FirstOrCreate(&h)
	}

	// 2. 科室数据（与 init.sql / seed_db.py 统一，含医院 B 心内科 ID=21）
	depts := []model.Department{
		{ID: 1, DeptNo: "DEPT_A01", HospitalID: 1, Name: "急诊科", Description: "急诊急救与综合创伤救治"},
		{ID: 2, DeptNo: "DEPT_A02", HospitalID: 1, Name: "心血管内科", Description: "冠心病、心绞痛、高血压、心律失常诊疗"},
		{ID: 3, DeptNo: "DEPT_A03", HospitalID: 1, Name: "医学检验科", Description: "临床生化、免疫检验、微生物与心肌标志物"},
		{ID: 4, DeptNo: "DEPT_A04", HospitalID: 1, Name: "骨科与创伤外科", Description: "关节置换、脊柱微创与运动创伤损伤修复"},
		{ID: 5, DeptNo: "DEPT_A05", HospitalID: 1, Name: "呼吸与危重症医学科", Description: "支气管哮喘、慢性气道阻塞疾病与肺部感染"},
		{ID: 6, DeptNo: "DEPT_B01", HospitalID: 2, Name: "急救中心", Description: "急危重症抢救、心源性休克与生命支持"},
		{ID: 16, DeptNo: "DEPT_A06", HospitalID: 1, Name: "放射影像与心电中心", Description: "CT/MRI/DR影像检查与心电生理诊断"},
		{ID: 17, DeptNo: "DEPT_B06", HospitalID: 2, Name: "医学检验科", Description: "临床生化、免疫检验、微生物与心肌标志物"},
		{ID: 18, DeptNo: "DEPT_B07", HospitalID: 2, Name: "放射影像与心电中心", Description: "CT/MRI/DR影像检查与心电生理诊断"},
		{ID: 19, DeptNo: "DEPT_C06", HospitalID: 3, Name: "医学检验科", Description: "临床生化、免疫检验、微生物与心肌标志物"},
		{ID: 20, DeptNo: "DEPT_C07", HospitalID: 3, Name: "放射影像与心电中心", Description: "CT/MRI/DR影像检查与心电生理诊断"},
		{ID: 21, DeptNo: "DEPT_B08", HospitalID: 2, Name: "心血管内科", Description: "心血管疾病与介入诊疗中心"},
	}
	for _, d := range depts {
		var existingDept model.Department
		if err := db.Where("id = ?", d.ID).First(&existingDept).Error; err != nil {
			db.Where("id = ? OR (hospital_id = ? AND dept_no = ?)", d.ID, d.HospitalID, d.DeptNo).FirstOrCreate(&d)
		} else if existingDept.DeptNo == "" || (d.ID == 4 && existingDept.HospitalID != 1) || (d.ID == 5 && existingDept.HospitalID != 1) || (d.ID == 6 && existingDept.HospitalID != 2) {
			db.Model(&existingDept).Updates(map[string]interface{}{
				"dept_no":     d.DeptNo,
				"hospital_id": d.HospitalID,
				"name":        d.Name,
				"description": d.Description,
			})
		}
	}

	// 3. 用户密码同一哈希 (123456)
	pwdHash, err := bcrypt.GenerateFromPassword([]byte("123456"), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("[DB-Seed] 生成种子用户密码哈希失败，中止种子用户注入: %v", err)
		return
	}
	hashStr := string(pwdHash)

	// 标准测试账号清单 (updatev1.txt 第九节 + ADM-06 院科一致性修正)
	seedUsers := []model.User{
		// doc_li: 李医生，第一人民医院-心血管内科，主任医师，NORMAL
		{UserNo: "DOC_LI_001", Username: "doc_li", PasswordHash: hashStr, RealName: "李建国", Role: "doctor", HospitalID: 1, DepartmentID: 2, Title: "主任医师", Phone: "13800000001", Status: "NORMAL"},
		// doc_wang: 王医生，省立中心医院-心血管内科，主治医师，NORMAL
		{UserNo: "DOC_WANG_001", Username: "doc_wang", PasswordHash: hashStr, RealName: "王明德", Role: "doctor", HospitalID: 2, DepartmentID: 21, Title: "主治医师", Phone: "13800000002", Status: "NORMAL"},
		// doc_chen: 陈医生，省立中心医院-急救中心，主治医师，NORMAL
		{UserNo: "DOC_CHEN_001", Username: "doc_chen", PasswordHash: hashStr, RealName: "陈建明", Role: "doctor", HospitalID: 2, DepartmentID: 6, Title: "主治医师", Phone: "13800000003", Status: "NORMAL"},
		// pat_zhang: 患者张三，user_no=PAT_001
		{UserNo: "PAT_001", Username: "pat_zhang", PasswordHash: hashStr, RealName: "张三", Role: "patient", HospitalID: 0, DepartmentID: 0, Title: "患者", Phone: "13900000001", IDCard: "110101198805122315", Status: "NORMAL"},
		// sup_zhao: 监管员赵主任，卫健委监管端
		{UserNo: "SUP_ZHAO_001", Username: "sup_zhao", PasswordHash: hashStr, RealName: "赵明远", Role: "supervisor", HospitalID: 0, DepartmentID: 0, Title: "监管主任", Phone: "13600000001", Status: "NORMAL"},
		// admin: 系统管理员 (非临床角色不绑定院科)
		{UserNo: "ADM_001", Username: "admin", PasswordHash: hashStr, RealName: "系统管理员", Role: "admin", HospitalID: 0, DepartmentID: 0, Title: "技术主管", Phone: "13700000001", Status: "NORMAL"},
	}

	for _, u := range seedUsers {
		var existing model.User
		if err := db.Where("username = ?", u.Username).First(&existing).Error; err != nil {
			if u.Username == "pat_zhang" {
				h := sha256.New()
				h.Write([]byte("MedTrust:Salt:" + u.UserNo + ":123456"))
				u.MedicalKeyHash = hex.EncodeToString(h.Sum(nil))
			}
			if err := db.Create(&u).Error; err != nil {
				log.Printf("[DB-Seed] 创建种子用户 %s 失败: %v", u.Username, err)
			}
		} else {
			// 仅补齐基础组织与职称属性并解除临时登录锁，保留用户已修改的密码及监管处置状态 (RESTRICTED/DISABLED)
			updates := map[string]interface{}{
				"role":               u.Role,
				"hospital_id":        u.HospitalID,
				"department_id":      u.DepartmentID,
				"title":              u.Title,
				"failed_login_count": 0,
				"locked_until":       nil,
			}
			if existing.PasswordHash == "" {
				updates["password_hash"] = u.PasswordHash
			}
			if existing.Status == "" {
				updates["status"] = u.Status
			}
			if u.Username == "pat_zhang" && existing.MedicalKeyHash == "" && existing.MedicalKey == "" {
				h := sha256.New()
				h.Write([]byte("MedTrust:Salt:" + existing.UserNo + ":123456"))
				updates["medical_key_hash"] = hex.EncodeToString(h.Sum(nil))
			}
			db.Model(&existing).Updates(updates)
		}
	}

	// ADM-06: 幂等修正历史跨院错配科室医生（确保所有医生/技师 department_id 隶属自身 hospital_id）
	var docUsers []model.User
	if err := db.Where("role IN ('doctor', 'technician') AND hospital_id > 0 AND department_id > 0").Find(&docUsers).Error; err == nil {
		for _, du := range docUsers {
			var dept model.Department
			if err := db.Select("id, hospital_id").First(&dept, du.DepartmentID).Error; err != nil || dept.HospitalID != du.HospitalID {
				var fallbackDept model.Department
				if err2 := db.Where("hospital_id = ?", du.HospitalID).Order("id asc").First(&fallbackDept).Error; err2 == nil {
					db.Model(&model.User{}).Where("id = ?", du.ID).Update("department_id", fallbackDept.ID)
				}
			}
		}
	}

	// ADM-06: 幂等回填 medical_records.department_id（仅补齐 department_id = 0，绝不修改 department_name 以保护 V1/V2 链上哈希）
	db.Exec(`
		UPDATE medical_records mr
		JOIN users u ON u.id = mr.doctor_id AND u.hospital_id = mr.hospital_id
		SET mr.department_id = u.department_id
		WHERE (mr.department_id = 0 OR mr.department_id IS NULL) AND u.department_id > 0
	`)

	// 4. 确保演示辅助账号无密码时补齐初始密码 123456 并解除临时暴破锁定（不覆盖已封禁/受限状态）
	demoUsernames := []string{
		"admin", "pat_zhang", "doc_li", "doc_wang", "doc_chen", "sup_zhao",
		"doc_a", "doc_b", "doc_c", "doc_a2", "doc_a3", "doc_b2", "doc_b3", "doc_b4", "doc_c2", "doc_c3", "doc_c4",
		"pat_li", "pat_wang", "pat_zhao", "pat_qian", "pat_sun", "pat_zhou", "pat_chen", "pat_zhouhq", "pat_linxz",
		"tech_lab_a", "tech_pacs_a", "tech_lab_b", "tech_pacs_b", "tech_lab_c", "tech_pacs_c", "supervisor",
	}
	db.Model(&model.User{}).Where("username IN ? AND (password_hash = '' OR password_hash IS NULL)", demoUsernames).Update("password_hash", hashStr)
	db.Model(&model.User{}).Where("username IN ?", demoUsernames).Updates(map[string]interface{}{
		"failed_login_count": 0,
		"locked_until":       nil,
	})

	// 5. 幂等迁移：将历史沿用 doctor 角色的医技账号（tech_*）升级为独立五角色模型 role = 'technician'
	db.Model(&model.User{}).
		Where("role = ? AND LOWER(TRIM(username)) LIKE ? ESCAPE '!'", "doctor", "tech!_%").
		Update("role", "technician")

	// 6. 幂等清洗：移除预设账号 real_name 中混入的职业/职称/院科后缀，仅在精确匹配旧名时更新，不覆盖用户手动修改过的姓名
	legacyNameFixes := []struct {
		Username   string
		LegacyName string
		CleanName  string
	}{
		{"doc_a", "李建国医生", "李建国"},
		{"doc_li", "李建国医生", "李建国"},
		{"doc_a2", "张伟林医生", "张伟林"},
		{"doc_a3", "刘晓敏医生", "刘晓敏"},
		{"doc_b", "王明德医生", "王明德"},
		{"doc_wang", "王明德医生", "王明德"},
		{"doc_chen", "陈建明医生", "陈建明"},
		{"doc_b2", "赵国良医生", "赵国良"},
		{"doc_b3", "孙雅琴医生", "孙雅琴"},
		{"doc_b4", "马建军医生", "马建军"},
		{"doc_c", "陈晓华医生", "陈晓华"},
		{"doc_c2", "周德成医生", "周德成"},
		{"doc_c3", "吴秀兰医生", "吴秀兰"},
		{"doc_c4", "郑天明医生", "郑天明"},
		{"tech_lab_a", "李主管 (第一医院·检验科)", "李志强"},
		{"tech_pacs_a", "王医生 (第一医院·影像中心)", "王志明"},
		{"tech_lab_b", "刘主管 (省立二院·检验科)", "刘海峰"},
		{"tech_pacs_b", "赵医生 (省立二院·影像中心)", "赵文博"},
		{"tech_lab_c", "孙主管 (协和三院·检验科)", "孙晓东"},
		{"tech_pacs_c", "钱医生 (协和三院·影像中心)", "钱思远"},
		{"sup_zhao", "赵主任", "赵明远"},
	}
	for _, fix := range legacyNameFixes {
		db.Model(&model.User{}).
			Where("username = ? AND real_name = ?", fix.Username, fix.LegacyName).
			Update("real_name", fix.CleanName)
	}

	// 主动迁移：扫描 users 表中所有长度小于 32 的明文 medical_key，自动哈希加密并清空明文
	var plainKeyUsers []model.User
	if err := db.Where("medical_key != '' AND (medical_key_hash = '' OR medical_key_hash IS NULL)").Find(&plainKeyUsers).Error; err == nil {
		for _, pu := range plainKeyUsers {
			cleanKey := strings.TrimSpace(pu.MedicalKey)
			if len(cleanKey) > 0 && len(cleanKey) < 32 {
				h := sha256.New()
				h.Write([]byte("MedTrust:Salt:" + pu.UserNo + ":" + cleanKey))
				newHash := hex.EncodeToString(h.Sum(nil))
				_ = db.Model(&model.User{}).Where("id = ?", pu.ID).Updates(map[string]interface{}{
					"medical_key_hash": newHash,
					"medical_key":      "",
				})
			}
		}
	}

	// 7. 幂等初始化演示患者急救健康档案（仅不存在时创建，绝不覆盖用户或医生已修改的数据）
	seedEmergencyProfiles := []struct {
		PatientUsername string
		EditorUsername  string
		BloodType       string
		Allergies       string
		ChronicDiseases string
		Contact         string
		Phone           string
	}{
		{
			PatientUsername: "pat_zhang",
			EditorUsername:  "doc_li",
			BloodType:       "A型 Rh+",
			Allergies:       "青霉素类（皮疹）、磺胺类",
			ChronicDiseases: "原发性高血压 2 级、冠心病（支架术后）",
			Contact:         "张丽（配偶）",
			Phone:           "13800138001",
		},
		{
			PatientUsername: "pat_li",
			EditorUsername:  "pat_li",
			BloodType:       "O型 Rh+",
			Allergies:       "无已知药物过敏史",
			ChronicDiseases: "支气管哮喘",
			Contact:         "李明（兄弟）",
			Phone:           "13800138002",
		},
		{
			PatientUsername: "pat_qian",
			EditorUsername:  "doc_wang",
			BloodType:       "B型 Rh+",
			Allergies:       "",
			ChronicDiseases: "",
			Contact:         "钱建华（父亲）",
			Phone:           "13800138005",
		},
		{
			PatientUsername: "pat_wang",
			EditorUsername:  "doc_chen",
			BloodType:       "AB型 Rh+",
			Allergies:       "阿司匹林（胃部不适慎用）",
			ChronicDiseases: "2型糖尿病、原发性高血压",
			Contact:         "王强（儿子）",
			Phone:           "13800138003",
		},
	}
	for _, sp := range seedEmergencyProfiles {
		var pat model.User
		if err := db.Where("username = ?", sp.PatientUsername).First(&pat).Error; err != nil {
			continue
		}
		var existingProfile model.PatientEmergencyProfile
		if err := db.Where("patient_id = ?", pat.ID).First(&existingProfile).Error; err == nil {
			continue
		}
		var editor model.User
		editorRole := "patient"
		editorName := pat.RealName
		editorTitle := "患者本人"
		editorHosp := ""
		editorDept := ""
		editorID := pat.ID
		if err := db.Where("username = ?", sp.EditorUsername).First(&editor).Error; err == nil {
			editorID = editor.ID
			editorName = editor.RealName
			editorRole = editor.Role
			if editor.Role == "patient" {
				editorTitle = "患者本人"
			} else {
				editorTitle = editor.Title
				if editor.HospitalID > 0 {
					var h model.Hospital
					if hErr := db.Select("name").First(&h, editor.HospitalID).Error; hErr == nil {
						editorHosp = h.Name
					}
				}
				if editor.DepartmentID > 0 {
					var d model.Department
					if dErr := db.Select("name").First(&d, editor.DepartmentID).Error; dErr == nil {
						editorDept = d.Name
					}
				}
			}
		}
		profile := model.PatientEmergencyProfile{
			PatientID:           pat.ID,
			BloodType:           sp.BloodType,
			Allergies:           sp.Allergies,
			ChronicDiseases:     sp.ChronicDiseases,
			EmergencyContact:    sp.Contact,
			EmergencyPhone:      sp.Phone,
			UpdatedByUserID:     editorID,
			UpdatedByName:       editorName,
			UpdatedByRole:       editorRole,
			UpdatedByTitle:      editorTitle,
			UpdatedByHospital:   editorHosp,
			UpdatedByDepartment: editorDept,
		}
		db.Where("patient_id = ?", pat.ID).FirstOrCreate(&profile)
	}

	log.Printf("[DB-Seed] MedTrust 标准测试种子账号与机构初始化完成")
}
