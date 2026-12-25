package service

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"medtrust-backend/model"
	"medtrust-backend/pkg/risk"
	"medtrust-backend/pkg/sse"
	"medtrust-backend/repository"
)

var (
	ErrEmergencyProfileForbidden = errors.New("无权访问或修改该患者的急救健康档案")
	ErrEmergencyProfileNotFound  = errors.New("目标患者不存在")
	errProfileDoctorRestricted   = errors.New("当前执业医生账号处于受限或停用状态，无权修改患者急救档案")
	errProfileHospitalDisabled   = errors.New("所属医疗机构已停用，暂停修改患者急救档案")
	errProfileTechForbidden      = errors.New("医技/检验账号职责隔离：无权查阅或编辑患者临床急救健康档案")
	errProfileNoClinicalRelation = errors.New("权限拦截：您与该患者暂无本院接诊记录、有效病历调阅权限或有效患者授权，无权修改其急救健康档案")

	reEmergencyPhone           = regexp.MustCompile(`^[0-9+\-\s]{7,20}$`)
	reAllergyAdversative       = regexp.MustCompile(`但是|然而|不过|唯独|但|却`)
	reAllergyExactSafe         = regexp.MustCompile(`^(?:无|暂无|阴性|未见|未发现|否认|未报告|未登记|不详|无已知|无明确|明确否认.*|否认.*|暂无.*|暂未.*|未见.*|未发现.*|未报告.*|无(?:任何|明显|已知|明确|既往)?(?:药物|食物|临床)?过敏.*|对?[^\s,，;；。]{1,12}(?:药物|食物)?不过敏|[^\s,，;；。]{1,12}皮试阴性)$`)
	reAllergyClauseSplitter    = regexp.MustCompile(`[,，;；。\n]+`)
	reUnrecordedClinicalValues = regexp.MustCompile(`^(?:|-|--|未登记|未填写|未记录|暂未登记|暂无登记|不详|未知|none|n/a|null|undefined)$`)
)

type chronicKeywordRule struct {
	Label    string
	Keywords []string
}

var chronicConditionRules = []chronicKeywordRule{
	{Label: "高血压", Keywords: []string{"高血压"}},
	{Label: "冠心病", Keywords: []string{"冠心病", "冠状动脉粥样硬化性心脏病", "冠状动脉支架", "心肌梗死", "陈旧性心梗"}},
	{Label: "2型糖尿病", Keywords: []string{"2型糖尿病", "二型糖尿病"}},
	{Label: "糖尿病", Keywords: []string{"糖尿病"}},
	{Label: "支气管哮喘", Keywords: []string{"支气管哮喘", "哮喘"}},
	{Label: "慢阻肺(COPD)", Keywords: []string{"慢阻肺", "慢性阻塞性肺疾病", "copd"}},
	{Label: "高脂血症", Keywords: []string{"高脂血症", "高血脂", "血脂异常"}},
	{Label: "心房颤动", Keywords: []string{"心房颤动", "房颤"}},
	{Label: "心力衰竭", Keywords: []string{"心力衰竭", "心衰"}},
	{Label: "慢性肾脏病", Keywords: []string{"慢性肾脏病", "慢性肾功能不全", "尿毒症"}},
	{Label: "脑卒中", Keywords: []string{"脑卒中", "脑梗死", "脑出血", "脑梗"}},
	{Label: "痛风", Keywords: []string{"痛风", "高尿酸血症"}},
	{Label: "甲状腺功能亢进", Keywords: []string{"甲状腺功能亢进", "甲亢"}},
	{Label: "甲状腺功能减退", Keywords: []string{"甲状腺功能减退", "甲减"}},
	{Label: "癫痫", Keywords: []string{"癫痫"}},
	{Label: "肝硬化", Keywords: []string{"肝硬化"}},
	{Label: "消化性溃疡", Keywords: []string{"消化性溃疡", "胃溃疡", "十二指肠溃疡"}},
	{Label: "慢性乙型肝炎", Keywords: []string{"慢性乙型肝炎", "慢性乙肝", "乙肝携带"}},
}

// normalizeEmergencyField 清洗占位符（"未登记"、"-"、空串等统一归一为 ""）
func normalizeEmergencyField(val string) string {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" || reUnrecordedClinicalValues.MatchString(strings.ToLower(trimmed)) {
		return ""
	}
	return trimmed
}

