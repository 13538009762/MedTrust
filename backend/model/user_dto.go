package model

import "time"

// UserDTO 对外安全用户投影（白名单字段，物理剔除 PasswordHash/MedicalKey/MedicalKeyHash/PasswordChangedAtNs/FailedLoginCount）
type UserDTO struct {
	ID                uint64     `json:"id"`
	UserNo            string     `json:"user_no"`
	Username          string     `json:"username"`
	RealName          string     `json:"real_name"`
	Role              string     `json:"role"`
	HospitalID        uint64     `json:"hospital_id"`
	DepartmentID      uint64     `json:"department_id"`
	Title             string     `json:"title"`
	Phone             string     `json:"phone"`
	IDCard            string     `json:"id_card"`
	Avatar            string     `json:"avatar"`
	MustChangePwd     bool       `json:"must_change_pwd"`
	LockedUntil       *time.Time `json:"locked_until,omitempty"`
	Status            string     `json:"status"`
	DeactivatedReason string     `json:"deactivated_reason,omitempty"`
	DeactivatedAt     *time.Time `json:"deactivated_at,omitempty"`
	DeactivationNote  string     `json:"deactivation_note,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`

	HasMedicalKey          bool                       `json:"has_medical_key"`
	HospitalNo             string                     `json:"hospital_no,omitempty"`
	HospitalName           string                     `json:"hospital_name,omitempty"`
	HospitalStatus         *int8                      `json:"hospital_status,omitempty"`
	DepartmentName         string                     `json:"department_name,omitempty"`
	InfectionAlert         *InfectionRiskAlert        `json:"infection_alert,omitempty"`
	Gender                 string                     `json:"gender,omitempty"`
	Age                    int                        `json:"age,omitempty"`
	BloodType              string                     `json:"blood_type,omitempty"`
	Allergies              string                     `json:"allergies,omitempty"`
	HasAllergies           bool                       `json:"has_allergies"`
	EmergencyContact       string                     `json:"emergency_contact,omitempty"`
	EmergencyPhone         string                     `json:"emergency_phone,omitempty"`
	ChronicDiseases        string                     `json:"chronic_diseases,omitempty"`
	LatestVitalSigns       string                     `json:"latest_vital_signs,omitempty"`
	EmergencyProfileEditor *EmergencyProfileEditorDTO `json:"emergency_profile_editor,omitempty"`
	DerivedChronicDiseases []string                   `json:"derived_chronic_diseases,omitempty"`
	DerivedAllergyClues    []string                   `json:"derived_allergy_clues,omitempty"`
}

// UserDTOOptions 控制对外用户投影的脱敏策略
type UserDTOOptions struct {
	MaskPII    bool
	MaskIDCard func(string) string
	MaskPhone  func(string) string
}

// NewUserDTO 将领域实体 User 转换为安全白名单 UserDTO，杜绝敏感字段漏清。
func NewUserDTO(u *User, opts UserDTOOptions) UserDTO {
	if u == nil {
		return UserDTO{}
	}
	idCard := u.IDCard
	phone := u.Phone
	if opts.MaskPII {
		if opts.MaskIDCard != nil {
			idCard = opts.MaskIDCard(idCard)
		}
		if opts.MaskPhone != nil {
			phone = opts.MaskPhone(phone)
		}
	}
	return UserDTO{
		ID:                     u.ID,
		UserNo:                 u.UserNo,
		Username:               u.Username,
		RealName:               u.RealName,
		Role:                   u.Role,
		HospitalID:             u.HospitalID,
		DepartmentID:           u.DepartmentID,
		Title:                  u.Title,
		Phone:                  phone,
		IDCard:                 idCard,
		Avatar:                 u.Avatar,
		MustChangePwd:          u.MustChangePwd,
		LockedUntil:            u.LockedUntil,
		Status:                 u.Status,
		DeactivatedReason:      u.DeactivatedReason,
		DeactivatedAt:          u.DeactivatedAt,
		DeactivationNote:       u.DeactivationNote,
		CreatedAt:              u.CreatedAt,
		UpdatedAt:              u.UpdatedAt,
		HasMedicalKey:          u.HasMedicalKey || u.MedicalKeyHash != "" || u.MedicalKey != "",
		HospitalNo:             u.HospitalNo,
		HospitalName:           u.HospitalName,
		HospitalStatus:         u.HospitalStatus,
		DepartmentName:         u.DepartmentName,
		InfectionAlert:         u.InfectionAlert,
		Gender:                 u.Gender,
		Age:                    u.Age,
		BloodType:              u.BloodType,
		Allergies:              u.Allergies,
		HasAllergies:           u.HasAllergies,
		EmergencyContact:       u.EmergencyContact,
		EmergencyPhone:         u.EmergencyPhone,
		ChronicDiseases:        u.ChronicDiseases,
		LatestVitalSigns:       u.LatestVitalSigns,
		EmergencyProfileEditor: u.EmergencyProfileEditor,
		DerivedChronicDiseases: u.DerivedChronicDiseases,
		DerivedAllergyClues:    u.DerivedAllergyClues,
	}
}
