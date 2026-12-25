package controller

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/repository"
	"medtrust-backend/service"
	"net/http"
	"strings"
	"time"
)

type CreateAuthRequest struct {
	AuthTargetType string    `json:"auth_target_type" binding:"required"` // DOCTOR, HOSPITAL, ALL_DOCTORS
	AuthTargetID   uint64    `json:"auth_target_id"`                      // 当 ALL_DOCTORS 时可为 0
	ScopeType      string    `json:"scope_type" binding:"required"`       // ALL, SINGLE
	RecordID       uint64    `json:"record_id"`
	StartTime      time.Time `json:"start_time"`
	EndTime        time.Time `json:"end_time"`
	Days           int       `json:"days"`
}

func (ctrl *AccessController) CreateAuthorization(c *gin.Context) {
	patientID := c.GetUint64("user_id")
	var req CreateAuthRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误"})
		return
	}

	if req.AuthTargetType != "DOCTOR" && req.AuthTargetType != "HOSPITAL" && req.AuthTargetType != "ALL_DOCTORS" && req.AuthTargetType != "PRIVATE" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "授权目标类型无效，仅支持 DOCTOR, HOSPITAL, ALL_DOCTORS, PRIVATE"})
		return
	}
	if req.ScopeType != "ALL" && req.ScopeType != "SINGLE" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "授权范围无效，仅支持 ALL 或 SINGLE"})
		return
	}
	if req.AuthTargetType == "PRIVATE" && req.ScopeType == "ALL" {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "隐私锁定 (PRIVATE) 仅支持针对单份病历 (SINGLE) 设置，全局私密请使用批量共享策略接口"})
		return
	}
	if req.AuthTargetType != "ALL_DOCTORS" && req.AuthTargetType != "PRIVATE" && req.AuthTargetID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "请选择具体的授权目标医生或医疗机构"})
		return
	}
	// PAT-06: 校验授权目标存在性、角色、医技隔离与机构启停状态
	if req.AuthTargetType == "DOCTOR" {
		doc, docErr := repository.DefaultUserRepository.FindByID(req.AuthTargetID)
		if docErr != nil || doc == nil {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "目标医生不存在"})
			return
		}
		if doc.Role != "doctor" || service.IsTechAccount(*doc) {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "授权目标必须是临床执业医生账号"})
			return
		}
		if doc.Status != "NORMAL" {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "目标医生当前处于受限或停用状态，暂不支持新增授权"})
			return
		}
		if doc.HospitalID > 0 {
			hosp, hospErr := repository.DefaultUserRepository.FindHospitalByID(doc.HospitalID)
			if hospErr != nil || hosp == nil || hosp.Status == 0 {
				c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "目标医生所属医疗机构已停用，暂不支持新增授权"})
				return
			}
		}
	} else if req.AuthTargetType == "HOSPITAL" {
		hosp, hospErr := repository.DefaultUserRepository.FindHospitalByID(req.AuthTargetID)
		if hospErr != nil || hosp == nil {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "目标医疗机构不存在"})
			return
		}
		if hosp.Status == 0 {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "目标医疗机构已停用，暂不支持新增授权"})
			return
		}
	}
	var targetRec *model.MedicalRecord
	if req.ScopeType == "ALL" {
		if req.RecordID != 0 {
			service.DefaultAuditService.Log(patientID, "AUTHORIZE_DENIED", "RECORD", fmt.Sprintf("%d", req.RecordID), 0, "INTERCEPTED", "HIGH", c.ClientIP())
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "全局授权 (ALL) 不可指定具体病历 record_id，请移除 record_id 或切换为单份病历授权 (SINGLE)"})
			return
		}
		req.RecordID = 0
	} else if req.ScopeType == "SINGLE" {
		if req.RecordID == 0 {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "指定单份病历授权时必须选择具体病历"})
			return
		}
		rec, findErr := repository.DefaultMedicalRepository.FindRecordByID(req.RecordID)
		if findErr != nil || rec == nil {
			c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: "目标病历不存在"})
			return
		}
		if rec.PatientID != patientID {
			service.DefaultAuditService.Log(patientID, "AUTHORIZE_DENIED", "RECORD", rec.RecordNo, rec.HospitalID, "INTERCEPTED", "HIGH", c.ClientIP())
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "越权拦截：无权针对非本人名下的病历建立授权策略"})
			return
		}
		targetRec = rec
	}

	// SINGLE + PRIVATE 统一委托给 SetRecordAccessPolicy，生成长期不可过期隐私锁并同步收回冲突单条授权
	if req.AuthTargetType == "PRIVATE" {
		res, pErr := service.DefaultAccessPolicyService.SetRecordAccessPolicy(serviceCtx(c), patientID, targetRec, service.SetRecordAccessPolicyInput{
			RecordID:   req.RecordID,
			PolicyType: "PRIVATE",
		})
		if pErr != nil {
			respondAccessPolicyError(c, pErr)
			return
		}
		auditID := fmt.Sprintf("%d", req.RecordID)
		if targetRec != nil && targetRec.RecordNo != "" {
			auditID = targetRec.RecordNo
		}
		service.DefaultAuditService.Log(patientID, res.AuditOp, "RECORD", auditID, 0, "SUCCESS", "LOW", c.ClientIP())
		c.JSON(http.StatusOK, model.Response{Code: 200, Message: res.Message, Data: res.Auth})
		return
	}

	now := time.Now()
	if req.Days < 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "授权有效天数不能为负数"})
		return
	}
	if req.Days > 0 {
		if req.Days > service.MaxAuthDays {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: fmt.Sprintf("授权有效天数超过上限（最多 %d 天），请缩短授权窗口", service.MaxAuthDays)})
			return
		}
		req.StartTime = now
		req.EndTime = req.StartTime.Add(time.Duration(req.Days) * 24 * time.Hour)
	} else {
		if req.StartTime.IsZero() {
			req.StartTime = now
		}
		if req.EndTime.IsZero() {
			// 未指定窗口时默认授予，但同样不得超过统一上限
			req.EndTime = now.Add(time.Duration(service.MaxAuthDays) * 24 * time.Hour)
		}
	}
	if !req.EndTime.After(req.StartTime) || !req.EndTime.After(now) {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "授权截止时间必须晚于开始时间和当前时间"})
		return
	}
	// 显式指定 EndTime 的路径允许 60 秒时钟漂移容差（防止 365 天前后端毫秒差误拦）
	maxWindow := time.Duration(service.MaxAuthDays)*24*time.Hour + 60*time.Second
	if req.EndTime.Sub(now) > maxWindow {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: fmt.Sprintf("授权截止时间超过上限（自现在起最多 %d 天），请缩短授权窗口", service.MaxAuthDays)})
		return
	}

	randBytes := make([]byte, 3)
	_, _ = rand.Read(randBytes)
	authNo := fmt.Sprintf("AUTH%s%s", time.Now().Format("20060102"), hex.EncodeToString(randBytes))

	auth := model.Authorization{
		AuthNo:         authNo,
		PatientID:      patientID,
		AuthTargetType: req.AuthTargetType,
		AuthTargetID:   req.AuthTargetID,
		ScopeType:      req.ScopeType,
		RecordID:       req.RecordID,
		StartTime:      req.StartTime,
		EndTime:        req.EndTime,
		Status:         "ACTIVE",
		CreatedAt:      time.Now(),
	}
	// DB 先行落库，提交成功后再执行链上存证并回填 FabricTxID，避免 DB 失败留下孤儿链上交易
	if err := repository.DefaultAuthPolicyRepository.CreateAuthorization(&auth); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "授权策略写入数据库失败"})
		return
	}

	txID, _, chainErr := service.CommitAssetWithCompensation("AUTHORIZATION", authNo, map[string]interface{}{
		"auth_no":     authNo,
		"patient_id":  patientID,
		"target_type": req.AuthTargetType,
		"target_id":   req.AuthTargetID,
		"scope":       req.ScopeType,
		"record_id":   req.RecordID,
		"status":      "ACTIVE",
		"expire_time": req.EndTime.Format(time.RFC3339),
		"timestamp":   time.Now().Format(time.RFC3339),
	})
	respMsg := "授权策略建立并上链成功"
	if chainErr != nil {
		auth.ChainPending = true
		respMsg = "授权策略已生效落库，链上存证已进入后台补偿队列待确认"
		service.AuditChainAnchoringPending(patientID, "GRANT_AUTH", "AUTH", authNo, 0, chainErr)
	} else if txID != "" {
		auth.FabricTxID = txID
		_ = repository.DefaultAuthPolicyRepository.UpdateAuthorizationFields(auth.ID, map[string]interface{}{
			"fabric_tx_id": txID,
			"updated_at":   time.Now(),
		})
	}

	service.DefaultAuditService.Log(patientID, "AUTHORIZE", "AUTH", authNo, 0, "SUCCESS", "LOW", c.ClientIP())
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: respMsg, Data: auth})
}

