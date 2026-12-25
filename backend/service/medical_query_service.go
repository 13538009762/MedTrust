package service

import (
	"fmt"
	"medtrust-backend/model"
	"medtrust-backend/pkg/risk"
	"medtrust-backend/repository"
	"strconv"
	"strings"
	"time"
)

// MaxRecordPageSize 病历列表单页最大条数，防止客户端传 page_size=999999 拖垮库与响应体
const MaxRecordPageSize = 100

type recordRiskEvalCacheKey struct {
	patientID uint64
	isCross   bool
}

type recordListContext struct {
	currentUser               model.User
	currentUserID             uint64
	currentUserDeptName       string
	onlyCrossAccessed         bool
	keyword                   string
	now                       time.Time
	userMap                   map[uint64]model.User
	hospMap                   map[uint64]model.Hospital
	consentIdx                *DoctorConsentIndex
	docEmgRecordIDs           map[uint64]bool
	patientSingleAuthByRecord map[uint64]model.Authorization
	patientGlobalAuth         *model.Authorization
	riskEvalCache             map[recordRiskEvalCacheKey]risk.RiskEvaluation
}

func (q *MedicalQueryService) medical() *MedicalService {
	if q != nil && q.parent != nil {
		return q.parent
	}
	return DefaultMedicalService
}

func (s *MedicalService) GetRecords(patientID, doctorID, hospitalID, excludeHospitalID, currentUserID uint64, onlyCrossAccessed bool, keyword, dataType string, page, pageSize int) ([]model.MedicalRecord, error) {
	f := RecordQueryFilter{
		PatientID:         patientID,
		DoctorID:          doctorID,
		HospitalID:        hospitalID,
		ExcludeHospitalID: excludeHospitalID,
		CurrentUserID:     currentUserID,
		OnlyCrossAccessed: onlyCrossAccessed,
		Keyword:           keyword,
		DataType:          dataType,
		Page:              page,
		PageSize:          pageSize,
	}
	if s != nil && s.Query != nil {
		return s.Query.GetRecordsWithFilter(f)
	}
	return (&MedicalQueryService{parent: s}).GetRecordsWithFilter(f)
}

// GetRecordsWithFilter 使用 RecordQueryFilter 执行病历列表检索、ABAC 鉴权过滤与批量脱敏组装。
func (q *MedicalQueryService) GetRecordsWithFilter(f RecordQueryFilter) ([]model.MedicalRecord, error) {
	query, qErr := repository.DefaultMedicalRepository.NewRecordQuery()
	if qErr != nil {
		return nil, qErr
	}

	currentUser, currentUserDeptName := loadRecordQueryCaller(f.CurrentUserID)
	now := currentAccessEngineTime()

	var (
		docAuths           []model.Authorization
		preloadedPrivAuths []model.Authorization
		patientAuths       []model.Authorization
		docEmgRecordIDs    = make(map[uint64]bool)
		authRecordIDs      []uint64
		authPatientIDs     []uint64
		err                error
	)

	if f.CurrentUserID > 0 && currentUser.Role == "doctor" && f.OnlyCrossAccessed {
		docAuths, preloadedPrivAuths, docEmgRecordIDs, authRecordIDs, authPatientIDs, err = buildCrossAccessScope(currentUser, f.PatientID, now)
		if err != nil {
			return nil, err
		}
		if len(authRecordIDs) == 0 && len(authPatientIDs) == 0 {
			return []model.MedicalRecord{}, nil
		}
	} else if f.CurrentUserID > 0 && currentUser.Role == "patient" {
		patientAuths, _ = repository.DefaultAuthPolicyRepository.ListPatientAuthsAtTime(f.CurrentUserID, now, now)
	}

	keyword := strings.TrimSpace(f.Keyword)
	query = applyRecordQueryFilters(query, f, currentUser, keyword, authRecordIDs, authPatientIDs)

	needsPostFilter := (keyword != "" && f.CurrentUserID > 0 && currentUser.Role != "patient" && currentUser.Role != "supervisor") ||
		(f.OnlyCrossAccessed && currentUser.Role == "doctor")
	list, page, pageSize, err := executeRecordQuery(query, f.Page, f.PageSize, needsPostFilter)
	if err != nil {
		return nil, err
	}

	ctx, err := buildRecordListContext(list, currentUser, f.CurrentUserID, currentUserDeptName, f.OnlyCrossAccessed, keyword, now, docAuths, preloadedPrivAuths, patientAuths, docEmgRecordIDs)
	if err != nil {
		return nil, err
	}

	filtered := make([]model.MedicalRecord, 0, len(list))
	for i := range list {
		if keep := populateAndFilterRecord(&list[i], &ctx); keep {
			filtered = append(filtered, list[i])
		}
	}
	filtered = paginatePostFilteredRecords(filtered, page, pageSize, needsPostFilter)
	attachBatchInfectionAlerts(filtered)
	return filtered, nil
}

func currentAccessEngineTime() time.Time {
	if DefaultAccessEngine != nil {
		return DefaultAccessEngine.currentTime()
	}
	return time.Now()
}

func loadRecordQueryCaller(currentUserID uint64) (model.User, string) {
	var currentUser model.User
	var deptName string
	if currentUserID == 0 {
		return currentUser, deptName
	}
	if userPtr, _ := repository.DefaultUserRepository.FindByID(currentUserID); userPtr != nil {
		currentUser = *userPtr
	}
	if currentUser.DepartmentID > 0 {
		if deptPtr, deptErr := repository.DefaultUserRepository.FindDepartmentByID(currentUser.DepartmentID); deptErr == nil && deptPtr != nil {
			deptName = deptPtr.Name
		}
	}
	return currentUser, deptName
}

