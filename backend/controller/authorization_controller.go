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
	if req.AuthTargetType != "ALL_DOCTORS" && req.AuthTargetType != "PRIVATE" && req.AuthTargetID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "请选择具体的授权目标医生或医疗机构"})
		return
	}
	if req.ScopeType == "SINGLE" {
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
	}

	if req.Days > 0 {
		if req.Days > service.MaxAuthDays {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: fmt.Sprintf("授权有效天数超过上限（最多 %d 天），请缩短授权窗口", service.MaxAuthDays)})
			return
		}
		req.StartTime = time.Now()
		req.EndTime = req.StartTime.Add(time.Duration(req.Days) * 24 * time.Hour)
	} else {
		if req.StartTime.IsZero() {
			req.StartTime = time.Now()
		}
		if req.EndTime.IsZero() {
			// 未指定窗口时默认授予，但同样不得超过统一上限
			req.EndTime = time.Now().Add(time.Duration(service.MaxAuthDays) * 24 * time.Hour)
		}
	}
	// 显式指定 EndTime 的路径也要受上限约束（EndTime 由 Days 派生时必然已合规）
	if !req.EndTime.IsZero() && req.EndTime.Sub(time.Now()) > time.Duration(service.MaxAuthDays)*24*time.Hour {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: fmt.Sprintf("授权截止时间超过上限（自现在起最多 %d 天），请缩短授权窗口", service.MaxAuthDays)})
		return
	}

	randBytes := make([]byte, 3)
	_, _ = rand.Read(randBytes)
	authNo := fmt.Sprintf("AUTH%s%s", time.Now().Format("20060102"), hex.EncodeToString(randBytes))

	txID, _, chainErr := service.CommitAssetWithCompensation("AUTHORIZATION", authNo, map[string]interface{}{
		"auth_no":     authNo,
		"patient_id":  patientID,
		"target_type": req.AuthTargetType,
		"target_id":   req.AuthTargetID,
		"scope":       req.ScopeType,
		"record_id":   req.RecordID,
		"status":      "ACTIVE",
		"timestamp":   time.Now().Format(time.RFC3339),
	})
	if chainErr != nil {
		service.AuditChainAnchoringPending(patientID, "GRANT_AUTH", "AUTH", authNo, 0, chainErr)
	}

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
		FabricTxID:     txID,
		CreatedAt:      time.Now(),
	}
	if err := repository.DefaultAuthPolicyRepository.CreateAuthorization(&auth); err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "授权策略写入数据库失败"})
		return
	}

	service.DefaultAuditService.Log(patientID, "AUTHORIZE", "AUTH", authNo, 0, "SUCCESS", "LOW", c.ClientIP())
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "授权策略建立并上链成功", Data: auth})
}

func (ctrl *AccessController) ListAuthorizations(c *gin.Context) {
	patientID := c.GetUint64("user_id")
	role := c.GetString("role")

	statusFilter := strings.ToUpper(strings.TrimSpace(c.Query("status")))

	// WP-03: RBAC + 行级租户过滤
	var list []model.Authorization
	switch role {
	case "patient":
		list, _ = repository.DefaultAuthPolicyRepository.ListAuthorizations(patientID, statusFilter)
	case "doctor":
		doctorHospID := c.GetUint64("hospital_id")
		if doctorHospID == 0 {
			if doc, dErr := repository.DefaultUserRepository.FindByID(patientID); dErr == nil && doc != nil {
				doctorHospID = doc.HospitalID
			}
		}
		list, _ = repository.DefaultAuthPolicyRepository.ListAuthorizationsForDoctor(patientID, doctorHospID, statusFilter)
	case "supervisor":
		// 监管全局审计视图
		list, _ = repository.DefaultAuthPolicyRepository.ListAuthorizations(0, statusFilter)
	default:
		c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "权限拦截：系统管理员按临床隐私隔离原则禁止调阅患者授权策略"})
		return
	}

	docIDs := make([]uint64, 0, len(list))
	hospIDs := make([]uint64, 0, len(list))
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
		}

		if list[i].RecordID > 0 {
			if rec, ok := recMap[list[i].RecordID]; ok {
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
		docRestrictedOrDisabled := false
		if docStatus, dErr := repository.DefaultUserRepository.FindUserStatusByID(patientID); dErr == nil {
			if docStatus == "RESTRICTED" || docStatus == "DISABLED" {
				docRestrictedOrDisabled = true
			}
		} else if !repository.IsRecordNotFound(dErr) {
			docRestrictedOrDisabled = true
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
			isEffective := !docRestrictedOrDisabled &&
				list[i].Status == "ACTIVE" &&
				(list[i].StartTime.IsZero() || !now.Before(list[i].StartTime)) &&
				(list[i].EndTime.IsZero() || list[i].EndTime.After(now))
			if isEffective {
				if priv, hasPriv := latestPrivByRecord[list[i].RecordID]; hasPriv {
					if !repository.IsAuthorizationNewerThan(list[i], priv) ||
						list[i].AuthTargetType == "ALL_DOCTORS" ||
						list[i].AuthTargetType == "HOSPITAL" {
						isEffective = false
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
