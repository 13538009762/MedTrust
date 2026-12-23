package model

import (
	"time"
)

// OffboardingWorkloadSummary 离职注销前待交接工作量与历史档案留存统计
type OffboardingWorkloadSummary struct {
	PendingEncounters     int64 `json:"pending_encounters"`
	PendingExamOrders     int64 `json:"pending_exam_orders"`
	ActiveAuthorizations  int64 `json:"active_authorizations"`
	PendingAccessRequests int64 `json:"pending_access_requests"`
	HistoricalRecords     int64 `json:"historical_records"`
}

// AccountChangeRequest 执业/监管账号实名信息变更与离职注销审批工单表 (account_change_requests)
type AccountChangeRequest struct {
	ID            uint64     `gorm:"primaryKey;autoIncrement" json:"id"`
	RequestNo     string     `gorm:"size:64;uniqueIndex" json:"request_no"`
	UserID        uint64     `gorm:"index:idx_acr_user_status,priority:1;index" json:"user_id"`
	UserRole      string     `gorm:"size:20;default:''" json:"user_role"`
	HospitalID    uint64     `gorm:"default:0;index" json:"hospital_id"`
	RequestType   string     `gorm:"size:32;index" json:"request_type"` // IDENTITY_UPDATE, RESIGNATION_DEACTIVATE
	OldRealName   string     `gorm:"size:50;default:''" json:"old_real_name"`
	NewRealName   string     `gorm:"size:50;default:''" json:"new_real_name"`
	OldIDCard     string     `gorm:"size:20;default:''" json:"old_id_card"`
	NewIDCard     string     `gorm:"size:20;default:''" json:"new_id_card"`
	Reason        string     `gorm:"size:500;default:''" json:"reason"`
	ProofNote     string     `gorm:"size:255;default:''" json:"proof_note"`
	HandoverNote  string     `gorm:"size:500;default:''" json:"handover_note"`
	Status        string     `gorm:"size:20;default:'PENDING';index:idx_acr_user_status,priority:2;index:idx_acr_status_created,priority:1" json:"status"` // PENDING, APPROVED, REJECTED, CANCELLED
	ReviewerID    uint64     `gorm:"default:0" json:"reviewer_id"`
	ReviewerName  string     `gorm:"size:50;default:''" json:"reviewer_name"`
	ReviewComment string     `gorm:"size:500;default:''" json:"review_comment"`
	ReviewedAt    *time.Time `json:"reviewed_at,omitempty"`
	FabricTxID    string     `gorm:"size:128;default:''" json:"fabric_tx_id,omitempty"`
	CreatedAt     time.Time  `gorm:"index:idx_acr_status_created,priority:2" json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	// 非持久化关联展示字段
	Username           string                      `gorm:"-" json:"username,omitempty"`
	UserNo             string                      `gorm:"-" json:"user_no,omitempty"`
	CurrentRealName    string                      `gorm:"-" json:"current_real_name,omitempty"`
	CurrentTitle       string                      `gorm:"-" json:"current_title,omitempty"`
	HospitalName       string                      `gorm:"-" json:"hospital_name,omitempty"`
	DepartmentName     string                      `gorm:"-" json:"department_name,omitempty"`
	UserStatus         string                      `gorm:"-" json:"user_status,omitempty"`
	DeactivatedReason  string                      `gorm:"-" json:"deactivated_reason,omitempty"`
	OffboardingSummary *OffboardingWorkloadSummary `gorm:"-" json:"offboarding_summary,omitempty"`
}

func (AccountChangeRequest) TableName() string {
	return "account_change_requests"
}