func buildCrossAccessScope(currentUser model.User, patientID uint64, now time.Time) ([]model.Authorization, []model.Authorization, map[uint64]bool, []uint64, []uint64, error) {
	var docAuths []model.Authorization
	var preloadedPrivAuths []model.Authorization
	docEmgRecordIDs := make(map[uint64]bool)
	var authRecordIDs []uint64
	var authPatientIDs []uint64

	rawDocAuths, _ := repository.DefaultAuthPolicyRepository.ListActiveAuthorizationsForDoctorAtTime(currentUser.ID, currentUser.HospitalID, patientID, now)
	for _, a := range rawDocAuths {
		if a.IsActiveAt(now) {
			docAuths = append(docAuths, a)
		}
	}
	docAuthRecIDs := make([]uint64, 0, len(docAuths))
	for _, a := range docAuths {
		if a.ScopeType == "SINGLE" && a.RecordID > 0 {
			docAuthRecIDs = append(docAuthRecIDs, a.RecordID)
		}
	}
	if len(docAuthRecIDs) > 0 {
		privAuths, privErr := repository.DefaultAuthPolicyRepository.ListPrivAuthsByRecordIDs(docAuthRecIDs, now)
		if privErr != nil {
			return nil, nil, nil, nil, nil, fmt.Errorf("查询患者隐私锁策略失败: %w", privErr)
		}
		preloadedPrivAuths = privAuths
	}

	preIdx := NewDoctorConsentIndex(docAuths, preloadedPrivAuths, currentUser.ID, currentUser.HospitalID, now)
	for _, a := range docAuths {
		if a.ScopeType == "SINGLE" && a.RecordID > 0 {
			if ok, _ := preIdx.Evaluate(a.PatientID, a.RecordID); ok {
				authRecordIDs = append(authRecordIDs, a.RecordID)
			}
		} else if a.ScopeType == "ALL" {
			authPatientIDs = append(authPatientIDs, a.PatientID)
		}
	}

	emgs, _ := repository.DefaultEmergencyRepository.ListRecentActiveEmgs(currentUser.ID, now.Add(-24*time.Hour))
	for _, e := range emgs {
		if isEmergencyEventStillFollowupValid(e, docAuths, preloadedPrivAuths, currentUser.ID, now) {
			docEmgRecordIDs[e.RecordID] = true
			authRecordIDs = append(authRecordIDs, e.RecordID)
		}
	}
	return docAuths, preloadedPrivAuths, docEmgRecordIDs, authRecordIDs, authPatientIDs, nil
}

func applyRecordQueryFilters(query *repository.RecordQuery, f RecordQueryFilter, currentUser model.User, keyword string, authRecordIDs, authPatientIDs []uint64) *repository.RecordQuery {
	if f.OnlyCrossAccessed && f.CurrentUserID > 0 && currentUser.Role == "doctor" {
		query = query.Where("hospital_id != ?", currentUser.HospitalID)
		if f.PatientID > 0 {
			query = query.Where("patient_id = ?", f.PatientID)
		}
		if len(authRecordIDs) > 0 && len(authPatientIDs) > 0 {
			query = query.Where("(id IN ? OR patient_id IN ?)", authRecordIDs, authPatientIDs)
		} else if len(authRecordIDs) > 0 {
			query = query.Where("id IN ?", authRecordIDs)
		} else {
			query = query.Where("patient_id IN ?", authPatientIDs)
		}
	} else if f.PatientID > 0 {
		query = query.Where("patient_id = ?", f.PatientID)
	}
	if f.DoctorID > 0 {
		query = query.Where("doctor_id = ?", f.DoctorID)
	}
	if f.HospitalID > 0 {
		query = query.Where("hospital_id = ?", f.HospitalID)
	}
	if f.ExcludeHospitalID > 0 {
		query = query.Where("hospital_id != ?", f.ExcludeHospitalID)
	}

	if f.DataType == "EXAM_ONLY" {
		query = query.Where("data_type IN ('REPORT', 'IMAGE') OR need_exam = 1 OR exam_items != '' OR exam_result != ''")
	} else if f.DataType != "" && f.DataType != "ALL" {
		query = query.Where("data_type = ?", f.DataType)
	}

	if keyword != "" {
		like := "%" + repository.EscapeLikePattern(keyword) + "%"
		if f.CurrentUserID > 0 && currentUser.Role == "supervisor" {
			// 监管员仅可按病历编号、患者姓名或完整手机号/身份证号检索，严禁对临床诊断明文做模糊盲注探测
			query = query.Where(
				"record_no LIKE ? OR patient_id IN (SELECT id FROM users WHERE real_name LIKE ? OR phone = ? OR id_card = ?)",
				like, like, keyword, keyword,
			)
		} else {
			query = query.Where(
				"record_no LIKE ? OR diagnosis LIKE ? OR symptoms LIKE ? OR exam_items LIKE ? OR exam_result LIKE ? OR patient_id IN (SELECT id FROM users WHERE real_name LIKE ? OR phone = ? OR id_card = ?)",
				like, like, like, like, like, like, keyword, keyword,
			)
		}
	}
	return query
}

func executeRecordQuery(query *repository.RecordQuery, page, pageSize int, needsPostFilter bool) ([]model.MedicalRecord, int, int, error) {
	var list []model.MedicalRecord
	db := query.Order("id desc")
	if pageSize > 0 {
		if pageSize > MaxRecordPageSize {
			pageSize = MaxRecordPageSize
		}
		if page < 1 {
			page = 1
		}
		if !needsPostFilter {
			db = db.Offset((page - 1) * pageSize).Limit(pageSize)
		} else {
			db = db.Limit(2000)
		}
	}
	if err := db.Find(&list); err != nil {
		return nil, page, pageSize, err
	}
	return list, page, pageSize, nil
}

func buildRecordListContext(
	list []model.MedicalRecord,
	currentUser model.User,
	currentUserID uint64,
	currentUserDeptName string,
	onlyCrossAccessed bool,
	keyword string,
	now time.Time,
	docAuths, preloadedPrivAuths, patientAuths []model.Authorization,
	docEmgRecordIDs map[uint64]bool,
) (recordListContext, error) {
	patIDMap := make(map[uint64]bool)
	docIDMap := make(map[uint64]bool)
	hospIDMap := make(map[uint64]bool)

	for _, r := range list {
		if r.PatientID > 0 {
			patIDMap[r.PatientID] = true
		}
		if r.DoctorID > 0 {
			docIDMap[r.DoctorID] = true
		}
		if r.HospitalID > 0 {
			hospIDMap[r.HospitalID] = true
		}
	}
	if currentUser.HospitalID > 0 {
		hospIDMap[currentUser.HospitalID] = true
	}
	for _, a := range patientAuths {
		if a.AuthTargetType == "DOCTOR" && a.AuthTargetID > 0 {
			docIDMap[a.AuthTargetID] = true
		} else if a.AuthTargetType == "HOSPITAL" && a.AuthTargetID > 0 {
			hospIDMap[a.AuthTargetID] = true
		}
	}

	userMap := loadRecordUsersMap(patIDMap, docIDMap)
	hospMap, err := loadRecordHospitalsMap(hospIDMap)
	if err != nil {
		return recordListContext{}, err
	}

	consentIdx, err := loadPageDoctorConsentIndex(currentUser, currentUserID, onlyCrossAccessed, patIDMap, docAuths, preloadedPrivAuths, docEmgRecordIDs, now)
	if err != nil {
		return recordListContext{}, err
	}

	singleAuthMap, globalAuth := buildPatientAuthLookup(patientAuths, now)
	return recordListContext{
		currentUser:               currentUser,
		currentUserID:             currentUserID,
		currentUserDeptName:       currentUserDeptName,
		onlyCrossAccessed:         onlyCrossAccessed,
		keyword:                   keyword,
		now:                       now,
		userMap:                   userMap,
		hospMap:                   hospMap,
		consentIdx:                consentIdx,
		docEmgRecordIDs:           docEmgRecordIDs,
		patientSingleAuthByRecord: singleAuthMap,
		patientGlobalAuth:         globalAuth,
		riskEvalCache:             make(map[recordRiskEvalCacheKey]risk.RiskEvaluation),
	}, nil
}

