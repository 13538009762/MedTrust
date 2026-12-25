package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/service"
)

func respondServiceError(c *gin.Context, err error, fallbackStatus int) {
	var svcErr *service.ServiceError
	if errors.As(err, &svcErr) {
		c.JSON(svcErr.HTTPStatus, model.Response{Code: svcErr.Code, Message: svcErr.Message})
		return
	}
	c.JSON(fallbackStatus, model.Response{Code: fallbackStatus, Message: err.Error()})
}

func (ctrl *SystemController) ListHospitals(c *gin.Context) {
	list, err := service.DefaultSystemOrgService.ListHospitals(c.GetString("role"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询医疗机构列表失败，请稍后重试"})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}

func (ctrl *SystemController) ListDepartments(c *gin.Context) {
	hospID, _ := strconv.ParseUint(c.Query("hospital_id"), 10, 64)
	list, err := service.DefaultSystemOrgService.ListDepartments(hospID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询科室列表失败，请稍后重试"})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: list})
}

func (ctrl *SystemController) ListDoctors(c *gin.Context) {
	hospID, _ := strconv.ParseUint(c.Query("hospital_id"), 10, 64)
	doctors, err := service.DefaultSystemOrgService.ListDoctors(hospID, c.GetString("role"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, model.Response{Code: 500, Message: "查询医生目录失败，请稍后重试"})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: doctors})
}

func (ctrl *SystemController) GetBlockchainStatus(c *gin.Context) {
	c.JSON(http.StatusOK, model.Response{
		Code:    http.StatusOK,
		Message: "success",
		Data:    service.DefaultSystemOrgService.GetBlockchainStatus(),
	})
}

type CreateHospitalDTO struct {
	HospitalNo string `json:"hospital_no" binding:"required"`
	Name       string `json:"name" binding:"required"`
	Level      string `json:"level"`
	Address    string `json:"address"`
}

type UpdateHospitalDTO struct {
	Name    string `json:"name" binding:"required"`
	Level   string `json:"level"`
	Address string `json:"address"`
}

type UpdateHospitalStatusDTO struct {
	Status *int8 `json:"status" binding:"required"`
}

type CreateDepartmentDTO struct {
	DeptNo      string `json:"dept_no" binding:"required"`
	HospitalID  uint64 `json:"hospital_id" binding:"required"`
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
}

type UpdateDepartmentDTO struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
}

func (ctrl *SystemController) CreateHospital(c *gin.Context) {
	var req CreateHospitalDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 机构代码和机构名称为必填项"})
		return
	}
	h, err := service.DefaultSystemOrgService.CreateHospital(c.GetUint64("user_id"), c.ClientIP(), req.HospitalNo, req.Name, req.Level, req.Address)
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "医疗机构接入成功", Data: h})
}

func (ctrl *SystemController) UpdateHospital(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的机构ID"})
		return
	}
	var req UpdateHospitalDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 机构名称为必填项"})
		return
	}
	h, err := service.DefaultSystemOrgService.UpdateHospital(c.GetUint64("user_id"), c.ClientIP(), id, req.Name, req.Level, req.Address)
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "机构信息更新成功", Data: h})
}

func (ctrl *SystemController) UpdateHospitalStatus(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的机构ID"})
		return
	}
	var req UpdateHospitalStatusDTO
	if err := c.ShouldBindJSON(&req); err != nil || req.Status == nil || (*req.Status != 0 && *req.Status != 1) {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 状态值仅支持 0(停用) 或 1(正常)"})
		return
	}
	h, err := service.DefaultSystemOrgService.UpdateHospitalStatus(c.GetUint64("user_id"), c.ClientIP(), id, *req.Status)
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: fmt.Sprintf("机构状态已成功更新为 %d", *req.Status),
		Data: gin.H{
			"id":          h.ID,
			"hospital_no": h.HospitalNo,
			"status":      *req.Status,
		},
	})
}

func (ctrl *SystemController) CreateDepartment(c *gin.Context) {
	var req CreateDepartmentDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 科室代码、所属机构及科室名称为必填项"})
		return
	}
	dept, err := service.DefaultSystemOrgService.CreateDepartment(c.GetUint64("user_id"), c.ClientIP(), req.HospitalID, req.DeptNo, req.Name, req.Description)
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "科室创建成功", Data: dept})
}

func (ctrl *SystemController) UpdateDepartment(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的科室ID"})
		return
	}
	var req UpdateDepartmentDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 科室名称为必填项"})
		return
	}
	dept, err := service.DefaultSystemOrgService.UpdateDepartment(c.GetUint64("user_id"), c.ClientIP(), id, req.Name, req.Description)
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "科室信息更新成功", Data: dept})
}

func (ctrl *SystemController) DeleteDepartment(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "无效的科室ID"})
		return
	}
	if err := service.DefaultSystemOrgService.DeleteDepartment(c.GetUint64("user_id"), c.ClientIP(), id); err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "科室删除成功"})
}
