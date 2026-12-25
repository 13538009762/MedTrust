package controller

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/service"
)

// CreateEncounterInitial 医生创建初诊记录与开具医技检查
func (ctrl *MedicalController) CreateEncounterInitial(c *gin.Context) {
	doctorID := c.GetUint64("user_id")
	var p service.CreateEncounterInitialParams
	if err := c.ShouldBindJSON(&p); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数解析失败: " + err.Error()})
		return
	}
	p.DoctorID = doctorID
	p.ClientIP = c.ClientIP()
	if p.PatientID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "缺少必要参数：患者ID"})
		return
	}

	record, orders, err := service.DefaultMedicalService.CreateEncounterInitial(p)
	if err != nil {
		if errors.Is(err, service.ErrEncounterEmptyExamItems) || errors.Is(err, service.ErrEncounterContradictoryParams) || errors.Is(err, service.ErrPatientNotFound) {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: err.Error()})
			return
		}
		if errors.Is(err, service.ErrEncounterDoctorDisabled) {
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: "所属医疗机构已停用或账号受限，暂停初诊接诊与开单"})
			return
		}
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		return
	}

	msg := "初诊就诊记录创建成功，待后续完善诊断并归档"
	if record != nil && record.Status == "COMPLETED" {
		msg = "就诊记录创建成功，已直接完成最终确诊并锚定至联盟链存证"
	} else if len(orders) > 0 {
		msg = "初诊就诊记录创建成功，已联动生成医技检查单"
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: msg,
		Data: gin.H{
			"record": record,
			"orders": orders,
		},
	})
}

// CompleteEncounterFinal 医生下达最终确诊并执行可信存证上链
func (ctrl *MedicalController) CompleteEncounterFinal(c *gin.Context) {
	recordID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || recordID == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的就诊记录ID"})
		return
	}
	doctorID := c.GetUint64("user_id")

	var p service.CompleteEncounterFinalParams
	if err := c.ShouldBindJSON(&p); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数解析失败: " + err.Error()})
		return
	}
	p.RecordID = recordID
	p.DoctorID = doctorID
	p.ClientIP = c.ClientIP()

	record, err := service.DefaultMedicalService.CompleteEncounterFinal(p)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrRecordNotFound):
			c.JSON(http.StatusNotFound, model.Response{Code: 404, Message: err.Error()})
		case errors.Is(err, service.ErrEncounterForbidden), errors.Is(err, service.ErrEncounterDoctorDisabled):
			c.JSON(http.StatusForbidden, model.Response{Code: 403, Message: err.Error()})
		case errors.Is(err, service.ErrEncounterAlreadyCompleted), errors.Is(err, service.ErrEncounterPendingExams):
			c.JSON(http.StatusConflict, model.Response{Code: 409, Message: err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: err.Error()})
		}
		return
	}

	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "就诊病历最终确诊已确认，可信存证上链与 IPFS 存储完成",
		Data:    record,
	})
}