func loadRecordUsersMap(patIDMap, docIDMap map[uint64]bool) map[uint64]model.User {
	userMap := make(map[uint64]model.User)
	allUserIDs := make([]uint64, 0, len(patIDMap)+len(docIDMap))
	for id := range patIDMap {
		allUserIDs = append(allUserIDs, id)
	}
	for id := range docIDMap {
		if !patIDMap[id] {
			allUserIDs = append(allUserIDs, id)
		}
	}
	if len(allUserIDs) == 0 {
		return userMap
	}
	if users, err := repository.DefaultUserRepository.FindByIDs(allUserIDs); err == nil {
		for _, u := range users {
			userMap[u.ID] = u
		}
	}
	return userMap
}

func loadRecordHospitalsMap(hospIDMap map[uint64]bool) (map[uint64]model.Hospital, error) {
	hospMap := make(map[uint64]model.Hospital)
	allHospIDs := make([]uint64, 0, len(hospIDMap))
	for id := range hospIDMap {
		allHospIDs = append(allHospIDs, id)
	}
	if len(allHospIDs) == 0 {
		return hospMap, nil
	}
	hosps, hospErr := repository.DefaultUserRepository.FindHospitalsByIDs(allHospIDs)
	if hospErr != nil {
		return nil, fmt.Errorf("查询医疗机构状态失败: %w", hospErr)
	}
	for _, h := range hosps {
		hospMap[h.ID] = h
	}
	return hospMap, nil
}

func loadPageDoctorConsentIndex(
	currentUser model.User,
	currentUserID uint64,
	onlyCrossAccessed bool,
	patIDMap map[uint64]bool,
	docAuths, preloadedPrivAuths []model.Authorization,
	docEmgRecordIDs map[uint64]bool,
	now time.Time,
) (*DoctorConsentIndex, error) {
	if currentUserID == 0 || currentUser.Role != "doctor" || len(patIDMap) == 0 {
		return nil, nil
	}
	pagePatIDs := make([]uint64, 0, len(patIDMap))
	for id := range patIDMap {
		pagePatIDs = append(pagePatIDs, id)
	}
	pagePrivAuths, privErr := repository.DefaultAuthPolicyRepository.ListPrivAuthsByPatients(pagePatIDs, now)
	if privErr != nil {
		return nil, fmt.Errorf("查询本页患者隐私锁策略失败: %w", privErr)
	}
	allPrivAuths := make([]model.Authorization, 0, len(preloadedPrivAuths)+len(pagePrivAuths))
	allPrivAuths = append(allPrivAuths, preloadedPrivAuths...)
	allPrivAuths = append(allPrivAuths, pagePrivAuths...)
	if !onlyCrossAccessed {
		pageDocAuths, docAuthErr := repository.DefaultAuthPolicyRepository.ListActiveAuthorizationsForDoctorByPatients(currentUserID, currentUser.HospitalID, pagePatIDs, now)
		if docAuthErr != nil {
			return nil, fmt.Errorf("查询本页患者授权策略失败: %w", docAuthErr)
		}
		docAuths = pageDocAuths
		emgs, _ := repository.DefaultEmergencyRepository.ListRecentActiveEmgs(currentUserID, now.Add(-24*time.Hour))
		for _, e := range emgs {
			if isEmergencyEventStillFollowupValid(e, docAuths, allPrivAuths, currentUserID, now) {
				docEmgRecordIDs[e.RecordID] = true
			}
		}
	}
	return NewDoctorConsentIndex(docAuths, allPrivAuths, currentUserID, currentUser.HospitalID, now), nil
}

func buildPatientAuthLookup(patientAuths []model.Authorization, now time.Time) (map[uint64]model.Authorization, *model.Authorization) {
	singleMap := make(map[uint64]model.Authorization)
	var globalAuth *model.Authorization
	for _, a := range patientAuths {
		if !a.IsActiveAt(now) {
			continue
		}
		if a.ScopeType == "SINGLE" && a.RecordID > 0 {
			if _, exists := singleMap[a.RecordID]; !exists {
				singleMap[a.RecordID] = a
			}
		} else if a.ScopeType == "ALL" && globalAuth == nil {
			copyA := a
			globalAuth = &copyA
		}
	}
	return singleMap, globalAuth
}

func populateAndFilterRecord(rec *model.MedicalRecord, ctx *recordListContext) bool {
	if pat, ok := ctx.userMap[rec.PatientID]; ok {
		rec.PatientName = pat.RealName
		rec.PatientIDCard = pat.IDCard
		rec.PatientPhone = pat.Phone
	}
	rawPatPhone := rec.PatientPhone
	rawPatIDCard := rec.PatientIDCard
	if doc, ok := ctx.userMap[rec.DoctorID]; ok {
		rec.DoctorName = doc.RealName
	}
	if hosp, ok := ctx.hospMap[rec.HospitalID]; ok {
		rec.HospitalName = hosp.Name
	}

	evaluateRecordAccess(rec, ctx)

	// 防范关键字布尔盲注探测预言机 (V-03)
	if ctx.keyword != "" && ctx.currentUserID > 0 && !rec.HasAccess {
		if !matchesPublicMetaKeyword(rec, ctx.keyword, rawPatPhone, rawPatIDCard) {
			return false
		}
	}

	applyRecordIntegritySummary(rec)
	maskRecordPII(rec)

	if ctx.currentUserID > 0 && !rec.HasAccess {
		if ctx.onlyCrossAccessed && ctx.currentUser.Role == "doctor" {
			return false
		}
		maskUnauthorizedRecord(rec)
	}
	rec.InfectionAlert = nil
	return true
}

