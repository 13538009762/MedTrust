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

func (s *MedicalService) GetRecords(patientID, doctorID, hospitalID, excludeHospitalID, currentUserID uint64, onlyCrossAccessed bool, keyword, dataType string, page, pageSize int) ([]model.MedicalRecord, error) {
	query, qErr := repository.DefaultMedicalRepository.NewRecordQuery()
	if qErr != nil {
		return nil, qErr
	}

	var currentUser model.User
	var currentUserDeptName string
	if currentUserID > 0 {
		userPtr, _ := repository.DefaultUserRepository.FindByID(currentUserID)
		if userPtr != nil {
			currentUser = *userPtr
		}
		if currentUser.DepartmentID > 0 {
			deptPtr, deptErr := repository.DefaultUserRepository.FindDepartmentByID(currentUser.DepartmentID)
			if deptErr == nil && deptPtr != nil {
				currentUserDeptName = deptPtr.Name
			}
		}
	}

	// 预加载当前医生的活跃授权与破窗记录 (仅当需要跨院预筛选时提前查库；常规分页查询在取完本页后按 patient_id IN (?) SQL 下推)
	now := time.Now()
	if DefaultAccessEngine != nil {
		now = DefaultAccessEngine.currentTime()
	}
	var docAuths []model.Authorization
	var preloadedPrivAuths []model.Authorization
	var docEmgRecordIDs = make(map[uint64]bool)
	var authRecordIDs []uint64
	var authPatientIDs []uint64
	var patientAuths []model.Authorization

	if currentUserID > 0 && currentUser.Role == "doctor" && onlyCrossAccessed {
		rawDocAuths, _ := repository.DefaultAuthPolicyRepository.ListActiveAuthorizationsForDoctorAtTime(currentUserID, currentUser.HospitalID, patientID, now)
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
				return nil, fmt.Errorf("查询患者隐私锁策略失败: %w", privErr)
			}
			preloadedPrivAuths = privAuths
		}

		preIdx := repository.NewDoctorConsentIndex(docAuths, preloadedPrivAuths, currentUserID, currentUser.HospitalID, now)
		for _, a := range docAuths {
			if a.ScopeType == "SINGLE" && a.RecordID > 0 {
				if ok, _ := preIdx.Evaluate(a.PatientID, a.RecordID); ok {
					authRecordIDs = append(authRecordIDs, a.RecordID)
				}
			} else if a.ScopeType == "ALL" {
				authPatientIDs = append(authPatientIDs, a.PatientID)
			}
		}

		emgs, _ := repository.DefaultEmergencyRepository.ListRecentActiveEmgs(currentUserID, now.Add(-24*time.Hour))
		for _, e := range emgs {
			if isEmergencyEventStillFollowupValid(e, docAuths, preloadedPrivAuths, currentUserID, now) {
				docEmgRecordIDs[e.RecordID] = true
				authRecordIDs = append(authRecordIDs, e.RecordID)
			}
		}
	} else if currentUserID > 0 && currentUser.Role == "patient" {
		patientAuths, _ = repository.DefaultAuthPolicyRepository.ListPatientAuthsAtTime(currentUserID, now, now)
	}

	if onlyCrossAccessed && currentUserID > 0 && currentUser.Role == "doctor" {
		// 医生查询【跨院已调取病历】：归属非本院，且已获得授权或已破窗放行
		if len(authRecordIDs) == 0 && len(authPatientIDs) == 0 {
			return []model.MedicalRecord{}, nil
		}
		query = query.Where("hospital_id != ?", currentUser.HospitalID)
		if patientID > 0 {
			query = query.Where("patient_id = ?", patientID)
		}
		if len(authRecordIDs) > 0 && len(authPatientIDs) > 0 {
			query = query.Where("(id IN ? OR patient_id IN ?)", authRecordIDs, authPatientIDs)
		} else if len(authRecordIDs) > 0 {
			query = query.Where("id IN ?", authRecordIDs)
		} else {
			query = query.Where("patient_id IN ?", authPatientIDs)
		}
		if doctorID > 0 {
			query = query.Where("doctor_id = ?", doctorID)
		}
		if hospitalID > 0 {
			query = query.Where("hospital_id = ?", hospitalID)
		}
		if excludeHospitalID > 0 {
			query = query.Where("hospital_id != ?", excludeHospitalID)
		}
	} else {
		if patientID > 0 {
			query = query.Where("patient_id = ?", patientID)
		}
		if doctorID > 0 {
			query = query.Where("doctor_id = ?", doctorID)
		}
		if hospitalID > 0 {
			query = query.Where("hospital_id = ?", hospitalID)
		}
		if excludeHospitalID > 0 {
			query = query.Where("hospital_id != ?", excludeHospitalID)
		}
	}

	if dataType == "EXAM_ONLY" {
		// 专项筛选检查单：医学检验单、医学影像切片或开具了医技检查的就诊单
		query = query.Where("data_type IN ('REPORT', 'IMAGE') OR need_exam = 1 OR exam_items != '' OR exam_result != ''")
	} else if dataType != "" && dataType != "ALL" {
		query = query.Where("data_type = ?", dataType)
	}

	keyword = strings.TrimSpace(keyword)
	if keyword != "" {
		like := "%" + repository.EscapeLikePattern(keyword) + "%"
		if currentUserID > 0 && currentUser.Role == "supervisor" {
			// 监管员仅可按病历编号、患者姓名或完整手机号/身份证号检索，严禁对临床诊断明文做模糊盲注探测
			query = query.Where(
				"record_no LIKE ? OR patient_id IN (SELECT id FROM users WHERE real_name LIKE ? OR phone = ? OR id_card = ?)",
				like, like, keyword, keyword,
			)
		} else {
			// 支持通过病历编号、诊断、症状、检查项目、报告结论，以及患者姓名、完整手机号/身份证号精确检索（防掩码段逐位盲猜）
			query = query.Where(
				"record_no LIKE ? OR diagnosis LIKE ? OR symptoms LIKE ? OR exam_items LIKE ? OR exam_result LIKE ? OR patient_id IN (SELECT id FROM users WHERE real_name LIKE ? OR phone = ? OR id_card = ?)",
				like, like, like, like, like, like, keyword, keyword,
			)
		}
	}

	var list []model.MedicalRecord
	db := query.Order("id desc")
	// 分页下推到 SQL：若本查询无需内存 V-03 / onlyCrossAccessed 后置过滤，直接 SQL Offset/Limit；
	// 若需后置过滤，则先施加安全上限 Limit(2000)，待过滤完毕后再精确切片分页，避免漏页或空页假象。
	needsPostFilter := (keyword != "" && currentUserID > 0 && currentUser.Role != "patient" && currentUser.Role != "supervisor") ||
		(onlyCrossAccessed && currentUser.Role == "doctor")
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
		return nil, err
	}

	// 核心性能治理：预加载并建立映射表，彻底根除循环内部 3N+1 数据库往返查询 (O(N) 降至 O(1))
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

	userMap := make(map[uint64]model.User)
	hospMap := make(map[uint64]model.Hospital)

	allUserIDs := make([]uint64, 0, len(patIDMap)+len(docIDMap))
	for id := range patIDMap {
		allUserIDs = append(allUserIDs, id)
	}
	for id := range docIDMap {
		if !patIDMap[id] {
			allUserIDs = append(allUserIDs, id)
		}
	}
	if len(allUserIDs) > 0 {
		users, usrErr := repository.DefaultUserRepository.FindByIDs(allUserIDs)
		if usrErr == nil {
			for _, u := range users {
				userMap[u.ID] = u
			}
		}
	}

	// 按本页涉及患者集合 SQL 下推 (patient_id IN (?)) 精准加载医生授权与 PRIVATE 隐私锁，并构建 O(1) 内存索引，将列表鉴权降至 O(R)
	var consentIdx *repository.DoctorConsentIndex
	if currentUserID > 0 && currentUser.Role == "doctor" && len(patIDMap) > 0 {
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
		consentIdx = repository.NewDoctorConsentIndex(docAuths, allPrivAuths, currentUserID, currentUser.HospitalID, now)
	}

	// 患者视角预建 O(1) 单病历与全局授权索引（patientAuths 已按 created_at DESC, id DESC 排序）
	patientSingleAuthByRecord := make(map[uint64]model.Authorization)
	var patientGlobalAuth *model.Authorization
	for _, a := range patientAuths {
		if !a.IsActiveAt(now) {
			continue
		}
		if a.ScopeType == "SINGLE" && a.RecordID > 0 {
			if _, exists := patientSingleAuthByRecord[a.RecordID]; !exists {
				patientSingleAuthByRecord[a.RecordID] = a
			}
		} else if a.ScopeType == "ALL" && patientGlobalAuth == nil {
			copyA := a
			patientGlobalAuth = &copyA
		}
	}

	allHospIDs := make([]uint64, 0, len(hospIDMap))
	for id := range hospIDMap {
		allHospIDs = append(allHospIDs, id)
	}
	if len(allHospIDs) > 0 {
		hosps, hospErr := repository.DefaultUserRepository.FindHospitalsByIDs(allHospIDs)
		if hospErr != nil {
			return nil, fmt.Errorf("查询医疗机构状态失败: %w", hospErr)
		}
		for _, h := range hosps {
			hospMap[h.ID] = h
		}
	}

	// 补充外联展示信息与区块链实时动态核验及权限标记
	type riskEvalCacheKey struct {
		patientID uint64
		isCross   bool
	}
	riskEvalCache := make(map[riskEvalCacheKey]risk.RiskEvaluation)
	filtered := make([]model.MedicalRecord, 0, len(list))
	for i := range list {
		if pat, ok := userMap[list[i].PatientID]; ok {
			list[i].PatientName = pat.RealName
			list[i].PatientIDCard = pat.IDCard
			list[i].PatientPhone = pat.Phone
		}
		rawPatPhone := list[i].PatientPhone
		rawPatIDCard := list[i].PatientIDCard
		if doc, ok := userMap[list[i].DoctorID]; ok {
			list[i].DoctorName = doc.RealName
		}
		if hosp, ok := hospMap[list[i].HospitalID]; ok {
			list[i].HospitalName = hosp.Name
		}

		// 计算针对当前调用者的访问权限状态 (基于 RBAC + ABAC + 患者所有权 + PRIVATE 隐私锁 + 动态风控)
		if currentUserID > 0 {
			// 1. 患者本人查阅自己的就诊档案：依法享有 100% 完整知情权与查阅权，直接放行
			if list[i].PatientID == currentUserID || (currentUser.Role == "patient" && list[i].PatientID == currentUser.ID) {
				list[i].HasAccess = true
				list[i].AccessType = "PATIENT_OWNER"

				// 计算患者每份病历当前的自主共享控制状态（决策 4：区分院内默认受控与显式私密锁定两套文案）
				scope := "PRIVATE"
				summary := "院内默认受控（本院同科/会诊可见，跨院需授权）"
				var activeID uint64 = 0
				targetType := "PRIVATE"
				var targetID uint64 = 0
				targetName := ""

				// 1) O(1) 检查针对本单病历的显式独立授权 (SINGLE 优先级高于全局 ALL 广播)
				var singleAuth *model.Authorization
				if sa, ok := patientSingleAuthByRecord[list[i].ID]; ok {
					copyA := sa
					singleAuth = &copyA
				}

				if singleAuth != nil {
					activeID = singleAuth.ID
					scope = singleAuth.AuthTargetType
					targetType = singleAuth.AuthTargetType
					targetID = singleAuth.AuthTargetID

					if singleAuth.AuthTargetType == "ALL_DOCTORS" {
						targetName = "全体医生"
						summary = "全体医生可见 (本单公开)"
					} else if singleAuth.AuthTargetType == "HOSPITAL" {
						if hosp, ok := hospMap[singleAuth.AuthTargetID]; ok && hosp.Name != "" {
							targetName = hosp.Name
							summary = fmt.Sprintf("仅限【%s】全体医生", hosp.Name)
						} else {
							summary = fmt.Sprintf("仅限医院 (ID:%d) 全体医生", singleAuth.AuthTargetID)
						}
					} else if singleAuth.AuthTargetType == "DOCTOR" {
						if doc, ok := userMap[singleAuth.AuthTargetID]; ok && doc.RealName != "" {
							docName := doc.RealName
							if !strings.HasSuffix(docName, "医生") && !strings.HasSuffix(docName, "医师") {
								docName += " 医生"
							}
							targetName = docName
							summary = fmt.Sprintf("仅限【%s】专属调阅", docName)
						} else {
							summary = fmt.Sprintf("仅限医生 (ID:%d) 调阅", singleAuth.AuthTargetID)
						}
					} else if singleAuth.AuthTargetType == "PRIVATE" {
						scope = "PRIVATE"
						targetType = "PRIVATE"
						summary = "私密锁定（仅本人与经治医生）"
					}
				} else {
					// 2) 若无本单病历专属授权，O(1) 继承全局授权策略 (ScopeType == ALL)
					globalAuth := patientGlobalAuth

					if globalAuth != nil {
						activeID = globalAuth.ID
						scope = globalAuth.AuthTargetType
						targetType = globalAuth.AuthTargetType
						targetID = globalAuth.AuthTargetID

						if globalAuth.AuthTargetType == "ALL_DOCTORS" {
							targetName = "全体医生"
							summary = "全体医生可见 (全网公开)"
						} else if globalAuth.AuthTargetType == "HOSPITAL" {
							if hosp, ok := hospMap[globalAuth.AuthTargetID]; ok && hosp.Name != "" {
								targetName = hosp.Name
								summary = fmt.Sprintf("仅限【%s】全体医生 (全局)", hosp.Name)
							} else {
								summary = fmt.Sprintf("仅限医院 (ID:%d) 全体医生", globalAuth.AuthTargetID)
							}
						} else if globalAuth.AuthTargetType == "DOCTOR" {
							if doc, ok := userMap[globalAuth.AuthTargetID]; ok && doc.RealName != "" {
								docName := doc.RealName
								if !strings.HasSuffix(docName, "医生") && !strings.HasSuffix(docName, "医师") {
									docName += " 医生"
								}
								targetName = docName
								summary = fmt.Sprintf("仅限【%s】专属调阅 (全局)", docName)
							} else {
								summary = fmt.Sprintf("仅限医生 (ID:%d) 调阅", globalAuth.AuthTargetID)
							}
						}
					}
				}

				list[i].SharingScope = scope
				list[i].SharingSummary = summary
				list[i].ActiveAuthID = activeID
				list[i].ActiveAuthTargetType = targetType
				list[i].ActiveAuthTargetID = targetID
				list[i].ActiveAuthTargetName = targetName
			} else if currentUser.Role == "doctor" {
				docHosp, docHospOK := hospMap[currentUser.HospitalID]
				docHospDisabled := currentUser.HospitalID > 0 && (!docHospOK || docHosp.Status == 0)
				recHosp, recHospOK := hospMap[list[i].HospitalID]
				recHospDisabled := list[i].HospitalID > 0 && (!recHospOK || recHosp.Status == 0)

				if currentUser.Status == "DISABLED" || IsTechAccount(currentUser) || docHospDisabled || recHospDisabled {
					list[i].HasAccess = false
					list[i].AccessType = "UNAUTHORIZED"
				} else if list[i].DoctorID == currentUserID {
					// 2. 接诊责任医生本人病历
					list[i].HasAccess = true
					list[i].AccessType = "OWNER"
				} else if list[i].HospitalID == currentUser.HospitalID {
					// 3. 院内机构：严格尊重患者 SINGLE PRIVATE 隐私锁，无隐私锁时按 DD-02 同科室协同或高级职称专家协同放行
					hasPriv := consentIdx.HasPrivateLock(list[i].ID)
					hasAuth, isAllDocAuth := consentIdx.Evaluate(list[i].PatientID, list[i].ID)
					isSameDept := IsSameDepartmentCollab(currentUser, currentUserDeptName, list[i])
					isSenior := currentUser.Title == "主任医师" || currentUser.Title == "副主任医师"

					if currentUser.Status != "RESTRICTED" && docEmgRecordIDs[list[i].ID] {
						list[i].HasAccess = true
						list[i].AccessType = "BREAK_GLASS"
					} else if !hasPriv && (isSameDept || isSenior) {
						list[i].HasAccess = true
						list[i].AccessType = "HOSPITAL"
					} else if hasAuth {
						list[i].HasAccess = true
						if isAllDocAuth {
							list[i].AccessType = "ALL_DOCTORS"
						} else {
							list[i].AccessType = "AUTHORIZED"
						}
					} else {
						list[i].HasAccess = false
						list[i].AccessType = "UNAUTHORIZED"
					}
				} else {
					// 4. 跨院机构医生 (若医生处于受限状态 RESTRICTED，严禁跨院调阅)
					if currentUser.Status == "RESTRICTED" {
						list[i].HasAccess = false
						list[i].AccessType = "UNAUTHORIZED"
					} else {
						hasAuth, isAllDocAuth := consentIdx.Evaluate(list[i].PatientID, list[i].ID)
						if docEmgRecordIDs[list[i].ID] {
							list[i].HasAccess = true
							list[i].AccessType = "BREAK_GLASS"
						} else if hasAuth {
							list[i].HasAccess = true
							if isAllDocAuth {
								list[i].AccessType = "ALL_DOCTORS"
							} else {
								list[i].AccessType = "AUTHORIZED"
							}
						} else {
							list[i].HasAccess = false
							list[i].AccessType = "UNAUTHORIZED"
						}
					}
				}

				// 对齐 AccessEngine 动态多因子风控 (DOC-01)：
				// HIGH 风险对所有非经治本人通道（含 BREAK_GLASS）一律阻断脱敏；
				// MEDIUM 风险下，BREAK_GLASS 走 24h 急诊随访直通豁免 PENDING_CONFIRM（与详情页同构），其余通道保持 recentConfirm 规则。
				if list[i].HasAccess && list[i].DoctorID != currentUserID {
					if DefaultAccessEngine != nil && DefaultAccessEngine.GetRiskEngine() != nil {
						isCross := list[i].HospitalID != currentUser.HospitalID
						cacheKey := riskEvalCacheKey{patientID: list[i].PatientID, isCross: isCross}
						eval, cached := riskEvalCache[cacheKey]
						if !cached {
							eval = DefaultAccessEngine.GetRiskEngine().Evaluate(currentUser.ID, list[i].PatientID, isCross, true, false)
							riskEvalCache[cacheKey] = eval
						}
						if eval.Level == "HIGH" {
							list[i].HasAccess = false
							list[i].AccessType = "UNAUTHORIZED"
						} else if eval.Level == "MEDIUM" && list[i].AccessType != "BREAK_GLASS" {
							recentConfirm := consentIdx != nil && consentIdx.HasRecentExplicitDoctorConfirm(list[i].PatientID, list[i].ID, now)
							sameHospCollabS1 := !isCross && list[i].AccessType == "HOSPITAL" && isOnlyRestrictedStatusMedium(eval)
							if !sameHospCollabS1 && !(canWaiveMediumWithExplicitConfirm(eval, isCross, currentUser.Status) && recentConfirm) {
								list[i].HasAccess = false
								list[i].AccessType = "PENDING_CONFIRM"
							}
						}
					}
				}
			} else {
				list[i].HasAccess = false
				list[i].AccessType = "UNAUTHORIZED"
			}
		} else {
			list[i].HasAccess = true
		}

		// 防范关键字布尔盲注探测预言机 (V-03)：若调用者对该病历无查阅权限，仅当 keyword 命中公开编号、姓名或完整手机号/身份证号时才允许返回掩码卡片；
		// 若仅因 SQL LIKE 命中了未授权临床明文（诊断/主诉/检验），直接从结果集剥离，阻断盲猜推断
		if keyword != "" && currentUserID > 0 && !list[i].HasAccess {
			kwLower := strings.ToLower(keyword)
			matchedPublicMeta := strings.Contains(strings.ToLower(list[i].RecordNo), kwLower) ||
				strings.Contains(strings.ToLower(list[i].PatientName), kwLower) ||
				(rawPatPhone != "" && rawPatPhone == keyword) ||
				(rawPatIDCard != "" && rawPatIDCard == keyword)
			if !matchedPublicMeta {
				continue
			}
		}

		// WP-12: 列表端点不再执行 O(N) Fabric+IPFS 同步核验（每条记录一次链查询+密文拉取+解密），
		// 改为基于索引字段的 O(1) 轻量状态推导：
		//   - 未上链且流转中的就诊记录不误判为篡改（与 VerifyRecord 流转分支语义一致）
		//   - 已上链记录以持久化 IntegrityStatus 为准（由单记录核验端点回写）
		//   - 上链但从未核验过的记录按账本锚定状态给出非篡改指纹
		if r := &list[i]; r.FabricTxID == "" && (r.Status == "WAITING_EXAM" || r.Status == "PROCESSING_EXAM" || r.Status == "EXAM_COMPLETED" || r.Status == "INITIAL_DIAGNOSIS") {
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
			chainAnchored := r.FabricTxID != ""
			r.Verified = chainAnchored && r.IntegrityStatus != "TAMPERED"
			r.IsTampered = false
			r.TamperReason = ""
		}

		// WP-08: 列表端点无条件统一脱敏患者身份证与手机号（即使 HasAccess == true），
		// 降低批量表格接口的 PII 拖库风险；完整明文仅在单记录详情/授权通道中按需返回
		if len(list[i].PatientPhone) >= 7 {
			list[i].PatientPhone = list[i].PatientPhone[:3] + "****" + list[i].PatientPhone[7:]
		} else if list[i].PatientPhone != "" {
			list[i].PatientPhone = "***"
		}
		if len(list[i].PatientIDCard) >= 14 {
			list[i].PatientIDCard = list[i].PatientIDCard[:6] + "********" + list[i].PatientIDCard[14:]
		} else if list[i].PatientIDCard != "" {
			list[i].PatientIDCard = "******************"
		}

		// 安全脱敏防御：若当前医生未获得调阅权限，严禁向前端返回临床敏感诊断与明细数据
		// DOC-14: 未授权病历清空 ExamItems / ExamResult / OnsetTime / Duration，保留 NeedExam 供前端准确标识
		if currentUserID > 0 && !list[i].HasAccess {
			if onlyCrossAccessed && currentUser.Role == "doctor" {
				continue
			}
			list[i].Diagnosis = "【受控访问限制·未授权掩码】"
			list[i].Symptoms = "【未取得患者授权】"
			list[i].Etiology = "【未取得患者授权】"
			list[i].TreatmentPlan = "【未取得患者授权】"
			list[i].ChiefComplaint = "【未取得患者授权】"
			list[i].PresentIllness = "【未取得患者授权】"
			list[i].InitialDiagnosis = "【未取得患者授权】"
			list[i].DiagnosticBasis = "【未取得患者授权】"
			list[i].ExamItems = ""
			list[i].ExamReason = "【未取得患者授权】"
			list[i].ExamResult = ""
			list[i].OnsetTime = ""
			list[i].Duration = ""
			list[i].VitalSigns = "【受控屏蔽】"
			list[i].Files = nil
		}

		list[i].InfectionAlert = nil
		filtered = append(filtered, list[i])
	}
	list = filtered

	if pageSize > 0 && needsPostFilter {
		start := (page - 1) * pageSize
		if start >= len(list) {
			list = []model.MedicalRecord{}
		} else {
			end := start + pageSize
			if end > len(list) {
				end = len(list)
			}
			list = list[start:end]
		}
	}

	// WP-13 / Batch 2: 按患者维度批量聚合职业暴露传染病预警（消除原循环内 3N 次数据库往返，并按当前调用者已授权病历集合脱敏跨院未授权来源单号）
	authRecordIDsByPatient := make(map[uint64]map[uint64]bool)
	for i := range list {
		if list[i].HasAccess && list[i].PatientID > 0 {
			if authRecordIDsByPatient[list[i].PatientID] == nil {
				authRecordIDsByPatient[list[i].PatientID] = make(map[uint64]bool)
			}
			authRecordIDsByPatient[list[i].PatientID][list[i].ID] = true
		}
	}
	if len(authRecordIDsByPatient) > 0 {
		infectionSvc := GetInfectionService()
		alertCache := infectionSvc.AnalyzePatientsRisksBatchWithScope(authRecordIDsByPatient)
		for i := range list {
			if list[i].HasAccess {
				if alert, ok := alertCache[list[i].PatientID]; ok {
					list[i].InfectionAlert = alert
				}
			}
		}
	}
	return list, nil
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
	if rec == nil || patientID == 0 || rec.PatientID != patientID {
		return
	}
	now := time.Now()
	if DefaultAccessEngine != nil {
		now = DefaultAccessEngine.currentTime()
	}
	patientAuths, _ := repository.DefaultAuthPolicyRepository.ListPatientAuthsAtTime(patientID, now, now)
	var singleAuth *model.Authorization
	var globalAuth *model.Authorization
	for i := range patientAuths {
		a := patientAuths[i]
		if !a.IsActiveAt(now) {
			continue
		}
		if a.ScopeType == "SINGLE" && a.RecordID == rec.ID {
			if singleAuth == nil || repository.IsAuthorizationNewerThan(a, *singleAuth) {
				copyA := a
				singleAuth = &copyA
			}
		} else if a.ScopeType == "ALL" {
			if globalAuth == nil || repository.IsAuthorizationNewerThan(a, *globalAuth) {
				copyA := a
				globalAuth = &copyA
			}
		}
	}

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
			if hosp, err := repository.DefaultUserRepository.FindHospitalByIDFull(chosen.AuthTargetID); err == nil && hosp != nil && hosp.Name != "" {
				targetName = hosp.Name
				if isSingle {
					summary = fmt.Sprintf("仅限【%s】全体医生", hosp.Name)
				} else {
					summary = fmt.Sprintf("仅限【%s】全体医生 (全局)", hosp.Name)
				}
			} else {
				summary = fmt.Sprintf("仅限医院 (ID:%d) 全体医生", chosen.AuthTargetID)
			}
		case "DOCTOR":
			if doc, err := repository.DefaultUserRepository.FindByID(chosen.AuthTargetID); err == nil && doc != nil && doc.RealName != "" {
				docName := doc.RealName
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

func (s *MedicalService) GetRecordByID(id uint64) (*model.MedicalRecord, error) {
	return s.GetRecordByIDForCaller(id, 0, "")
}

// GetRecordByIDForCaller 按调用者身份与已获权病历范围加载单份病历详情及职业暴露传染病预警：
// - patient 本人：全量分析自身历史档案（不脱敏）；
// - doctor：汇总其对该患者所有已获权访问（本人/同院合规/有效授权/24h破窗）的病历集合，避免本人既往传染病历被错误降级为 DEIDENTIFIED；
// - supervisor/admin/technician：不附带临床病原学明细。
func (s *MedicalService) GetRecordByIDForCaller(id, callerUserID uint64, callerRole string) (*model.MedicalRecord, error) {
	recPtr, recErr := repository.DefaultMedicalRepository.FindRecordByID(id)
	if recErr != nil {
		return nil, recErr
	}
	rec := *recPtr

	patPtr, patErr := repository.DefaultUserRepository.FindByID(rec.PatientID)
	if patErr == nil && patPtr != nil {
		rec.PatientName = patPtr.RealName
		rec.PatientIDCard = patPtr.IDCard
		rec.PatientPhone = patPtr.Phone
	}
	docPtr, docErr := repository.DefaultUserRepository.FindByID(rec.DoctorID)
	if docErr == nil && docPtr != nil {
		rec.DoctorName = docPtr.RealName
	}
	hospPtr, hospErr := repository.DefaultUserRepository.FindHospitalByIDFull(rec.HospitalID)
	if hospErr == nil && hospPtr != nil {
		rec.HospitalName = hospPtr.Name
	}
	s.VerifyRecord(&rec)
	if rec.IsTampered {
		_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(rec.ID, "TAMPERED")
		rec.IntegrityStatus = "TAMPERED"
	} else if rec.Verified && rec.IntegrityStatus != "VERIFIED" {
		_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(rec.ID, "VERIFIED")
		rec.IntegrityStatus = "VERIFIED"
	}

	// 医护职业暴露安全与传染病预警检测（按调用者真实权限边界聚合）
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
			authSet, authErr := s.GetAuthorizedRecordIDsForDoctor(rec.PatientID, callerUserID)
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

	return &rec, nil
}

// GetAuthorizedRecordIDsForDoctor 轻量计算某医生对指定患者名下具备实时访问权限的病历 ID 集合（不触发传染病扫描与展示字段组装）
func (s *MedicalService) GetAuthorizedRecordIDsForDoctor(patientID, doctorID uint64) (map[uint64]bool, error) {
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

	now := time.Now()
	if DefaultAccessEngine != nil {
		now = DefaultAccessEngine.currentTime()
	}

	hospIDSet := make(map[uint64]bool)
	if doc.HospitalID > 0 {
		hospIDSet[doc.HospitalID] = true
	}
	for _, r := range records {
		if r.HospitalID > 0 {
			hospIDSet[r.HospitalID] = true
		}
	}
	hospIDs := make([]uint64, 0, len(hospIDSet))
	for hid := range hospIDSet {
		hospIDs = append(hospIDs, hid)
	}
	hospMap := make(map[uint64]model.Hospital, len(hospIDs))
	if len(hospIDs) > 0 {
		hosps, hospErr := repository.DefaultUserRepository.FindHospitalsByIDs(hospIDs)
		if hospErr != nil {
			return nil, fmt.Errorf("查询医疗机构状态失败: %w", hospErr)
		}
		for _, h := range hosps {
			hospMap[h.ID] = h
		}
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
	consentIdx := repository.NewDoctorConsentIndex(docAuths, privAuths, doctorID, doc.HospitalID, now)
	isSenior := doc.Title == "主任医师" || doc.Title == "副主任医师"
	riskCache := make(map[bool]risk.RiskEvaluation, 2)

	for _, rec := range records {
		if rec.HospitalID > 0 {
			if h, ok := hospMap[rec.HospitalID]; !ok || h.Status == 0 {
				continue
			}
		}

		hasAccess := false
		accessType := "UNAUTHORIZED"
		if rec.DoctorID == doctorID {
			hasAccess = true
			accessType = "OWNER"
		} else if rec.HospitalID == doc.HospitalID {
			hasPriv := consentIdx.HasPrivateLock(rec.ID)
			hasAuth, isAllDocAuth := consentIdx.Evaluate(rec.PatientID, rec.ID)
			isSameDept := IsSameDepartmentCollab(doc, docDeptName, rec)

			if doc.Status != "RESTRICTED" && docEmgRecordIDs[rec.ID] {
				hasAccess = true
				accessType = "BREAK_GLASS"
			} else if !hasPriv && (isSameDept || isSenior) {
				hasAccess = true
				accessType = "HOSPITAL"
			} else if hasAuth {
				hasAccess = true
				if isAllDocAuth {
					accessType = "ALL_DOCTORS"
				} else {
					accessType = "AUTHORIZED"
				}
			}
		} else if doc.Status != "RESTRICTED" {
			hasAuth, isAllDocAuth := consentIdx.Evaluate(rec.PatientID, rec.ID)
			if docEmgRecordIDs[rec.ID] {
				hasAccess = true
				accessType = "BREAK_GLASS"
			} else if hasAuth {
				hasAccess = true
				if isAllDocAuth {
					accessType = "ALL_DOCTORS"
				} else {
					accessType = "AUTHORIZED"
				}
			}
		}

		if hasAccess && rec.DoctorID != doctorID && DefaultAccessEngine != nil && DefaultAccessEngine.GetRiskEngine() != nil {
			isCross := rec.HospitalID != doc.HospitalID
			eval, cached := riskCache[isCross]
			if !cached {
				eval = DefaultAccessEngine.GetRiskEngine().Evaluate(doc.ID, patientID, isCross, true, false)
				riskCache[isCross] = eval
			}
			if eval.Level == "HIGH" {
				hasAccess = false
			} else if eval.Level == "MEDIUM" && accessType != "BREAK_GLASS" {
				recentConfirm := consentIdx.HasRecentExplicitDoctorConfirm(rec.PatientID, rec.ID, now)
				sameHospCollabS1 := !isCross && accessType == "HOSPITAL" && isOnlyRestrictedStatusMedium(eval)
				if !sameHospCollabS1 && !(canWaiveMediumWithExplicitConfirm(eval, isCross, doc.Status) && recentConfirm) {
					hasAccess = false
				}
			}
		}

		if hasAccess {
			authSet[rec.ID] = true
		}
	}

	return authSet, nil
}

// EnrichPatientEmergencyProfile 为患者补充急救生命体征、血型、过敏史、紧急联系人、最新编辑人等抢救关键信息
func (s *MedicalService) EnrichPatientEmergencyProfile(user *model.User) {
	if user == nil || user.Role != "patient" {
		return
	}

	// 1. 根据 18 位身份证号码推导性别与年龄
	s.enrichPatientIdentityProfile(user)

	// 2. 从持久化表读取患者急救档案
	profile, pErr := repository.DefaultEmergencyProfileRepository.FindByPatientID(user.ID)
	if pErr != nil {
		profile = nil
	}

	// 3. 从最近就诊记录中获取最新生命体征参数
	latestVitals := ""
	if recPtr, lrErr := repository.DefaultMedicalRepository.FindLatestByPatient(user.ID); lrErr == nil && recPtr != nil {
		latestVitals = recPtr.VitalSigns
	}
	ApplyEmergencyProfileToUser(user, profile, latestVitals, nil, nil, true)
}

// enrichPatientIdentityProfile WP-13: 零 SQL 身份画像推导（身份证号推性别/年龄），供批量与单查路径共用
func (s *MedicalService) enrichPatientIdentityProfile(user *model.User) {
	if len(user.IDCard) == 18 {
		user.Age = 0
		user.Gender = ""
		now := time.Now()
		birthYear, errY := strconv.Atoi(user.IDCard[6:10])
		if errY == nil && birthYear > 1900 {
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
		// 倒数第二位为性别标识：奇数为男，偶数为女（非数字时不伪造）
		genderChar := user.IDCard[16]
		if genderChar >= '0' && genderChar <= '9' {
			if (genderChar-'0')%2 == 1 {
				user.Gender = "男"
			} else {
				user.Gender = "女"
			}
		}
	} else {
		user.Gender = ""
		user.Age = 0
	}
}

// EnrichPatientEmergencyProfileWithVitals WP-13: 基于预加载的最新生命体征映射的零 SQL 画像增强版本
func (s *MedicalService) EnrichPatientEmergencyProfileWithVitals(user *model.User, latestVitalSigns string) {
	if user == nil || user.Role != "patient" {
		return
	}
	s.enrichPatientIdentityProfile(user)
	ApplyEmergencyProfileToUser(user, nil, latestVitalSigns, nil, nil, true)
}

// ListPatients 医生或系统查询患者列表（向后兼容旧签名）
func (s *MedicalService) ListPatients(keyword string) ([]model.User, error) {
	return s.ListPatientsForCaller(keyword, 0, "")
}

// ListPatientsForCaller 按调用者角色与授权边界查询患者列表（DOC-12 + 方案A急救档案）：
//   - 回填真实 has_medical_key；
//   - doctor 仅从自己已获权访问（本人/同院合规/有效授权/24h破窗）的病历中提取 latest_vital_signs 及慢病/过敏线索，
//     并回填持久化急救档案与最新编辑人身份快照；严禁泄露 PRIVATE 锁定或未授权跨院病历内容；
//   - supervisor/admin/technician 不返回临床急救档案明细与生命体征。
func (s *MedicalService) ListPatientsForCaller(keyword string, callerUserID uint64, callerRole string) ([]model.User, error) {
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

	// WP-07: 批量患者目录严禁逐个调用 AnalyzePatientRisks 暴露 HIV/HBV/梅毒等传染病隐私
	for i := range users {
		s.enrichPatientIdentityProfile(&users[i])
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
