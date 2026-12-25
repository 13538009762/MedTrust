package model

import "time"

// PatientEmergencyProfile 患者急救健康档案表 (patient_emergency_profiles)
// 记录血型、过敏史、慢病史、紧急联系人与电话，并保留最新编辑人完整身份快照
type PatientEmergencyProfile struct {
	ID                  uint64    `gorm:"primaryKey;autoIncrement" json:"id"`
	PatientID           uint64    `gorm:"uniqueIndex;not null" json:"patient_id"`
	BloodType           string    `gorm:"size:32;default:''" json:"blood_type"`
	Allergies           string    `gorm:"size:500;default:''" json:"allergies"`
	ChronicDiseases     string    `gorm:"size:500;default:''" json:"chronic_diseases"`
	EmergencyContact    string    `gorm:"size:64;default:''" json:"emergency_contact"`
	EmergencyPhone      string    `gorm:"size:32;default:''" json:"emergency_phone"`
	UpdatedByUserID     uint64    `gorm:"default:0;index" json:"updated_by_user_id"`
	UpdatedByName       string    `gorm:"size:64;default:''" json:"updated_by_name"`
	UpdatedByRole       string    `gorm:"size:20;default:''" json:"updated_by_role"` // patient, doctor
	UpdatedByTitle      string    `gorm:"size:50;default:''" json:"updated_by_title"`
	UpdatedByHospital   string    `gorm:"size:128;default:''" json:"updated_by_hospital"`
	UpdatedByDepartment string    `gorm:"size:64;default:''" json:"updated_by_department"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

func (PatientEmergencyProfile) TableName() string {
	return "patient_emergency_profiles"
}

// EmergencyProfileEditorDTO 急救档案最新编辑人身份快照
type EmergencyProfileEditorDTO struct {
	UserID     uint64 `json:"user_id"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	RoleLabel  string `json:"role_label"`
	Title      string `json:"title,omitempty"`
	Hospital   string `json:"hospital,omitempty"`
	Department string `json:"department,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

// UpdateEmergencyProfileRequest 更新患者急救健康档案入参
type UpdateEmergencyProfileRequest struct {
	BloodType        string `json:"blood_type"`
	Allergies        string `json:"allergies"`
	ChronicDiseases  string `json:"chronic_diseases"`
	EmergencyContact string `json:"emergency_contact"`
	EmergencyPhone   string `json:"emergency_phone"`
}