func evaluateRecordAccess(rec *model.MedicalRecord, ctx *recordListContext) {
	if ctx.currentUserID == 0 {
		rec.HasAccess = true
		return
	}
	if rec.PatientID == ctx.currentUserID || (ctx.currentUser.Role == "patient" && rec.PatientID == ctx.currentUser.ID) {
		rec.HasAccess = true
		rec.AccessType = "PATIENT_OWNER"
		var singleAuth *model.Authorization
		if sa, ok := ctx.patientSingleAuthByRecord[rec.ID]; ok {
			copyA := sa
			singleAuth = &copyA
		}
		applyPatientSharingSummary(
			rec,
			singleAuth,
			ctx.patientGlobalAuth,
			func(id uint64) string { return ctx.hospMap[id].Name },
			func(id uint64) string { return ctx.userMap[id].RealName },
		)
		return
	}
	if ctx.currentUser.Role == "doctor" {
		evaluateDoctorRecordAccess(rec, ctx)
		return
	}
	rec.HasAccess = false
	rec.AccessType = "UNAUTHORIZED"
}

func evaluateDoctorRecordAccess(rec *model.MedicalRecord, ctx *recordListContext) {
	u := ctx.currentUser
	docHosp, docHospOK := ctx.hospMap[u.HospitalID]
	docHospDisabled := u.HospitalID > 0 && (!docHospOK || docHosp.Status == 0)
	recHosp, recHospOK := ctx.hospMap[rec.HospitalID]
	recHospDisabled := rec.HospitalID > 0 && (!recHospOK || recHosp.Status == 0)

	if u.Status == "DISABLED" || IsTechAccount(u) || docHospDisabled || recHospDisabled {
		rec.HasAccess = false
		rec.AccessType = "UNAUTHORIZED"
		return
	}
	if rec.DoctorID == ctx.currentUserID {
		rec.HasAccess = true
		rec.AccessType = "OWNER"
		return
	}

	if rec.HospitalID == u.HospitalID {
		assignSameHospitalDoctorAccess(rec, ctx)
	} else {
		assignCrossHospitalDoctorAccess(rec, ctx)
	}
	applyDynamicRiskGate(rec, ctx)
}

func assignSameHospitalDoctorAccess(rec *model.MedicalRecord, ctx *recordListContext) {
	u := ctx.currentUser
	hasPriv := ctx.consentIdx.HasPrivateLock(rec.ID)
	hasAuth, isAllDocAuth := ctx.consentIdx.Evaluate(rec.PatientID, rec.ID)
	isSameDept := IsSameDepartmentCollab(u, ctx.currentUserDeptName, *rec)
	isSenior := u.Title == "主任医师" || u.Title == "副主任医师"

	if u.Status != "RESTRICTED" && ctx.docEmgRecordIDs[rec.ID] {
		rec.HasAccess = true
		rec.AccessType = "BREAK_GLASS"
	} else if !hasPriv && (isSameDept || isSenior) {
		rec.HasAccess = true
		rec.AccessType = "HOSPITAL"
	} else if hasAuth {
		rec.HasAccess = true
		rec.AccessType = authorizedAccessType(isAllDocAuth)
	} else {
		rec.HasAccess = false
		rec.AccessType = "UNAUTHORIZED"
	}
}

func assignCrossHospitalDoctorAccess(rec *model.MedicalRecord, ctx *recordListContext) {
	if ctx.currentUser.Status == "RESTRICTED" {
		rec.HasAccess = false
		rec.AccessType = "UNAUTHORIZED"
		return
	}
	hasAuth, isAllDocAuth := ctx.consentIdx.Evaluate(rec.PatientID, rec.ID)
	if ctx.docEmgRecordIDs[rec.ID] {
		rec.HasAccess = true
		rec.AccessType = "BREAK_GLASS"
	} else if hasAuth {
		rec.HasAccess = true
		rec.AccessType = authorizedAccessType(isAllDocAuth)
	} else {
		rec.HasAccess = false
		rec.AccessType = "UNAUTHORIZED"
	}
}

func authorizedAccessType(isAllDocAuth bool) string {
	if isAllDocAuth {
		return "ALL_DOCTORS"
	}
	return "AUTHORIZED"
}

func applyDynamicRiskGate(rec *model.MedicalRecord, ctx *recordListContext) {
	if !rec.HasAccess || rec.DoctorID == ctx.currentUserID {
		return
	}
	if DefaultAccessEngine == nil || DefaultAccessEngine.GetRiskEngine() == nil {
		return
	}
	isCross := rec.HospitalID != ctx.currentUser.HospitalID
	cacheKey := recordRiskEvalCacheKey{patientID: rec.PatientID, isCross: isCross}
	eval, cached := ctx.riskEvalCache[cacheKey]
	if !cached {
		eval = DefaultAccessEngine.GetRiskEngine().Evaluate(ctx.currentUser.ID, rec.PatientID, isCross, true, false)
		ctx.riskEvalCache[cacheKey] = eval
	}
	if eval.Level == "HIGH" {
		rec.HasAccess = false
		rec.AccessType = "UNAUTHORIZED"
	} else if eval.Level == "MEDIUM" && rec.AccessType != "BREAK_GLASS" {
		recentConfirm := ctx.consentIdx != nil && ctx.consentIdx.HasRecentExplicitDoctorConfirm(rec.PatientID, rec.ID, ctx.now)
		sameHospCollabS1 := !isCross && rec.AccessType == "HOSPITAL" && isOnlyRestrictedStatusMedium(eval)
		if !sameHospCollabS1 && !(canWaiveMediumWithExplicitConfirm(eval, isCross, ctx.currentUser.Status) && recentConfirm) {
			rec.HasAccess = false
			rec.AccessType = "PENDING_CONFIRM"
		}
	}
}

func matchesPublicMetaKeyword(rec *model.MedicalRecord, keyword, rawPatPhone, rawPatIDCard string) bool {
	kwLower := strings.ToLower(keyword)
	return strings.Contains(strings.ToLower(rec.RecordNo), kwLower) ||
		strings.Contains(strings.ToLower(rec.PatientName), kwLower) ||
		(rawPatPhone != "" && rawPatPhone == keyword) ||
		(rawPatIDCard != "" && rawPatIDCard == keyword)
}

