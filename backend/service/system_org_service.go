package service

import (
	"fmt"
	"strings"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

type SystemOrgService struct{}

var DefaultSystemOrgService = &SystemOrgService{}

// ListHospitals 获取医疗机构列表（患者仅可见启用机构）。
func (s *SystemOrgService) ListHospitals(role string) ([]model.Hospital, error) {
	list, err := repository.DefaultHospitalRepository.ListHospitals()
	if err != nil {
		return nil, err
	}
	if role == "patient" {
		filtered := make([]model.Hospital, 0, len(list))
		for _, h := range list {
			if h.Status == 1 {
				filtered = append(filtered, h)
			}
		}
		list = filtered
	}
	return list, nil
}

// ListDepartments 获取科室列表。
func (s *SystemOrgService) ListDepartments(hospID uint64) ([]model.Department, error) {
	return repository.DefaultHospitalRepository.ListDepartments(hospID)
}

// ListDoctors 获取脱敏后的医生目录（患者视角仅可见 NORMAL 且所属医院启用的医生）。
func (s *SystemOrgService) ListDoctors(hospID uint64, role string) ([]model.User, error) {
	doctors, err := repository.DefaultUserRepository.ListDoctors("", hospID)
	if err != nil {
		return nil, err
	}
	isPatientCaller := role == "patient"

	hospIDs := make([]uint64, 0, len(doctors))
	deptIDs := make([]uint64, 0, len(doctors))
	for i := range doctors {
		doctors[i].IDCard = maskIDCardService(doctors[i].IDCard)
		doctors[i].Phone = maskPhoneService(doctors[i].Phone)
		doctors[i].PasswordHash = ""
		doctors[i].MedicalKey = ""
		doctors[i].MedicalKeyHash = ""
		if doctors[i].HospitalID > 0 {
			hospIDs = append(hospIDs, doctors[i].HospitalID)
		}
		if doctors[i].DepartmentID > 0 {
			deptIDs = append(deptIDs, doctors[i].DepartmentID)
		}
	}
	hospMap := loadHospitalsMapBatchService(hospIDs)
	deptMap := loadDepartmentsMapBatchService(deptIDs)
	filtered := make([]model.User, 0, len(doctors))
	for i := range doctors {
		h, hasHosp := hospMap[doctors[i].HospitalID]
		if hasHosp {
			doctors[i].HospitalName = h.Name
		}
		if d, ok := deptMap[doctors[i].DepartmentID]; ok {
			doctors[i].DepartmentName = d.Name
		}
		if isPatientCaller {
			if doctors[i].Status != "NORMAL" {
				continue
			}
			if doctors[i].HospitalID > 0 && hasHosp && h.Status == 0 {
				continue
			}
		}
		filtered = append(filtered, doctors[i])
	}
	return filtered, nil
}

// GetBlockchainStatus 聚合区块链网络与 IPFS 节点运行状态。
func (s *SystemOrgService) GetBlockchainStatus() blockchain.BlockchainStatusDTO {
	var status blockchain.BlockchainStatusDTO
	if blockchain.DefaultService != nil {
		status = blockchain.DefaultService.GetBlockchainStatus()
	} else {
		status = blockchain.BlockchainStatusDTO{
			Mode:      "offline",
			Connected: false,
			Message:   "区块链存证服务未初始化或暂不可用",
		}
	}
	if _, dbMaxBlock := repository.DefaultAuditRepository.GetBlockchainTxStats(); dbMaxBlock > status.LatestBlock {
		status.LatestBlock = dbMaxBlock
	}
	if DefaultMedicalService != nil {
		if ipfsSvc := DefaultMedicalService.GetIPFSService(); ipfsSvc != nil {
			ipfsMode, ipfsConn, ipfsMsg := ipfsSvc.Status()
			status.IPFSMode = ipfsMode
			status.IPFSConnected = &ipfsConn
			status.IPFSMessage = ipfsMsg
		}
	}
	return status
}

// CreateHospital 创建医疗机构。
func (s *SystemOrgService) CreateHospital(callerID uint64, clientIP, hospitalNo, name, level, address string) (*model.Hospital, error) {
	hospitalNo = strings.TrimSpace(hospitalNo)
	name = strings.TrimSpace(name)
	if hospitalNo == "" || name == "" {
		return nil, newServiceError(400, "机构代码与机构名称不能为空")
	}
	if _, err := repository.DefaultHospitalRepository.FindByHospitalNo(hospitalNo); err == nil {
		return nil, newServiceError(409, "机构代码已存在，请勿重复添加")
	}
	level = strings.TrimSpace(level)
	if level == "" {
		level = "三甲"
	}
	h := model.Hospital{
		HospitalNo: hospitalNo,
		Name:       name,
		Level:      level,
		Address:    strings.TrimSpace(address),
		Status:     1,
		CreatedAt:  time.Now(),
	}
	if err := repository.DefaultHospitalRepository.CreateHospital(&h); err != nil {
		return nil, newServiceError(500, "创建医疗机构失败: "+err.Error())
	}
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "CREATE_HOSPITAL", "HOSPITAL", h.HospitalNo, h.ID, "SUCCESS", "LOW", clientIP)
	}
	return &h, nil
}

// UpdateHospital 更新医疗机构信息。
func (s *SystemOrgService) UpdateHospital(callerID uint64, clientIP string, id uint64, name, level, address string) (*model.Hospital, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, newServiceError(400, "机构名称不能为空")
	}
	if _, err := repository.DefaultHospitalRepository.FindByID(id); err != nil {
		return nil, newServiceError(404, "医疗机构不存在")
	}
	updates := map[string]interface{}{"name": name}
	if level != "" {
		updates["level"] = strings.TrimSpace(level)
	}
	if address != "" {
		updates["address"] = strings.TrimSpace(address)
	}
	updatedH, err := repository.DefaultHospitalRepository.UpdateHospital(id, updates)
	if err != nil {
		return nil, newServiceError(500, "更新医疗机构失败: "+err.Error())
	}
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "UPDATE_HOSPITAL", "HOSPITAL", updatedH.HospitalNo, updatedH.ID, "SUCCESS", "LOW", clientIP)
	}
	return updatedH, nil
}

