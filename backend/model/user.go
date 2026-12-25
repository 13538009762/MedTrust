package model

import (
	"time"
)

// User 1. 用户核心信息表 (users)
type User struct {
	ID               uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	UserNo           string     `gorm:"size:64;uniqueIndex" json:"user_no"`
	Username         string     `gorm:"size:50;uniqueIndex" json:"username"`
	PasswordHash     string     `gorm:"size:255" json:"-"`
	RealName         string     `gorm:"size:50" json:"real_name"`
	Role             string     `gorm:"size:20;index:idx_user_role_hosp,priority:1" json:"role"` // doctor, technician, patient, admin, supervisor
	HospitalID       uint64     `gorm:"default:0;index:idx_hosp_dept;index:idx_user_role_hosp,priority:2" json:"hospital_id"`
	DepartmentID     uint64     `gorm:"default:0;index:idx_hosp_dept" json:"department_id"`
	Title            string     `gorm:"size:50;default:''" json:"title"`
	Phone            string     `gorm:"size:20;default:''" json:"phone"`
	IDCard           string     `gorm:"size:20;default:'';index:idx_user_id_card" json:"id_card"`
	Avatar           string     `gorm:"type:longtext" json:"avatar"`
	MedicalKey       string     `gorm:"size:64;default:''" json:"-"`
	MedicalKeyHash   string     `gorm:"size:128;default:''" json:"-"`
	MustChangePwd       bool       `gorm:"default:false" json:"must_change_pwd"`
	PasswordChangedAtNs int64      `gorm:"default:0" json:"-"`
	FailedLoginCount    int        `gorm:"default:0" json:"-"`
	LockedUntil      *time.Time `json:"locked_until,omitempty"`
	Status            string     `gorm:"size:20;default:'NORMAL'" json:"status"` // NORMAL, RESTRICTED, DISABLED
	DeactivatedReason string     `gorm:"size:64;default:'';index" json:"deactivated_reason,omitempty"` // "", "RESIGNED", "ADMIN_DISABLED"
	DeactivatedAt     *time.Time `json:"deactivated_at,omitempty"`
	DeactivationNote  string     `gorm:"size:255;default:''" json:"deactivation_note,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`

	// 辅助关联展示字段
	HasMedicalKey    bool                `gorm:"-" json:"has_medical_key"`
	HospitalNo       string              `gorm:"-" json:"hospital_no,omitempty"`
	HospitalName     string              `gorm:"-" json:"hospital_name,omitempty"`
	HospitalStatus   *int8               `gorm:"-" json:"hospital_status,omitempty"`
	DepartmentName   string              `gorm:"-" json:"department_name,omitempty"`
	InfectionAlert   *InfectionRiskAlert `gorm:"-" json:"infection_alert,omitempty"`
	Gender           string              `gorm:"-" json:"gender,omitempty"`
	Age              int                 `gorm:"-" json:"age,omitempty"`
	BloodType        string              `gorm:"-" json:"blood_type,omitempty"`
	Allergies        string              `gorm:"-" json:"allergies,omitempty"`
	HasAllergies     bool                `gorm:"-" json:"has_allergies"`
	EmergencyContact string              `gorm:"-" json:"emergency_contact,omitempty"`
	EmergencyPhone   string              `gorm:"-" json:"emergency_phone,omitempty"`
	ChronicDiseases        string                     `gorm:"-" json:"chronic_diseases,omitempty"`
	LatestVitalSigns       string                     `gorm:"-" json:"latest_vital_signs,omitempty"`
	EmergencyProfileEditor *EmergencyProfileEditorDTO `gorm:"-" json:"emergency_profile_editor,omitempty"`
	DerivedChronicDiseases []string                   `gorm:"-" json:"derived_chronic_diseases,omitempty"`
	DerivedAllergyClues    []string                   `gorm:"-" json:"derived_allergy_clues,omitempty"`
}

func (User) TableName() string {
	return "users"
}