func applyRecordIntegritySummary(r *model.MedicalRecord) {
	// WP-12: 列表端点采用 O(1) 轻量状态推导，避免 O(N) Fabric+IPFS 同步核验
	if r.FabricTxID == "" && (r.Status == "WAITING_EXAM" || r.Status == "PROCESSING_EXAM" || r.Status == "EXAM_COMPLETED" || r.Status == "INITIAL_DIAGNOSIS") {
		r.Verified = false
		r.IsTampered = false
		r.ChainHash = ""
		r.TamperReason = ""
	} else if r.FabricTxID == "" {
		r.Verified = false
		r.IsTampered = false
		r.ChainHash = ""
		r.TamperReason = "【区块链存证提示】该病历尚未在区块链分布式账本形成存证锚定"
	} else if r.IntegrityStatus == "TAMPERED" {
		r.Verified = false
		r.IsTampered = true
		r.TamperReason = "【区块链安全告警】该病历最近一次单记录核验检测到篡改请点击单条核验重新验真"
	} else {
		r.Verified = r.FabricTxID != "" && r.IntegrityStatus != "TAMPERED"
		r.IsTampered = false
		r.TamperReason = ""
	}
}

func maskRecordPII(r *model.MedicalRecord) {
	// WP-08: 列表端点无条件统一脱敏患者身份证与手机号
	if len(r.PatientPhone) >= 7 {
		r.PatientPhone = r.PatientPhone[:3] + "****" + r.PatientPhone[7:]
	} else if r.PatientPhone != "" {
		r.PatientPhone = "***"
	}
	if len(r.PatientIDCard) >= 14 {
		r.PatientIDCard = r.PatientIDCard[:6] + "********" + r.PatientIDCard[14:]
	} else if r.PatientIDCard != "" {
		r.PatientIDCard = "******************"
	}
}

func maskUnauthorizedRecord(r *model.MedicalRecord) {
	// DOC-14: 未授权病历清空 ExamItems / ExamResult / OnsetTime / Duration，保留 NeedExam
	r.Diagnosis = "【受控访问限制·未授权掩码】"
	r.Symptoms = "【未取得患者授权】"
	r.Etiology = "【未取得患者授权】"
	r.TreatmentPlan = "【未取得患者授权】"
	r.ChiefComplaint = "【未取得患者授权】"
	r.PresentIllness = "【未取得患者授权】"
	r.InitialDiagnosis = "【未取得患者授权】"
	r.DiagnosticBasis = "【未取得患者授权】"
	r.ExamItems = ""
	r.ExamReason = "【未取得患者授权】"
	r.ExamResult = ""
	r.OnsetTime = ""
	r.Duration = ""
	r.VitalSigns = "【受控屏蔽】"
	r.Files = nil
}

func paginatePostFilteredRecords(list []model.MedicalRecord, page, pageSize int, needsPostFilter bool) []model.MedicalRecord {
	if pageSize <= 0 || !needsPostFilter {
		return list
	}
	start := (page - 1) * pageSize
	if start >= len(list) {
		return []model.MedicalRecord{}
	}
	end := start + pageSize
	if end > len(list) {
		end = len(list)
	}
	return list[start:end]
}

func attachBatchInfectionAlerts(list []model.MedicalRecord) {
	authRecordIDsByPatient := make(map[uint64]map[uint64]bool)
	for i := range list {
		if list[i].HasAccess && list[i].PatientID > 0 {
			if authRecordIDsByPatient[list[i].PatientID] == nil {
				authRecordIDsByPatient[list[i].PatientID] = make(map[uint64]bool)
			}
			authRecordIDsByPatient[list[i].PatientID][list[i].ID] = true
		}
	}
	if len(authRecordIDsByPatient) == 0 {
		return
	}
	alertCache := GetInfectionService().AnalyzePatientsRisksBatchWithScope(authRecordIDsByPatient)
	for i := range list {
		if list[i].HasAccess {
			if alert, ok := alertCache[list[i].PatientID]; ok {
				list[i].InfectionAlert = alert
			}
		}
	}
}

func applyPatientSharingSummary(
	rec *model.MedicalRecord,
	singleAuth, globalAuth *model.Authorization,
	resolveHospName func(uint64) string,
	resolveDocName func(uint64) string,
) {
	chosen := singleAuth
	isSingle := true
	if chosen == nil {
		chosen = globalAuth
		isSingle = false
	}

	scope := "PRIVATE"
	summary := "院内默认受控（本院同科/会诊可见，跨院需授权）"
	var activeID uint64
	targetType := "PRIVATE"
	var targetID uint64
	targetName := ""

	if chosen != nil {
		activeID = chosen.ID
		scope = chosen.AuthTargetType
		targetType = chosen.AuthTargetType
		targetID = chosen.AuthTargetID

		switch chosen.AuthTargetType {
		case "ALL_DOCTORS":
			targetName = "全体医生"
			if isSingle {
				summary = "全体医生可见 (本单公开)"
			} else {
				summary = "全体医生可见 (全网公开)"
			}
		case "HOSPITAL":
			if name := resolveHospName(chosen.AuthTargetID); name != "" {
				targetName = name
				if isSingle {
					summary = fmt.Sprintf("仅限【%s】全体医生", name)
				} else {
					summary = fmt.Sprintf("仅限【%s】全体医生 (全局)", name)
				}
			} else {
				summary = fmt.Sprintf("仅限医院 (ID:%d) 全体医生", chosen.AuthTargetID)
			}
		case "DOCTOR":
			if name := resolveDocName(chosen.AuthTargetID); name != "" {
				docName := name
				if !strings.HasSuffix(docName, "医生") && !strings.HasSuffix(docName, "医师") {
					docName += " 医生"
				}
				targetName = docName
				if isSingle {
					summary = fmt.Sprintf("仅限【%s】专属调阅", docName)
				} else {
					summary = fmt.Sprintf("仅限【%s】专属调阅 (全局)", docName)
				}
			} else {
				summary = fmt.Sprintf("仅限医生 (ID:%d) 调阅", chosen.AuthTargetID)
			}
		case "PRIVATE":
			scope = "PRIVATE"
			targetType = "PRIVATE"
			summary = "私密锁定（仅本人与经治医生）"
		}
	}

	rec.SharingScope = scope
	rec.SharingSummary = summary
	rec.ActiveAuthID = activeID
	rec.ActiveAuthTargetType = targetType
	rec.ActiveAuthTargetID = targetID
	rec.ActiveAuthTargetName = targetName
}

