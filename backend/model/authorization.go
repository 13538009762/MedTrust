package model

import (
	"time"
)

// Authorization 6. 患者自主授权策略表 (authorizations)
type Authorization struct {
	ID             uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	AuthNo         string    `gorm:"size:64;uniqueIndex" json:"auth_no"`
	PatientID      uint64    `gorm:"index:idx_patient_target;index:idx_auth_patient_status_time,priority:1" json:"patient_id"`
	AuthTargetType string    `gorm:"size:20;index:idx_patient_target;index:idx_auth_scope_target_status_time,priority:2;index:idx_auth_target_status,priority:1" json:"auth_target_type"` // DOCTOR, HOSPITAL, ALL_DOCTORS
	AuthTargetID   uint64    `gorm:"index:idx_patient_target;index:idx_auth_target_status,priority:2" json:"auth_target_id"`
	ScopeType      string    `gorm:"size:20;index:idx_auth_scope_target_status_time,priority:1" json:"scope_type"` // ALL, SINGLE
	RecordID       uint64    `gorm:"default:0;index:idx_auth_record_id" json:"record_id"`
	StartTime      time.Time `gorm:"index:idx_auth_patient_status_time,priority:3" json:"start_time"`
	EndTime        time.Time `gorm:"index:idx_auth_scope_target_status_time,priority:4;index:idx_auth_patient_status_time,priority:4" json:"end_time"`
	Status         string    `gorm:"size:32;default:'ACTIVE';index:idx_patient_target;index:idx_auth_scope_target_status_time,priority:3;index:idx_auth_patient_status_time,priority:2;index:idx_auth_target_status,priority:3" json:"status"` // ACTIVE, REVOKED, REVOKE_PENDING, FABRIC_REVOKED
	FabricTxID     string    `gorm:"size:128;default:''" json:"fabric_tx_id"`
	RevokeTxID     string    `gorm:"size:128;default:''" json:"revoke_tx_id,omitempty"`
	RevokeReason   string    `gorm:"size:255;default:''" json:"revoke_reason,omitempty"`
	RevokeError    string    `gorm:"size:255;default:''" json:"revoke_error,omitempty"`
	OperatorID     uint64    `gorm:"default:0" json:"operator_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`

	// 辅助展示
	ChainPending       bool   `gorm:"-" json:"chain_pending,omitempty"`
	TargetName         string `gorm:"-" json:"target_name,omitempty"`
	RecordNo           string `gorm:"-" json:"record_no,omitempty"`
	RecordHospitalName string `gorm:"-" json:"record_hospital_name,omitempty"`
	RecordDiagnosis    string `gorm:"-" json:"record_diagnosis,omitempty"`
	RecordDepartment   string `gorm:"-" json:"record_department,omitempty"`
}

func (Authorization) TableName() string {
	return "authorizations"
}

// IsActiveAt 统一判定授权策略在 now 时刻是否处于有效激活状态：
//   - Status 为 "ACTIVE"（或内存构造未显式填充时为空串）；
//   - 若设置 StartTime，须满足 StartTime <= now；
//   - 若设置 EndTime，须满足 EndTime > now；
//   - 对非 PRIVATE 授权，EndTime 为零值一律视为无效/过期，避免缺失截止时间造成永久放行。
func (a Authorization) IsActiveAt(now time.Time) bool {
	if a.Status != "" && a.Status != "ACTIVE" {
		return false
	}
	if !a.StartTime.IsZero() && a.StartTime.After(now) {
		return false
	}
	if a.EndTime.IsZero() {
		return a.AuthTargetType == "PRIVATE"
	}
	return a.EndTime.After(now)
}

// AccessRequest 7. 跨机构常规访问申请与风险决策表 (access_requests)
type AccessRequest struct {
	ID               uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	RequestNo        string    `gorm:"size:64;uniqueIndex" json:"request_no"`
	DoctorID         uint64    `gorm:"index:idx_doctor_patient" json:"doctor_id"`
	PatientID        uint64    `gorm:"index:idx_doctor_patient;index:idx_req_patient_status_time,priority:1" json:"patient_id"`
	RecordID         uint64    `json:"record_id"`
	SourceHospitalID uint64    `json:"source_hospital_id"`
	TargetHospitalID uint64    `json:"target_hospital_id"`
	Purpose          string    `gorm:"size:255" json:"purpose"`
	RiskScore        int       `gorm:"default:0" json:"risk_score"`
	RiskLevel        string    `gorm:"size:20;default:'LOW'" json:"risk_level"` // LOW, MEDIUM, HIGH
	RiskDetail       string    `gorm:"size:512;default:''" json:"risk_detail"`
	Decision         string    `gorm:"size:40" json:"decision"` // ALLOWED, PENDING_CONFIRM, REJECTED, REQUIRE_SUPERVISOR_APPROVAL
	Status           string    `gorm:"size:20;default:'PENDING';index:idx_req_patient_status_time,priority:2;index:idx_req_status_expire,priority:1" json:"status"` // PENDING, APPROVED, REJECTED
	ScopeType        string    `gorm:"size:20;default:'SINGLE'" json:"scope_type"`
	Days             int       `gorm:"default:7" json:"days"`
	ExpireAt         time.Time `gorm:"index;index:idx_req_status_expire,priority:2" json:"expire_at"`
	CreatedAt        time.Time `gorm:"index:idx_req_patient_status_time,priority:3" json:"created_at"`

	// 辅助展示
	DoctorName          string `gorm:"-" json:"doctor_name,omitempty"`
	DoctorHospitalName  string `gorm:"-" json:"doctor_hospital_name,omitempty"`
	DoctorTitle         string `gorm:"-" json:"doctor_title,omitempty"`
	RecordNo            string `gorm:"-" json:"record_no,omitempty"`
	PatientName         string `gorm:"-" json:"patient_name,omitempty"`
	RecordDiagnosis     string `gorm:"-" json:"record_diagnosis,omitempty"`
	RecordDepartment    string `gorm:"-" json:"record_department,omitempty"`
	RecordHospitalName  string `gorm:"-" json:"record_hospital_name,omitempty"`
	RecordEncounterType string `gorm:"-" json:"record_encounter_type,omitempty"`
	RecordCreatedAt     string `gorm:"-" json:"record_created_at,omitempty"`
	Deduplicated        bool   `gorm:"-" json:"deduplicated,omitempty"`
}

func (AccessRequest) TableName() string {
	return "access_requests"
}