func (ctrl *AccessController) ListAuthorizations(c *gin.Context) {
	patientID := c.GetUint64("user_id")
	role := c.GetString("role")

	statusFilter := strings.ToUpper(strings.TrimSpace(c.Query("status")))

	// WP-03: RBAC + 行级租户过滤（医生视角强制读取实时 DB 身份与医院归属，拒绝技师账号）
	var list []model.Authorization
	var callerDoc *model.User
	var listErr error
	switch role {
	case "patient":
		rawList, err := repository.DefaultAuthPolicyRepository.ListAuthorizations(patientID, statusFilter)
		if err != nil {
			listErr = err
			break
		}
		list = make([]model.Authorization, 0, len(rawList))
		for _, item := range rawList {
			// PAT-03: 隐私锁定策略 (PRIVATE) 属于单份病历可见性锁，由病历共享设置管理，严禁混入患者授权管理表误显或误撤
			if item.AuthTargetType == "PRIVATE" {
				continue
			}
			list = append(list, item)
		}
	case "doctor":
		doc, dErr := repository.DefaultUserRepository.FindByID(patientID)
		if dErr != nil || doc == nil || doc.Role != "doctor" || service.IsTechAccount(*doc) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截：仅临床执业医生可查询授出给本人或本院的授权策略"})
			return
		}
		callerDoc = doc
		list, listErr = repository.DefaultAuthPolicyRepository.ListAuthorizationsForDoctor(patientID, doc.HospitalID, statusFilter)
	case "supervisor":
		// 监管全局审计视图
		list, listErr = repository.DefaultAuthPolicyRepository.ListAuthorizations(0, statusFilter)
	default:
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截：系统管理员按临床隐私隔离原则禁止调阅患者授权策略"})
		return
	}
	if listErr != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询授权策略失败，请稍后重试"})
		return
	}

	docIDs := make([]uint64, 0, len(list))
	hospIDs := make([]uint64, 0, len(list)+1)
	if callerDoc != nil && callerDoc.HospitalID > 0 {
		hospIDs = append(hospIDs, callerDoc.HospitalID)
	}
	recIDs := make([]uint64, 0, len(list))

	for _, a := range list {
		if a.AuthTargetType == "DOCTOR" && a.AuthTargetID > 0 {
			docIDs = append(docIDs, a.AuthTargetID)
		} else if a.AuthTargetType == "HOSPITAL" && a.AuthTargetID > 0 {
			hospIDs = append(hospIDs, a.AuthTargetID)
		}
		if a.RecordID > 0 {
			recIDs = append(recIDs, a.RecordID)
		}
	}

	docMap := loadUsersBatch(docIDs)
	recMap := loadRecordsBatch(recIDs)

	for _, d := range docMap {
		if d.HospitalID > 0 {
			hospIDs = append(hospIDs, d.HospitalID)
		}
	}
	for _, r := range recMap {
		if r.HospitalID > 0 {
			hospIDs = append(hospIDs, r.HospitalID)
		}
	}
	hospMap := loadHospitalsBatch(hospIDs)

	for i := range list {
		if list[i].AuthTargetType == "ALL_DOCTORS" {
			list[i].TargetName = "全体执业医生 (全网公开)"
		} else if list[i].AuthTargetType == "DOCTOR" {
			if doc, ok := docMap[list[i].AuthTargetID]; ok {
				hospSuffix := ""
				if hosp, hOk := hospMap[doc.HospitalID]; hOk && hosp.Name != "" {
					hospSuffix = " (" + hosp.Name + ")"
				}
				list[i].TargetName = doc.RealName + " 医生" + hospSuffix
			}
		} else if list[i].AuthTargetType == "HOSPITAL" {
			if hosp, ok := hospMap[list[i].AuthTargetID]; ok {
				list[i].TargetName = hosp.Name
			}
		} else if list[i].AuthTargetType == "PRIVATE" {
			list[i].TargetName = "仅本人可见 (隐私锁)"
		}

		if list[i].RecordID > 0 {
			if rec, ok := recMap[list[i].RecordID]; ok && rec.PatientID == list[i].PatientID && (role != "patient" || rec.PatientID == patientID) {
				list[i].RecordNo = rec.RecordNo
				list[i].RecordDiagnosis = rec.Diagnosis
				list[i].RecordDepartment = rec.DepartmentName
				if hosp, ok := hospMap[rec.HospitalID]; ok {
					list[i].RecordHospitalName = hosp.Name
				}
			}
		}
	}

	// WP-03: 监管视角全局审计脱敏；医生视角对已撤销、已过期、被 PRIVATE 覆盖或账号受限的失效授权脱敏临床诊断
	if role == "supervisor" {
		for i := range list {
			if list[i].RecordDiagnosis != "" {
				list[i].RecordDiagnosis = "*** [监管脱敏] ***"
			}
		}
	} else if role == "doctor" {
		now := time.Now()
		docRestrictedOrDisabled := callerDoc == nil || callerDoc.Status == "RESTRICTED" || callerDoc.Status == "DISABLED"
		if !docRestrictedOrDisabled && callerDoc.HospitalID > 0 {
			if h, ok := hospMap[callerDoc.HospitalID]; ok && h.Status == 0 {
				docRestrictedOrDisabled = true
			}
		}

		latestPrivByRecord := make(map[uint64]model.Authorization)
		if len(recIDs) > 0 {
			if privList, pErr := repository.DefaultAuthPolicyRepository.ListPrivAuthsByRecordIDs(recIDs, now); pErr == nil {
				for _, p := range privList {
					if cur, exists := latestPrivByRecord[p.RecordID]; !exists || repository.IsAuthorizationNewerThan(p, cur) {
						latestPrivByRecord[p.RecordID] = p
					}
				}
			}
		}

		for i := range list {
			if list[i].RecordID == 0 {
				continue
			}
			isEffective := !docRestrictedOrDisabled && list[i].IsActiveAt(now)
			if isEffective {
				if rec, ok := recMap[list[i].RecordID]; ok && rec.HospitalID > 0 {
					if rh, hOk := hospMap[rec.HospitalID]; hOk && rh.ID > 0 && rh.Status == 0 {
						isEffective = false
					}
				}
			}
			if isEffective {
				if priv, hasPriv := latestPrivByRecord[list[i].RecordID]; hasPriv {
					if list[i].ScopeType == "SINGLE" {
						// 与 EvaluateConsentInAuthorizations 对齐：晚于 PRIVATE 锁的单份显式授权（DOCTOR/HOSPITAL/ALL_DOCTORS）有效
						if !repository.IsAuthorizationNewerThan(list[i], priv) {
							isEffective = false
						}
					} else {
						// 全局授权仅在晚于 PRIVATE 锁的现场密钥定向解锁 AUTH-KEY-ALL-* 时有效
						isOnSiteKey := list[i].AuthTargetType == "DOCTOR" && strings.HasPrefix(list[i].AuthNo, "AUTH-KEY-ALL-")
						if !isOnSiteKey || !repository.IsAuthorizationNewerThan(list[i], priv) {
							isEffective = false
						}
					}
				}
			}
			if !isEffective {
				if list[i].RecordDiagnosis != "" {
					list[i].RecordDiagnosis = "*** [授权已失效/脱敏] ***"
				}
				list[i].RecordDepartment = ""
			}
		}
	}

	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}