// isEmergencyEventStillFollowupValid PAT-04: 校验列表中 24h 破窗随访是否仍同时满足存在活跃 AUTH_EMG* 且无更新的 SINGLE PRIVATE 锁
func isEmergencyEventStillFollowupValid(emg model.EmergencyAccessEvent, docAuths []model.Authorization, privAuths []model.Authorization, doctorID uint64, now time.Time) bool {
	hasActiveEmgAuth := false
	for _, a := range docAuths {
		if !a.IsActiveAt(now) {
			continue
		}
		if strings.HasPrefix(a.AuthNo, "AUTH_EMG") &&
			a.AuthTargetType == "DOCTOR" &&
			a.AuthTargetID == doctorID &&
			a.PatientID == emg.PatientID &&
			a.RecordID == emg.RecordID {
			hasActiveEmgAuth = true
			break
		}
	}
	if !hasActiveEmgAuth {
		return false
	}
	for _, p := range privAuths {
		if !p.IsActiveAt(now) {
			continue
		}
		if p.ScopeType == "SINGLE" && p.PatientID == emg.PatientID && p.RecordID == emg.RecordID && p.AuthTargetType == "PRIVATE" {
			if p.CreatedAt.After(emg.CreatedAt) {
				return false
			}
		}
	}
	return true
}

// EnrichRecordSharingForPatient 为单份病历详情回填患者自主共享控制 6 个字段（PAT-05）
func (s *MedicalService) EnrichRecordSharingForPatient(rec *model.MedicalRecord, patientID uint64) {
	if s != nil && s.Query != nil {
		s.Query.EnrichRecordSharingForPatient(rec, patientID)
		return
	}
	(&MedicalQueryService{parent: s}).EnrichRecordSharingForPatient(rec, patientID)
}

func (q *MedicalQueryService) EnrichRecordSharingForPatient(rec *model.MedicalRecord, patientID uint64) {
	if rec == nil || patientID == 0 || rec.PatientID != patientID {
		return
	}
	now := currentAccessEngineTime()
	patientAuths, _ := repository.DefaultAuthPolicyRepository.ListPatientAuthsAtTime(patientID, now, now)
	var singleAuth *model.Authorization
	var globalAuth *model.Authorization
	for i := range patientAuths {
		a := patientAuths[i]
		if !a.IsActiveAt(now) {
			continue
		}
		if a.ScopeType == "SINGLE" && a.RecordID == rec.ID {
			if singleAuth == nil || IsAuthorizationNewerThan(a, *singleAuth) {
				copyA := a
				singleAuth = &copyA
			}
		} else if a.ScopeType == "ALL" {
			if globalAuth == nil || IsAuthorizationNewerThan(a, *globalAuth) {
				copyA := a
				globalAuth = &copyA
			}
		}
	}
	applyPatientSharingSummary(
		rec,
		singleAuth,
		globalAuth,
		func(id uint64) string {
			if hosp, err := repository.DefaultUserRepository.FindHospitalByIDFull(id); err == nil && hosp != nil {
				return hosp.Name
			}
			return ""
		},
		func(id uint64) string {
			if doc, err := repository.DefaultUserRepository.FindByID(id); err == nil && doc != nil {
				return doc.RealName
			}
			return ""
		},
	)
}

func (s *MedicalService) GetRecordByID(id uint64) (*model.MedicalRecord, error) {
	return s.GetRecordByIDForCaller(id, 0, "")
}

// GetRecordByIDForCaller 兼容门面：委托至 MedicalQueryService.GetRecordByIDForCaller。
func (s *MedicalService) GetRecordByIDForCaller(id, callerUserID uint64, callerRole string) (*model.MedicalRecord, error) {
	if s != nil && s.Query != nil {
		return s.Query.GetRecordByIDForCaller(id, callerUserID, callerRole)
	}
	return (&MedicalQueryService{parent: s}).GetRecordByIDForCaller(id, callerUserID, callerRole)
}

func (q *MedicalQueryService) GetRecordByIDForCaller(id, callerUserID uint64, callerRole string) (*model.MedicalRecord, error) {
	recPtr, recErr := repository.DefaultMedicalRepository.FindRecordByID(id)
	if recErr != nil {
		return nil, recErr
	}
	rec := *recPtr

	if patPtr, patErr := repository.DefaultUserRepository.FindByID(rec.PatientID); patErr == nil && patPtr != nil {
		rec.PatientName = patPtr.RealName
		rec.PatientIDCard = patPtr.IDCard
		rec.PatientPhone = patPtr.Phone
	}
	if docPtr, docErr := repository.DefaultUserRepository.FindByID(rec.DoctorID); docErr == nil && docPtr != nil {
		rec.DoctorName = docPtr.RealName
	}
	if hospPtr, hospErr := repository.DefaultUserRepository.FindHospitalByIDFull(rec.HospitalID); hospErr == nil && hospPtr != nil {
		rec.HospitalName = hospPtr.Name
	}
	q.medical().VerifyRecord(&rec)
	if rec.IsTampered {
		_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(rec.ID, "TAMPERED")
		rec.IntegrityStatus = "TAMPERED"
	} else if rec.Verified && rec.IntegrityStatus != "VERIFIED" {
		_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(rec.ID, "VERIFIED")
		rec.IntegrityStatus = "VERIFIED"
	}

	attachDetailInfectionAlert(&rec, callerUserID, callerRole, q)
	return &rec, nil
}