// findAllergyAdversative 查找转折连词（RE2 不支持负向预查，此处手动排除“不过敏”）
func findAllergyAdversative(clause string) (int, int, bool) {
	offset := 0
	for offset < len(clause) {
		loc := reAllergyAdversative.FindStringIndex(clause[offset:])
		if loc == nil {
			return 0, 0, false
		}
		start := offset + loc[0]
		end := offset + loc[1]
		if clause[start:end] == "不过" && strings.HasPrefix(clause[end:], "敏") {
			offset = end
			continue
		}
		return start, end, true
	}
	return 0, 0, false
}

// HasRealAllergyText 与前端 emergencyPatientUtils.ts 保持一致的三态过敏判定：
// 占位符及明确否认表述（如“无已知药物过敏史”）返回 false，仅真实致敏史返回 true。
func HasRealAllergyText(raw string) bool {
	t := normalizeEmergencyField(raw)
	if t == "" {
		return false
	}
	clauses := reAllergyClauseSplitter.Split(t, -1)
	checked := 0
	for _, c := range clauses {
		clause := strings.TrimSpace(c)
		if clause == "" {
			continue
		}
		checked++
		if start, end, ok := findAllergyAdversative(clause); ok {
			left := strings.TrimSpace(clause[:start])
			right := strings.TrimSpace(clause[end:])
			leftAllergy := left != "" && !reAllergyExactSafe.MatchString(left)
			rightAllergy := right != "" && !reAllergyExactSafe.MatchString(right)
			if leftAllergy || rightAllergy {
				return true
			}
			continue
		}
		if !reAllergyExactSafe.MatchString(clause) {
			return true
		}
	}
	if checked == 0 {
		return false
	}
	return false
}

