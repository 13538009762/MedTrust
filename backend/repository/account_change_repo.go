package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"medtrust-backend/model"
)

type AccountChangeRepository struct {
	db *gorm.DB
}

var DefaultAccountChangeRepository = &AccountChangeRepository{}

func NewAccountChangeRepository(db *gorm.DB) *AccountChangeRepository {
	return &AccountChangeRepository{db: db}
}

func (r *AccountChangeRepository) conn() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return DB
}

func (r *AccountChangeRepository) connWithCtx(ctx context.Context) *gorm.DB {
	db := r.conn()
	if db != nil && ctx != nil {
		return db.WithContext(ctx)
	}
	return db
}

func (r *AccountChangeRepository) Create(req *model.AccountChangeRequest) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Create(req).Error
}

func (r *AccountChangeRepository) FindByID(id uint64) (*model.AccountChangeRequest, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var req model.AccountChangeRequest
	if err := r.conn().First(&req, id).Error; err != nil {
		return nil, err
	}
	return &req, nil
}

func (r *AccountChangeRepository) HasPendingByUserAndType(userID uint64, reqType string) (bool, error) {
	if r.conn() == nil {
		return false, errors.New("database not initialized")
	}
	var count int64
	err := r.conn().Model(&model.AccountChangeRequest{}).
		Where("user_id = ? AND request_type = ? AND status = ?", userID, reqType, "PENDING").
		Count(&count).Error
	return count > 0, err
}

func (r *AccountChangeRepository) ListByUserID(userID uint64, limit int) ([]model.AccountChangeRequest, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var list []model.AccountChangeRequest
	err := r.conn().Where("user_id = ?", userID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&list).Error
	return list, err
}

func (r *AccountChangeRepository) ListRecentReviewedByUserID(userID uint64, since time.Time, limit int) ([]model.AccountChangeRequest, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 || limit > 50 {
		limit = 15
	}
	var list []model.AccountChangeRequest
	err := r.conn().Where("user_id = ? AND status IN ? AND reviewed_at >= ?", userID, []string{"APPROVED", "REJECTED"}, since).
		Order("reviewed_at DESC, id DESC").
		Limit(limit).
		Find(&list).Error
	return list, err
}

func (r *AccountChangeRepository) ListAll(status, reqType, keyword string, limit int) ([]model.AccountChangeRequest, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	q := r.conn().Model(&model.AccountChangeRequest{})
	if s := strings.ToUpper(strings.TrimSpace(status)); s != "" && s != "ALL" {
		q = q.Where("status = ?", s)
	}
	if t := strings.ToUpper(strings.TrimSpace(reqType)); t != "" && t != "ALL" {
		q = q.Where("request_type = ?", t)
	}
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + escapeLikePattern(kw) + "%"
		var matchedUserIDs []uint64
		_ = r.conn().Model(&model.User{}).
			Where("username LIKE ? OR real_name LIKE ? OR user_no LIKE ?", like, like, like).
			Limit(200).
			Pluck("id", &matchedUserIDs).Error
		if len(matchedUserIDs) > 0 {
			q = q.Where("(request_no LIKE ? OR old_real_name LIKE ? OR new_real_name LIKE ? OR reason LIKE ? OR user_id IN ?)",
				like, like, like, like, matchedUserIDs)
		} else {
			q = q.Where("(request_no LIKE ? OR old_real_name LIKE ? OR new_real_name LIKE ? OR reason LIKE ?)",
				like, like, like, like)
		}
	}
	var list []model.AccountChangeRequest
	err := q.Order("CASE WHEN status = 'PENDING' THEN 0 ELSE 1 END ASC, created_at DESC, id DESC").
		Limit(limit).
		Find(&list).Error
	return list, err
}

func (r *AccountChangeRepository) CountPending() (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	var count int64
	err := r.conn().Model(&model.AccountChangeRequest{}).Where("status = ?", "PENDING").Count(&count).Error
	return count, err
}

func (r *AccountChangeRepository) CancelPendingByUser(id, userID uint64) (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	res := r.conn().Model(&model.AccountChangeRequest{}).
		Where("id = ? AND user_id = ? AND status = ?", id, userID, "PENDING").
		Updates(map[string]interface{}{
			"status":     "CANCELLED",
			"updated_at": time.Now(),
		})
	return res.RowsAffected, res.Error
}

func (r *AccountChangeRepository) GetOffboardingWorkloadSummary(userID uint64, role string) (*model.OffboardingWorkloadSummary, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	return getOffboardingWorkloadSummaryWithDB(r.conn(), userID, role)
}

func (r *AccountChangeRepository) GetOffboardingWorkloadSummaryInTx(tx *TxRunner, userID uint64, role string) (*model.OffboardingWorkloadSummary, error) {
	if tx == nil || tx.db == nil {
		return nil, errors.New("transaction not initialized")
	}
	return getOffboardingWorkloadSummaryWithDB(tx.db, userID, role)
}

func getOffboardingWorkloadSummaryWithDB(db *gorm.DB, userID uint64, role string) (*model.OffboardingWorkloadSummary, error) {
	summary := &model.OffboardingWorkloadSummary{}
	now := time.Now()

	if err := db.Model(&model.MedicalRecord{}).
		Where("doctor_id = ? AND status != ?", userID, "COMPLETED").
		Count(&summary.PendingEncounters).Error; err != nil {
		return nil, err
	}

	if role == "technician" {
		if err := db.Model(&model.MedicalExamOrder{}).
			Where("technician_id = ? AND status = ?", userID, "PROCESSING").
			Count(&summary.PendingExamOrders).Error; err != nil {
			return nil, err
		}
	} else {
		if err := db.Model(&model.MedicalExamOrder{}).
			Where("(doctor_id = ? AND status IN ?) OR (technician_id = ? AND status = ?)", userID, []string{"PENDING", "PROCESSING"}, userID, "PROCESSING").
			Count(&summary.PendingExamOrders).Error; err != nil {
			return nil, err
		}
	}

	if err := db.Model(&model.Authorization{}).
		Where("auth_target_type = ? AND auth_target_id = ? AND status = ? AND end_time > ?", "DOCTOR", userID, "ACTIVE", now).
		Count(&summary.ActiveAuthorizations).Error; err != nil {
		return nil, err
	}

	if err := db.Model(&model.AccessRequest{}).
		Where("doctor_id = ? AND status = ?", userID, "PENDING").
		Count(&summary.PendingAccessRequests).Error; err != nil {
		return nil, err
	}

	if err := db.Model(&model.MedicalRecord{}).
		Where("doctor_id = ?", userID).
		Count(&summary.HistoricalRecords).Error; err != nil {
		return nil, err
	}

	return summary, nil
}

func (r *AccountChangeRepository) ListActiveAdminIDs() ([]uint64, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var ids []uint64
	err := r.conn().Model(&model.User{}).
		Where("role = ? AND status = ?", "admin", "NORMAL").
		Pluck("id", &ids).Error
	return ids, err
}