// UpdateHospitalStatus 更新医疗机构启停状态。
func (s *SystemOrgService) UpdateHospitalStatus(callerID uint64, clientIP string, id uint64, newStatus int8) (*model.Hospital, error) {
	h, err := repository.DefaultHospitalRepository.FindByID(id)
	if err != nil {
		return nil, newServiceError(404, "医疗机构不存在")
	}
	if err := repository.DefaultHospitalRepository.UpdateHospitalStatus(h.ID, newStatus); err != nil {
		return nil, newServiceError(500, "更新机构状态失败: "+err.Error())
	}
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "UPDATE_HOSPITAL_STATUS", "HOSPITAL", h.HospitalNo, h.ID, "SUCCESS", "LOW", clientIP)
	}
	h.Status = newStatus
	return h, nil
}

// CreateDepartment 创建科室。
func (s *SystemOrgService) CreateDepartment(callerID uint64, clientIP string, hospitalID uint64, deptNo, name, description string) (*model.Department, error) {
	deptNo = strings.TrimSpace(deptNo)
	name = strings.TrimSpace(name)
	if deptNo == "" || name == "" || hospitalID == 0 {
		return nil, newServiceError(400, "科室代码、所属机构与科室名称均不能为空")
	}
	if _, err := repository.DefaultHospitalRepository.FindByID(hospitalID); err != nil {
		return nil, newServiceError(404, "指定的所属医疗机构不存在")
	}
	if _, err := repository.DefaultHospitalRepository.FindDepartmentByHospAndNo(hospitalID, deptNo); err == nil {
		return nil, newServiceError(409, "该机构下已存在相同科室代码，请勿重复创建")
	}
	if _, err := repository.DefaultHospitalRepository.FindDepartmentByHospAndName(hospitalID, name, 0); err == nil {
		return nil, newServiceError(409, "该机构下已存在同名科室，请勿重复创建")
	}
	dept := model.Department{
		DeptNo:      deptNo,
		HospitalID:  hospitalID,
		Name:        name,
		Description: strings.TrimSpace(description),
		CreatedAt:   time.Now(),
	}
	if err := repository.DefaultHospitalRepository.CreateDepartment(&dept); err != nil {
		return nil, newServiceError(500, "创建科室失败: "+err.Error())
	}
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "CREATE_DEPARTMENT", "DEPARTMENT", dept.DeptNo, dept.HospitalID, "SUCCESS", "LOW", clientIP)
	}
	return &dept, nil
}

// UpdateDepartment 更新科室信息。
func (s *SystemOrgService) UpdateDepartment(callerID uint64, clientIP string, id uint64, name, description string) (*model.Department, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, newServiceError(400, "科室名称不能为空")
	}
	dept, err := repository.DefaultHospitalRepository.FindDepartmentByID(id)
	if err != nil {
		return nil, newServiceError(404, "科室不存在")
	}
	if _, dupErr := repository.DefaultHospitalRepository.FindDepartmentByHospAndName(dept.HospitalID, name, dept.ID); dupErr == nil {
		return nil, newServiceError(409, "该机构下已存在同名科室，请更换科室名称")
	}
	updates := map[string]interface{}{
		"name":        name,
		"description": strings.TrimSpace(description),
	}
	updatedDept, err := repository.DefaultHospitalRepository.UpdateDepartment(id, updates)
	if err != nil {
		return nil, newServiceError(500, "更新科室失败: "+err.Error())
	}
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "UPDATE_DEPARTMENT", "DEPARTMENT", updatedDept.DeptNo, updatedDept.HospitalID, "SUCCESS", "LOW", clientIP)
	}
	return updatedDept, nil
}

// DeleteDepartment 执行 Fail-Closed 级联校验后删除科室。
func (s *SystemOrgService) DeleteDepartment(callerID uint64, clientIP string, id uint64) error {
	dept, err := repository.DefaultHospitalRepository.FindDepartmentByID(id)
	if err != nil {
		return newServiceError(404, "科室不存在")
	}
	userCount, cntUserErr := repository.DefaultHospitalRepository.CountUsersByDepartment(dept.ID)
	if cntUserErr != nil {
		return newServiceError(500, "核验科室关联人员失败，已拒绝删除")
	}
	if userCount > 0 {
		return newServiceError(409, fmt.Sprintf("该科室下尚有关联的 %d 位医生/医护人员，禁止删除", userCount))
	}
	recordCount, cntRecErr := repository.DefaultHospitalRepository.CountRecordsByDepartment(dept.ID)
	if cntRecErr != nil {
		return newServiceError(500, "核验科室关联历史病历失败，已拒绝删除")
	}
	if recordCount > 0 {
		return newServiceError(409, fmt.Sprintf("该科室已产生 %d 份历史诊疗病历档案，禁止直接删除", recordCount))
	}
	if err := repository.DefaultHospitalRepository.DeleteDepartment(dept.ID); err != nil {
		return newServiceError(500, "删除科室失败: "+err.Error())
	}
	if DefaultAuditService != nil {
		DefaultAuditService.Log(callerID, "DELETE_DEPARTMENT", "DEPARTMENT", dept.DeptNo, dept.HospitalID, "SUCCESS", "LOW", clientIP)
	}
	return nil
}