// ExtractDerivedChronicDiseases 从调用者已获权的历史病历肯定性诊断中提取慢病标签并排除已登记项
func ExtractDerivedChronicDiseases(records []model.MedicalRecord, existingChronic string) []string {
	if len(records) == 0 {
		return nil
	}
	existingLower := strings.ToLower(normalizeEmergencyField(existingChronic))
	seen := make(map[string]bool)
	var out []string
	for _, r := range records {
		affirm := strings.ToLower(filterAffirmativeClinicalFields(r.Diagnosis, r.InitialDiagnosis))
		if affirm == "" {
			continue
		}
		for _, rule := range chronicConditionRules {
			if seen[rule.Label] {
				continue
			}
			// 已有“2型糖尿病”时不再重复追加宽泛的“糖尿病”
			if rule.Label == "糖尿病" && (seen["2型糖尿病"] || strings.Contains(existingLower, "2型糖尿病") || strings.Contains(existingLower, "二型糖尿病")) {
				continue
			}
			matched := false
			for _, kw := range rule.Keywords {
				if strings.Contains(affirm, strings.ToLower(kw)) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			if existingLower != "" && strings.Contains(existingLower, strings.ToLower(rule.Label)) {
				seen[rule.Label] = true
				continue
			}
			seen[rule.Label] = true
			out = append(out, rule.Label)
			if len(out) >= 6 {
				return out
			}
		}
	}
	return out
}

// ExtractDerivedAllergyClues 从调用者已获权的历史病历肯定性文本中抽取疑似过敏/不良反应线索（最多 3 条）
func ExtractDerivedAllergyClues(records []model.MedicalRecord) []string {
	if len(records) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var clues []string
	for _, r := range records {
		affirm := filterAffirmativeClinicalFields(r.Symptoms, r.ChiefComplaint, r.DiagnosticBasis, r.TreatmentPlan)
		if !hasAllergyEvidenceInAffirmativeText(affirm) {
			continue
		}
		label := r.RecordNo
		if strings.TrimSpace(label) == "" {
			label = fmt.Sprintf("#%d", r.ID)
		}
		if seen[label] {
			continue
		}
		seen[label] = true
		clues = append(clues, fmt.Sprintf("病历 %s 提及疑似药物过敏/不良反应，用药前请复核", label))
		if len(clues) >= 3 {
			break
		}
	}
	return clues
}

// BuildEmergencyProfileEditorDTO 构造最新编辑人身份快照展示对象
func BuildEmergencyProfileEditorDTO(p *model.PatientEmergencyProfile) *model.EmergencyProfileEditorDTO {
	if p == nil || (p.UpdatedByUserID == 0 && strings.TrimSpace(p.UpdatedByName) == "") {
		return nil
	}
	roleLabel := "系统"
	switch p.UpdatedByRole {
	case "doctor":
		roleLabel = "执业医生"
	case "patient":
		roleLabel = "患者本人"
	}
	updatedAt := ""
	if !p.UpdatedAt.IsZero() {
		updatedAt = p.UpdatedAt.Format("2006-01-02 15:04")
	}
	return &model.EmergencyProfileEditorDTO{
		UserID:     p.UpdatedByUserID,
		Name:       p.UpdatedByName,
		Role:       p.UpdatedByRole,
		RoleLabel:  roleLabel,
		Title:      p.UpdatedByTitle,
		Hospital:   p.UpdatedByHospital,
		Department: p.UpdatedByDepartment,
		UpdatedAt:  updatedAt,
	}
}

// ApplyEmergencyProfileToUser 将持久化急救档案、最新编辑人及已授权推导线索安全回填至 User 响应模型
func ApplyEmergencyProfileToUser(
	user *model.User,
	profile *model.PatientEmergencyProfile,
	latestVitalSigns string,
	derivedChronics []string,
	derivedAllergyClues []string,
	includeClinical bool,
) {
	if user == nil || user.Role != "patient" {
		return
	}
	user.HasMedicalKey = strings.TrimSpace(user.MedicalKeyHash) != "" || strings.TrimSpace(user.MedicalKey) != ""

	if !includeClinical {
		user.LatestVitalSigns = "未登记"
		user.BloodType = "未登记"
		user.Allergies = "未登记"
		user.HasAllergies = false
		user.ChronicDiseases = "未登记"
		user.EmergencyContact = "未登记"
		user.EmergencyPhone = "未登记"
		user.EmergencyProfileEditor = nil
		user.DerivedChronicDiseases = nil
		user.DerivedAllergyClues = nil
		return
	}

	if strings.TrimSpace(latestVitalSigns) != "" {
		user.LatestVitalSigns = latestVitalSigns
	} else {
		user.LatestVitalSigns = "未登记"
	}

	if profile != nil {
		user.BloodType = normalizeEmergencyField(profile.BloodType)
		user.Allergies = normalizeEmergencyField(profile.Allergies)
		user.ChronicDiseases = normalizeEmergencyField(profile.ChronicDiseases)
		user.EmergencyContact = normalizeEmergencyField(profile.EmergencyContact)
		user.EmergencyPhone = normalizeEmergencyField(profile.EmergencyPhone)
		user.EmergencyProfileEditor = BuildEmergencyProfileEditorDTO(profile)
	} else {
		user.BloodType = ""
		user.Allergies = ""
		user.ChronicDiseases = ""
		user.EmergencyContact = ""
		user.EmergencyPhone = ""
		user.EmergencyProfileEditor = nil
	}

	if user.BloodType == "" {
		user.BloodType = "未登记"
	}
	if user.Allergies == "" {
		user.Allergies = "未登记"
		user.HasAllergies = false
	} else {
		user.HasAllergies = HasRealAllergyText(user.Allergies)
	}
	if user.ChronicDiseases == "" {
		user.ChronicDiseases = "未登记"
	}
	if user.EmergencyContact == "" {
		user.EmergencyContact = "未登记"
	}
	if user.EmergencyPhone == "" {
		user.EmergencyPhone = "未登记"
	}
	user.DerivedChronicDiseases = derivedChronics
	user.DerivedAllergyClues = derivedAllergyClues
}

func collectAuthorizedClinicalSummary(patientIDs []uint64, callerUserID uint64, callerRole string) (map[uint64]string, map[uint64][]model.MedicalRecord) {
	latestVitalsMap := make(map[uint64]string)
	authorizedRecordsMap := make(map[uint64][]model.MedicalRecord)

	if len(patientIDs) == 0 || callerRole == "supervisor" || callerRole == "admin" || callerRole == "technician" {
		return latestVitalsMap, authorizedRecordsMap
	}
	recs, err := repository.DefaultMedicalRepository.FindClinicalSummaryRecordsByPatientIDs(patientIDs)
	if err != nil || len(recs) == 0 {
		return latestVitalsMap, authorizedRecordsMap
	}

	if callerRole == "doctor" && callerUserID > 0 {
		var caller model.User
		var callerDeptName string
		if uPtr, uErr := repository.DefaultUserRepository.FindByID(callerUserID); uErr == nil && uPtr != nil {
			caller = *uPtr
		}
		if caller.ID == 0 || caller.Role != "doctor" || IsTechAccount(caller) || caller.Status == "DISABLED" {
			return latestVitalsMap, authorizedRecordsMap
		}
		if caller.HospitalID > 0 {
			if hPtr, hErr := repository.DefaultHospitalRepository.FindByID(caller.HospitalID); hErr != nil || hPtr == nil || hPtr.Status == 0 {
				return latestVitalsMap, authorizedRecordsMap
			}
		}
		if caller.DepartmentID > 0 {
			if dPtr, dErr := repository.DefaultUserRepository.FindDepartmentByID(caller.DepartmentID); dErr == nil && dPtr != nil {
				callerDeptName = dPtr.Name
			}
		}
		hospIDs := make([]uint64, 0, len(recs))
		for _, r := range recs {
			if r.HospitalID > 0 {
				hospIDs = append(hospIDs, r.HospitalID)
			}
		}
		hospMap := loadHospitalsBatchService(hospIDs)

		now := time.Now()
		if DefaultAccessEngine != nil {
			now = DefaultAccessEngine.currentTime()
		}
		docAuths, _ := repository.DefaultAuthPolicyRepository.ListActiveAuthorizationsForDoctorByPatients(callerUserID, caller.HospitalID, patientIDs, now)
		privAuths, _ := repository.DefaultAuthPolicyRepository.ListPrivAuthsByPatients(patientIDs, now)
		consentIdx := repository.NewDoctorConsentIndex(docAuths, privAuths, callerUserID, caller.HospitalID, now)

		// 严格 PAT-04 破窗随访有效性：必须同时具备未撤销的 AUTH_EMG* 授权且无更新的 SINGLE PRIVATE 锁
		latestPrivByRec := make(map[uint64]model.Authorization)
		for _, pa := range privAuths {
			if pa.ScopeType == "SINGLE" && pa.RecordID > 0 && pa.AuthTargetType == "PRIVATE" && pa.IsActiveAt(now) {
				if cur, exists := latestPrivByRec[pa.RecordID]; !exists || repository.IsAuthorizationNewerThan(pa, cur) {
					latestPrivByRec[pa.RecordID] = pa
				}
			}
		}
		activeEmgAuthRecs := make(map[uint64]bool)
		for _, da := range docAuths {
			if da.IsActiveAt(now) && strings.HasPrefix(da.AuthNo, "AUTH_EMG") && da.AuthTargetType == "DOCTOR" && da.AuthTargetID == callerUserID && da.RecordID > 0 {
				activeEmgAuthRecs[da.RecordID] = true
			}
		}
		emgRecSet := make(map[uint64]bool)
		if emgs, eErr := repository.DefaultEmergencyRepository.ListRecentActiveEmgs(callerUserID, now.Add(-24*time.Hour)); eErr == nil {
			for _, e := range emgs {
				if !activeEmgAuthRecs[e.RecordID] {
					continue
				}
				if priv, hasPriv := latestPrivByRec[e.RecordID]; hasPriv && priv.CreatedAt.After(e.CreatedAt) {
					continue
				}
				emgRecSet[e.RecordID] = true
			}
		}
		isSenior := caller.Title == "主任医师" || caller.Title == "副主任医师"

		type riskKey struct {
			patientID uint64
			isCross   bool
		}
		riskCache := make(map[riskKey]risk.RiskEvaluation)

		for _, r := range recs {
			if r.HospitalID > 0 {
				if h, ok := hospMap[r.HospitalID]; !ok || h.Status == 0 {
					continue
				}
			}
			allowed := false
			accessChan := ""
			if r.DoctorID == callerUserID {
				allowed = true
				accessChan = "OWNER"
			} else if r.HospitalID > 0 && r.HospitalID == caller.HospitalID {
				hasPriv := consentIdx.HasPrivateLock(r.ID)
				hasAuth, _ := consentIdx.Evaluate(r.PatientID, r.ID)
				if caller.Status != "RESTRICTED" && emgRecSet[r.ID] {
					allowed = true
					accessChan = "BREAK_GLASS"
				} else if !hasPriv && (IsSameDepartmentCollab(caller, callerDeptName, r) || isSenior) {
					allowed = true
					accessChan = "HOSPITAL"
				} else if hasAuth {
					allowed = true
					accessChan = "AUTHORIZED"
				}
			} else if caller.Status != "RESTRICTED" {
				hasAuth, _ := consentIdx.Evaluate(r.PatientID, r.ID)
				if emgRecSet[r.ID] {
					allowed = true
					accessChan = "BREAK_GLASS"
				} else if hasAuth {
					allowed = true
					accessChan = "AUTHORIZED"
				}
			}
			if !allowed {
				continue
			}
			if accessChan != "OWNER" && DefaultAccessEngine != nil && DefaultAccessEngine.GetRiskEngine() != nil {
				isCross := r.HospitalID != caller.HospitalID
				rk := riskKey{patientID: r.PatientID, isCross: isCross}
				eval, cached := riskCache[rk]
				if !cached {
					eval = DefaultAccessEngine.GetRiskEngine().Evaluate(caller.ID, r.PatientID, isCross, true, false)
					riskCache[rk] = eval
				}
				if eval.Level == "HIGH" {
					continue
				}
				if eval.Level == "MEDIUM" && accessChan != "BREAK_GLASS" {
					recentConfirm := consentIdx.HasRecentExplicitDoctorConfirm(r.PatientID, r.ID, now)
					sameHospCollabS1 := !isCross && accessChan == "HOSPITAL" && isOnlyRestrictedStatusMedium(eval)
					if !sameHospCollabS1 && !(canWaiveMediumWithExplicitConfirm(eval, isCross, caller.Status) && recentConfirm) {
						continue
					}
				}
			}
			authorizedRecordsMap[r.PatientID] = append(authorizedRecordsMap[r.PatientID], r)
			if strings.TrimSpace(r.VitalSigns) != "" {
				if _, exists := latestVitalsMap[r.PatientID]; !exists {
					latestVitalsMap[r.PatientID] = r.VitalSigns
				}
			}
		}
		return latestVitalsMap, authorizedRecordsMap
	}

	if callerRole == "patient" && callerUserID > 0 {
		for _, r := range recs {
			if r.PatientID != callerUserID {
				continue
			}
			authorizedRecordsMap[r.PatientID] = append(authorizedRecordsMap[r.PatientID], r)
			if strings.TrimSpace(r.VitalSigns) != "" {
				if _, exists := latestVitalsMap[r.PatientID]; !exists {
					latestVitalsMap[r.PatientID] = r.VitalSigns
				}
			}
		}
		return latestVitalsMap, authorizedRecordsMap
	}

	return latestVitalsMap, authorizedRecordsMap
}

// GetEnrichedPatientForCaller 获取单个患者完整急救档案与当前调用者可见的推导线索
func (s *MedicalService) GetEnrichedPatientForCaller(patientID, callerUserID uint64, callerRole string) (*model.User, error) {
	if patientID == 0 {
		return nil, ErrEmergencyProfileNotFound
	}
	if callerRole == "patient" && callerUserID != patientID {
		return nil, ErrEmergencyProfileForbidden
	}
	if callerRole != "doctor" && callerRole != "patient" {
		return nil, ErrEmergencyProfileForbidden
	}
	caller, cErr := repository.DefaultUserRepository.FindByID(callerUserID)
	if cErr != nil || caller == nil || caller.Role != callerRole || caller.Status == "DISABLED" {
		return nil, ErrEmergencyProfileForbidden
	}
	if callerRole == "doctor" && IsTechAccount(*caller) {
		return nil, errProfileTechForbidden
	}
	patient, err := repository.DefaultUserRepository.FindByID(patientID)
	if err != nil || patient == nil || patient.Role != "patient" {
		return nil, ErrEmergencyProfileNotFound
	}
	s.enrichPatientIdentityProfile(patient)

	profile, pErr := repository.DefaultEmergencyProfileRepository.FindByPatientID(patientID)
	if pErr != nil {
		profile = nil
	}
	vitalsMap, authRecsMap := collectAuthorizedClinicalSummary([]uint64{patientID}, callerUserID, callerRole)
	existingChronic := ""
	if profile != nil {
		existingChronic = profile.ChronicDiseases
	}
	authRecs := authRecsMap[patientID]
	derivedChronics := ExtractDerivedChronicDiseases(authRecs, existingChronic)
	derivedAllergyClues := ExtractDerivedAllergyClues(authRecs)
	ApplyEmergencyProfileToUser(patient, profile, vitalsMap[patientID], derivedChronics, derivedAllergyClues, true)
	return patient, nil
}

// UpsertPatientEmergencyProfile 创建或更新患者急救健康档案，强制留存最新编辑人完整身份并写入审计日志
func (s *MedicalService) UpsertPatientEmergencyProfile(
	patientID uint64,
	req model.UpdateEmergencyProfileRequest,
	editorUserID uint64,
	editorRole, clientIP, userAgent string,
) (*model.User, error) {
	if patientID == 0 || editorUserID == 0 {
		return nil, ErrEmergencyProfileNotFound
	}
	if editorRole == "patient" && editorUserID != patientID {
		return nil, ErrEmergencyProfileForbidden
	}
	if editorRole != "patient" && editorRole != "doctor" {
		return nil, ErrEmergencyProfileForbidden
	}

	patient, err := repository.DefaultUserRepository.FindByID(patientID)
	if err != nil || patient == nil || patient.Role != "patient" {
		return nil, ErrEmergencyProfileNotFound
	}

	editor, err := repository.DefaultUserRepository.FindByID(editorUserID)
	if err != nil || editor == nil || editor.Role != editorRole {
		return nil, ErrEmergencyProfileForbidden
	}
	if editorRole == "doctor" {
		if IsTechAccount(*editor) {
			return nil, errProfileTechForbidden
		}
		if editor.Status != "NORMAL" {
			return nil, errProfileDoctorRestricted
		}
		if editor.HospitalID == 0 {
			return nil, errProfileHospitalDisabled
		}
		if hosp, hErr := repository.DefaultHospitalRepository.FindByID(editor.HospitalID); hErr != nil || hosp == nil || hosp.Status == 0 {
			return nil, errProfileHospitalDisabled
		}
		// 决策 2：医生编辑患者急救档案必须至少满足 1 项医患临床关系
		hasClinicalRelation := false
		// (a) 存在本院或本人经治的就诊/病历记录
		if patRecs, rErr := repository.DefaultMedicalRepository.FindRecordsByPatient(patient.ID); rErr == nil {
			for _, r := range patRecs {
				if r.DoctorID == editor.ID || (editor.HospitalID > 0 && r.HospitalID == editor.HospitalID) {
					hasClinicalRelation = true
					break
				}
			}
		}
		// (b) 至少存在 1 份当前合法可调阅病历（含有效 PAT-04 破窗、同科/专家协同或有效同意）
		if !hasClinicalRelation {
			if _, authRecsMap := collectAuthorizedClinicalSummary([]uint64{patient.ID}, editor.ID, "doctor"); len(authRecsMap[patient.ID]) > 0 {
				hasClinicalRelation = true
			}
		}
		// (c) 存在覆盖该患者的活跃授权凭证
		if !hasClinicalRelation {
			now := time.Now()
			if DefaultAccessEngine != nil {
				now = DefaultAccessEngine.currentTime()
			}
			if docAuths, aErr := repository.DefaultAuthPolicyRepository.ListActiveAuthorizationsForDoctorByPatients(editor.ID, editor.HospitalID, []uint64{patient.ID}, now); aErr == nil {
				for _, a := range docAuths {
					if a.IsActiveAt(now) {
						hasClinicalRelation = true
						break
					}
				}
			}
		}
		if !hasClinicalRelation {
			DefaultAuditService.LogDetailed(AuditEntry{
				UserID:        editor.ID,
				OperationType: "UPDATE_EMERGENCY_PROFILE_BLOCKED",
				TargetType:    "PATIENT",
				TargetID:      patient.UserNo,
				HospitalID:    editor.HospitalID,
				Result:        "INTERCEPTED",
				RiskLevel:     "HIGH",
				Source:        "WEB",
				Reason:        errProfileNoClinicalRelation.Error(),
				IPAddress:     clientIP,
				UserAgent:     userAgent,
			})
			return nil, errProfileNoClinicalRelation
		}
	}

	bloodType := normalizeEmergencyField(req.BloodType)
	allergies := normalizeEmergencyField(req.Allergies)
	chronic := normalizeEmergencyField(req.ChronicDiseases)
	contact := normalizeEmergencyField(req.EmergencyContact)
	phone := normalizeEmergencyField(req.EmergencyPhone)

	if utf8.RuneCountInString(bloodType) > 32 {
		return nil, errors.New("血型字段长度不能超过 32 个字符")
	}
	if utf8.RuneCountInString(allergies) > 500 {
		return nil, errors.New("过敏史内容不能超过 500 个字符")
	}
	if utf8.RuneCountInString(chronic) > 500 {
		return nil, errors.New("既往慢病内容不能超过 500 个字符")
	}
	if utf8.RuneCountInString(contact) > 64 {
		return nil, errors.New("紧急联系人姓名不能超过 64 个字符")
	}
	if utf8.RuneCountInString(phone) > 32 {
		return nil, errors.New("紧急联系电话长度不能超过 32 个字符")
	}
	if phone != "" && !reEmergencyPhone.MatchString(phone) {
		return nil, errors.New("紧急联系电话格式无效，请输入 7-20 位数字或常见分隔符")
	}

	editorTitle := editor.Title
	editorHospital := ""
	editorDept := ""
	if editorRole == "patient" {
		editorTitle = "患者本人"
	} else {
		if editor.HospitalID > 0 {
			if hosp, hErr := repository.DefaultHospitalRepository.FindByID(editor.HospitalID); hErr == nil && hosp != nil {
				editorHospital = hosp.Name
			}
		}
		if editor.DepartmentID > 0 {
			if dept, dErr := repository.DefaultHospitalRepository.FindDepartmentByID(editor.DepartmentID); dErr == nil && dept != nil {
				editorDept = dept.Name
			}
		}
	}

	profile := &model.PatientEmergencyProfile{
		PatientID:           patient.ID,
		BloodType:           bloodType,
		Allergies:           allergies,
		ChronicDiseases:     chronic,
		EmergencyContact:    contact,
		EmergencyPhone:      phone,
		UpdatedByUserID:     editor.ID,
		UpdatedByName:       editor.RealName,
		UpdatedByRole:       editorRole,
		UpdatedByTitle:      editorTitle,
		UpdatedByHospital:   editorHospital,
		UpdatedByDepartment: editorDept,
	}
	if uErr := repository.DefaultEmergencyProfileRepository.Upsert(profile); uErr != nil {
		return nil, fmt.Errorf("保存急救健康档案失败: %w", uErr)
	}

	if clientIP == "" {
		clientIP = "UNKNOWN"
	}
	if userAgent == "" {
		userAgent = "Unknown"
	}
	reasonDesc := fmt.Sprintf("更新患者急救健康档案 (最新编辑人: %s/%s)", editor.RealName, editorTitle)
	if editorHospital != "" {
		reasonDesc = fmt.Sprintf("更新患者急救健康档案 (最新编辑人: %s · %s · %s)", editor.RealName, editorTitle, editorHospital)
	}
	DefaultAuditService.LogDetailed(AuditEntry{
		UserID:        editor.ID,
		OperationType: "UPDATE_EMERGENCY_PROFILE",
		TargetType:    "PATIENT",
		TargetID:      patient.UserNo,
		HospitalID:    editor.HospitalID,
		Result:        "SUCCESS",
		RiskLevel:     "LOW",
		RiskScore:     0,
		Source:        "WEB",
		Reason:        reasonDesc,
		IPAddress:     clientIP,
		UserAgent:     userAgent,
	})

	if editorRole == "doctor" {
		sse.Default.Publish(patient.ID, sse.NotifyEvent{
			Type:    "emergency_profile_updated",
			Title:   "急救健康档案已被医生更新",
			Message: fmt.Sprintf("%s（%s）已更新您的急救健康档案，请及时核对血型、过敏史及慢病信息", editor.RealName, editorHospital),
			Payload: map[string]interface{}{
				"patient_id":        patient.ID,
				"editor_user_id":    editor.ID,
				"editor_name":       editor.RealName,
				"editor_hospital":   editorHospital,
				"editor_department": editorDept,
			},
		})
	}

	return s.GetEnrichedPatientForCaller(patient.ID, editorUserID, editorRole)
}

// IsEmergencyProfilePermissionError 判定是否为 403 权限/状态拦截错误
func IsEmergencyProfilePermissionError(err error) bool {
	return errors.Is(err, ErrEmergencyProfileForbidden) ||
		errors.Is(err, errProfileDoctorRestricted) ||
		errors.Is(err, errProfileHospitalDisabled) ||
		errors.Is(err, errProfileTechForbidden) ||
		errors.Is(err, errProfileNoClinicalRelation)
}