func attachDetailInfectionAlert(rec *model.MedicalRecord, callerUserID uint64, callerRole string, q *MedicalQueryService) {
	switch callerRole {
	case "admin", "supervisor", "technician":
		rec.InfectionAlert = nil
	case "patient":
		if rec.PatientID > 0 && callerUserID == rec.PatientID {
			if alert, err := GetInfectionService().AnalyzePatientRisks(rec.PatientID); err == nil && alert != nil && alert.HasRisk {
				rec.InfectionAlert = alert
			}
		}
	case "doctor":
		if rec.PatientID > 0 && callerUserID > 0 {
			authSet, authErr := q.GetAuthorizedRecordIDsForDoctor(rec.PatientID, callerUserID)
			if authErr != nil {
				authSet = make(map[uint64]bool)
			}
			authSet[rec.ID] = true
			if alert, err := GetInfectionService().AnalyzePatientRisksWithScope(rec.PatientID, authSet); err == nil && alert != nil && alert.HasRisk {
				rec.InfectionAlert = alert
			}
		} else if alert, err := GetInfectionService().AnalyzeRecordRisks(rec.ID); err == nil && alert != nil && alert.HasRisk {
			rec.InfectionAlert = alert
		}
	default:
		if alert, err := GetInfectionService().AnalyzeRecordRisks(rec.ID); err == nil && alert != nil && alert.HasRisk {
			rec.InfectionAlert = alert
		}
	}
}

// GetAuthorizedRecordIDsForDoctor 兼容门面：委托至 MedicalQueryService.GetAuthorizedRecordIDsForDoctor。
func (s *MedicalService) GetAuthorizedRecordIDsForDoctor(patientID, doctorID uint64) (map[uint64]bool, error) {
	if s != nil && s.Query != nil {
		return s.Query.GetAuthorizedRecordIDsForDoctor(patientID, doctorID)
	}
	return (&MedicalQueryService{parent: s}).GetAuthorizedRecordIDsForDoctor(patientID, doctorID)
}

func (q *MedicalQueryService) GetAuthorizedRecordIDsForDoctor(patientID, doctorID uint64) (map[uint64]bool, error) {
	authSet := make(map[uint64]bool)
	if patientID == 0 || doctorID == 0 {
		return authSet, nil
	}

	docPtr, err := repository.DefaultUserRepository.FindByID(doctorID)
	if err != nil {
		return nil, fmt.Errorf("查询医生信息失败: %w", err)
	}
	if docPtr == nil || docPtr.Role != "doctor" || docPtr.Status == "DISABLED" || IsTechAccount(*docPtr) {
		return authSet, nil
	}
	doc := *docPtr

	var docDeptName string
	if doc.DepartmentID > 0 {
		if deptPtr, deptErr := repository.DefaultUserRepository.FindDepartmentByID(doc.DepartmentID); deptErr == nil && deptPtr != nil {
			docDeptName = deptPtr.Name
		}
	}

	records, err := repository.DefaultMedicalRepository.FindRecordsByPatient(patientID)
	if err != nil {
		return nil, fmt.Errorf("查询患者病历列表失败: %w", err)
	}
	if len(records) == 0 {
		return authSet, nil
	}

	now := currentAccessEngineTime()
	hospIDSet := make(map[uint64]bool)
	if doc.HospitalID > 0 {
		hospIDSet[doc.HospitalID] = true
	}
	for _, r := range records {
		if r.HospitalID > 0 {
			hospIDSet[r.HospitalID] = true
		}
	}
	hospMap, err := loadRecordHospitalsMap(hospIDSet)
	if err != nil {
		return nil, err
	}
	if doc.HospitalID > 0 {
		if h, ok := hospMap[doc.HospitalID]; !ok || h.Status == 0 {
			return authSet, nil
		}
	}

	patIDs := []uint64{patientID}
	docAuths, docAuthErr := repository.DefaultAuthPolicyRepository.ListActiveAuthorizationsForDoctorByPatients(doctorID, doc.HospitalID, patIDs, now)
	if docAuthErr != nil {
		return nil, fmt.Errorf("查询患者授权策略失败: %w", docAuthErr)
	}
	privAuths, privErr := repository.DefaultAuthPolicyRepository.ListPrivAuthsByPatients(patIDs, now)
	if privErr != nil {
		return nil, fmt.Errorf("查询患者隐私锁策略失败: %w", privErr)
	}
	emgs, _ := repository.DefaultEmergencyRepository.ListRecentActiveEmgs(doctorID, now.Add(-24*time.Hour))
	docEmgRecordIDs := make(map[uint64]bool)
	for _, e := range emgs {
		if isEmergencyEventStillFollowupValid(e, docAuths, privAuths, doctorID, now) {
			docEmgRecordIDs[e.RecordID] = true
		}
	}
	consentIdx := NewDoctorConsentIndex(docAuths, privAuths, doctorID, doc.HospitalID, now)
	riskCache := make(map[bool]risk.RiskEvaluation, 2)

	for _, rec := range records {
		if rec.HospitalID > 0 {
			if h, ok := hospMap[rec.HospitalID]; !ok || h.Status == 0 {
				continue
			}
		}
		if hasDoctorRecordAccess(doc, docDeptName, rec, consentIdx, docEmgRecordIDs, riskCache, now) {
			authSet[rec.ID] = true
		}
	}
	return authSet, nil
}

func hasDoctorRecordAccess(
	doc model.User,
	docDeptName string,
	rec model.MedicalRecord,
	consentIdx *DoctorConsentIndex,
	docEmgRecordIDs map[uint64]bool,
	riskCache map[bool]risk.RiskEvaluation,
	now time.Time,
) bool {
	hasAccess := false
	accessType := "UNAUTHORIZED"
	isSenior := doc.Title == "主任医师" || doc.Title == "副主任医师"

	if rec.DoctorID == doc.ID {
		return true
	}
	if rec.HospitalID == doc.HospitalID {
		hasPriv := consentIdx.HasPrivateLock(rec.ID)
		hasAuth, isAllDocAuth := consentIdx.Evaluate(rec.PatientID, rec.ID)
		isSameDept := IsSameDepartmentCollab(doc, docDeptName, rec)
		if doc.Status != "RESTRICTED" && docEmgRecordIDs[rec.ID] {
			hasAccess, accessType = true, "BREAK_GLASS"
		} else if !hasPriv && (isSameDept || isSenior) {
			hasAccess, accessType = true, "HOSPITAL"
		} else if hasAuth {
			hasAccess, accessType = true, authorizedAccessType(isAllDocAuth)
		}
	} else if doc.Status != "RESTRICTED" {
		hasAuth, isAllDocAuth := consentIdx.Evaluate(rec.PatientID, rec.ID)
		if docEmgRecordIDs[rec.ID] {
			hasAccess, accessType = true, "BREAK_GLASS"
		} else if hasAuth {
			hasAccess, accessType = true, authorizedAccessType(isAllDocAuth)
		}
	}

	if hasAccess && DefaultAccessEngine != nil && DefaultAccessEngine.GetRiskEngine() != nil {
		isCross := rec.HospitalID != doc.HospitalID
		eval, cached := riskCache[isCross]
		if !cached {
			eval = DefaultAccessEngine.GetRiskEngine().Evaluate(doc.ID, rec.PatientID, isCross, true, false)
			riskCache[isCross] = eval
		}
		if eval.Level == "HIGH" {
			return false
		}
		if eval.Level == "MEDIUM" && accessType != "BREAK_GLASS" {
			recentConfirm := consentIdx.HasRecentExplicitDoctorConfirm(rec.PatientID, rec.ID, now)
			sameHospCollabS1 := !isCross && accessType == "HOSPITAL" && isOnlyRestrictedStatusMedium(eval)
			if !sameHospCollabS1 && !(canWaiveMediumWithExplicitConfirm(eval, isCross, doc.Status) && recentConfirm) {
				return false
			}
		}
	}
	return hasAccess
}

