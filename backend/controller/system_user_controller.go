package controller

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/service"
)

type SystemController struct{}

var DefaultSystemController = &SystemController{}

func (ctrl *SystemController) ListUsers(c *gin.Context) {
	pageStr := strings.TrimSpace(c.Query("page"))
	pageSizeStr := strings.TrimSpace(c.Query("page_size"))
	hasPagination := pageStr != "" || pageSizeStr != ""
	page, _ := strconv.Atoi(pageStr)
	pageSize, _ := strconv.Atoi(pageSizeStr)

	users, total, outPage, outPageSize, roleCounts, err := service.DefaultSystemUserService.ListUsers(service.ListUsersParams{
		HasPagination: hasPagination,
		Page:          page,
		PageSize:      pageSize,
		RoleFilter:    strings.TrimSpace(c.Query("role")),
		StatusFilter:  strings.TrimSpace(c.Query("status")),
		Keyword:       strings.TrimSpace(c.Query("keyword")),
		IsAdmin:       c.GetString("role") == "admin",
	})
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}

	if hasPagination {
		c.JSON(http.StatusOK, model.Response{
			Code:    200,
			Message: "查询成功",
			Data: gin.H{
				"list":        users,
				"total":       total,
				"page":        outPage,
				"page_size":   outPageSize,
				"role_counts": roleCounts,
			},
		})
		return
	}
	c.JSON(http.StatusOK, model.Response{Code: 200, Message: "查询成功", Data: users})
}

type UpdateStatusReq struct {
	Status string `json:"status" binding:"required"` // NORMAL, RESTRICTED, DISABLED
}

func (ctrl *SystemController) UpdateUserStatus(c *gin.Context) {
	var req UpdateStatusReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误: 缺少或无效的 status 字段"})
		return
	}
	u, err := service.DefaultSystemUserService.UpdateUserStatus(c.GetUint64("user_id"), c.ClientIP(), c.Param("id"), req.Status)
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: fmt.Sprintf("用户 %s 账号状态已成功变更为 %s", u.Username, u.Status),
		Data: gin.H{
			"id":       u.ID,
			"user_no":  u.UserNo,
			"username": u.Username,
			"status":   u.Status,
		},
	})
}

type ResetPasswordReq struct {
	NewPassword string `json:"new_password"` // 若为空则系统自动生成安全随机密码
}

func (ctrl *SystemController) ResetUserPassword(c *gin.Context) {
	var req ResetPasswordReq
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "请求体 JSON 格式错误: " + err.Error()})
			return
		}
	}
	u, isRandomTemp, newPwd, err := service.DefaultSystemUserService.ResetUserPassword(c.GetUint64("user_id"), c.ClientIP(), c.Param("id"), req.NewPassword)
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}

	respData := gin.H{
		"user_id":  u.ID,
		"username": u.Username,
	}
	if isRandomTemp {
		respData["temp_password"] = newPwd
		respData["notice"] = "已生成临时随机密码，请妥善保管并及时通知该用户在首次登录时修改"
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: fmt.Sprintf("用户 %s 的登录密码已成功重置", u.Username),
		Data:    respData,
	})
}

type CreateUserDTO struct {
	Username     string `json:"username" binding:"required"`
	Password     string `json:"password"`
	UserNo       string `json:"user_no"`
	RealName     string `json:"real_name" binding:"required"`
	Role         string `json:"role" binding:"required"`
	HospitalID   uint64 `json:"hospital_id"`
	DepartmentID uint64 `json:"department_id"`
	Title        string `json:"title"`
	Phone        string `json:"phone"`
	IDCard       string `json:"id_card"`
	Status       string `json:"status"`
}

func (ctrl *SystemController) CreateUser(c *gin.Context) {
	var dto CreateUserDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数错误，请填写用户名、姓名和角色"})
		return
	}
	u, isRandomTemp, tempPwd, err := service.DefaultSystemUserService.CreateUser(c.GetUint64("user_id"), c.ClientIP(), service.CreateUserParams{
		Username:     dto.Username,
		Password:     dto.Password,
		UserNo:       dto.UserNo,
		RealName:     dto.RealName,
		Role:         dto.Role,
		HospitalID:   dto.HospitalID,
		DepartmentID: dto.DepartmentID,
		Title:        dto.Title,
		Phone:        dto.Phone,
		IDCard:       dto.IDCard,
		Status:       dto.Status,
	})
	if err != nil {
		respondServiceError(c, err, http.StatusBadRequest)
		return
	}

	respData := gin.H{"user": u}
	if isRandomTemp {
		respData["temp_password"] = tempPwd
		respData["notice"] = "已为新用户生成高强度临时随机初始密码，用户首次登录时必须修改密码"
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "用户创建成功",
		Data:    respData,
	})
}

type UpdateUserDTO struct {
	RealName     *string `json:"real_name"`
	HospitalID   *uint64 `json:"hospital_id"`
	DepartmentID *uint64 `json:"department_id"`
	Title        *string `json:"title"`
	Phone        *string `json:"phone"`
	IDCard       *string `json:"id_card"`
}

func (ctrl *SystemController) UpdateUser(c *gin.Context) {
	var dto UpdateUserDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, model.Response{Code: 400, Message: "参数格式错误: " + err.Error()})
		return
	}
	u, err := service.DefaultSystemUserService.UpdateUser(c.GetUint64("user_id"), c.ClientIP(), c.Param("id"), service.UpdateUserParams{
		RealName:     dto.RealName,
		HospitalID:   dto.HospitalID,
		DepartmentID: dto.DepartmentID,
		Title:        dto.Title,
		Phone:        dto.Phone,
		IDCard:       dto.IDCard,
	})
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: "用户资料更新成功",
		Data:    u,
	})
}

func (ctrl *SystemController) UnlockUser(c *gin.Context) {
	u, err := service.DefaultSystemUserService.UnlockUser(c.GetUint64("user_id"), c.ClientIP(), c.Param("id"))
	if err != nil {
		respondServiceError(c, err, http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, model.Response{
		Code:    200,
		Message: fmt.Sprintf("已解除用户 %s 的登录锁定", u.Username),
		Data: gin.H{
			"id":           u.ID,
			"user_no":      u.UserNo,
			"username":     u.Username,
			"locked_until": nil,
		},
	})
}