// EnrichPatientEmergencyProfile 为患者补充急救生命体征、血型、过敏史、紧急联系人、最新编辑人等抢救关键信息
func (s *MedicalService) EnrichPatientEmergencyProfile(user *model.User) {
	if s != nil && s.Query != nil {
		s.Query.EnrichPatientEmergencyProfile(user)
		return
	}
	(&MedicalQueryService{parent: s}).EnrichPatientEmergencyProfile(user)
}

func (q *MedicalQueryService) EnrichPatientEmergencyProfile(user *model.User) {
	if user == nil || user.Role != "patient" {
		return
	}
	enrichPatientIdentityProfile(user)
	profile, pErr := repository.DefaultEmergencyProfileRepository.FindByPatientID(user.ID)
	if pErr != nil {
		profile = nil
	}
	latestVitals := ""
	if recPtr, lrErr := repository.DefaultMedicalRepository.FindLatestByPatient(user.ID); lrErr == nil && recPtr != nil {
		latestVitals = recPtr.VitalSigns
	}
	ApplyEmergencyProfileToUser(user, profile, latestVitals, nil, nil, true)
}

func (s *MedicalService) enrichPatientIdentityProfile(user *model.User) {
	enrichPatientIdentityProfile(user)
}

func enrichPatientIdentityProfile(user *model.User) {
	if len(user.IDCard) != 18 {
		user.Gender = ""
		user.Age = 0
		return
	}
	user.Age = 0
	user.Gender = ""
	now := time.Now()
	if birthYear, errY := strconv.Atoi(user.IDCard[6:10]); errY == nil && birthYear > 1900 {
		age := now.Year() - birthYear
		birthMonth, errM := strconv.Atoi(user.IDCard[10:12])
		birthDay, errD := strconv.Atoi(user.IDCard[12:14])
		if errM == nil && errD == nil && birthMonth >= 1 && birthMonth <= 12 && birthDay >= 1 && birthDay <= 31 {
			if int(now.Month()) < birthMonth || (int(now.Month()) == birthMonth && now.Day() < birthDay) {
				age--
			}
		}
		if age >= 0 && age <= 150 {
			user.Age = age
		}
	}
	if genderChar := user.IDCard[16]; genderChar >= '0' && genderChar <= '9' {
		if (genderChar-'0')%2 == 1 {
			user.Gender = "男"
		} else {
			user.Gender = "女"
		}
	}
}

// EnrichPatientEmergencyProfileWithVitals WP-13: 基于预加载的最新生命体征映射的零 SQL 画像增强版本
func (s *MedicalService) EnrichPatientEmergencyProfileWithVitals(user *model.User, latestVitalSigns string) {
	if user == nil || user.Role != "patient" {
		return
	}
	enrichPatientIdentityProfile(user)
	ApplyEmergencyProfileToUser(user, nil, latestVitalSigns, nil, nil, true)
}

// ListPatients 医生或系统查询患者列表（向后兼容旧签名）
func (s *MedicalService) ListPatients(keyword string) ([]model.User, error) {
	return s.ListPatientsForCaller(keyword, 0, "")
}

// ListPatientsForCaller 兼容门面：委托至 MedicalQueryService.ListPatientsForCaller。
func (s *MedicalService) ListPatientsForCaller(keyword string, callerUserID uint64, callerRole string) ([]model.User, error) {
	if s != nil && s.Query != nil {
		return s.Query.ListPatientsForCaller(keyword, callerUserID, callerRole)
	}
	return (&MedicalQueryService{parent: s}).ListPatientsForCaller(keyword, callerUserID, callerRole)
}

func (q *MedicalQueryService) ListPatientsForCaller(keyword string, callerUserID uint64, callerRole string) ([]model.User, error) {
	users, usrErr := repository.DefaultUserRepository.ListPatients(keyword)
	if usrErr != nil {
		return nil, usrErr
	}
	patientIDs := make([]uint64, 0, len(users))
	for i := range users {
		patientIDs = append(patientIDs, users[i].ID)
	}

	includeClinical := callerRole != "supervisor" && callerRole != "admin" && callerRole != "technician"
	var profileMap map[uint64]model.PatientEmergencyProfile
	var latestVitalsMap map[uint64]string
	var authRecsMap map[uint64][]model.MedicalRecord
	if includeClinical && len(patientIDs) > 0 {
		profileMap, _ = repository.DefaultEmergencyProfileRepository.FindByPatientIDs(patientIDs)
		latestVitalsMap, authRecsMap = collectAuthorizedClinicalSummary(patientIDs, callerUserID, callerRole)
	}

	for i := range users {
		enrichPatientIdentityProfile(&users[i])
		var profilePtr *model.PatientEmergencyProfile
		existingChronic := ""
		if p, ok := profileMap[users[i].ID]; ok {
			pCopy := p
			profilePtr = &pCopy
			existingChronic = pCopy.ChronicDiseases
		}
		var derivedChronics []string
		var derivedAllergyClues []string
		if includeClinical {
			authRecs := authRecsMap[users[i].ID]
			derivedChronics = ExtractDerivedChronicDiseases(authRecs, existingChronic)
			derivedAllergyClues = ExtractDerivedAllergyClues(authRecs)
		}
		ApplyEmergencyProfileToUser(
			&users[i],
			profilePtr,
			latestVitalsMap[users[i].ID],
			derivedChronics,
			derivedAllergyClues,
			includeClinical,
		)
		users[i].InfectionAlert = nil
	}
	return users, nil
}
