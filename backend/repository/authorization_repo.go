package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"medtrust-backend/model"
)

// AuthorizationRepository 专注于 authorizations 聚合表的持久化操作（无 ABAC 业务逻辑）。
type AuthorizationRepository struct {
	db *gorm.DB
}

var DefaultAuthorizationRepository = &AuthorizationRepository{}

func NewAuthorizationRepository(db *gorm.DB) *AuthorizationRepository {
	return &AuthorizationRepository{db: db}
}

func (r *AuthorizationRepository) conn() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return DB
}

func (r *AuthorizationRepository) connWithCtx(ctx context.Context) *gorm.DB {
	db := r.conn()
	if db != nil && ctx != nil {
		return db.WithContext(ctx)
	}
	return db
}

func (r *AuthorizationRepository) CreateAuthorization(auth *model.Authorization) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Create(auth).Error
}

func (r *AuthorizationRepository) FindAuthorizationByID(id uint64) (*model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var auth model.Authorization
	if err := db.First(&auth, id).Error; err != nil {
		return nil, err
	}
	return &auth, nil
}

func (r *AuthorizationRepository) FindAuthorizationByNo(authNo string) (*model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var auth model.Authorization
	if err := db.Where("auth_no = ?", authNo).First(&auth).Error; err != nil {
		return nil, err
	}
	return &auth, nil
}

func (r *AuthorizationRepository) ListAuthorizations(patientID uint64, status string) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	query := db.Model(&model.Authorization{})
	if patientID > 0 {
		query = query.Where("patient_id = ?", patientID)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var list []model.Authorization
	err := query.Order("created_at DESC, id DESC").Find(&list).Error
	return list, err
}

func (r *AuthorizationRepository) ListAuthorizationsForDoctor(doctorID, hospitalID uint64, status string) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	query := db.Model(&model.Authorization{}).
		Where("(auth_target_type = 'DOCTOR' AND auth_target_id = ?) OR (auth_target_type = 'HOSPITAL' AND auth_target_id = ?) OR auth_target_type = 'ALL_DOCTORS'",
			doctorID, hospitalID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var list []model.Authorization
	err := query.Order("created_at DESC, id DESC").Find(&list).Error
	return list, err
}

func (r *AuthorizationRepository) UpdateAuthorizationStatus(id uint64, status, revokeTxID, revokeError string) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	updates := map[string]interface{}{
		"status":     status,
		"updated_at": time.Now(),
	}
	if revokeTxID != "" {
		updates["revoke_tx_id"] = revokeTxID
	}
	if revokeError != "" {
		updates["revoke_error"] = revokeError
	}
	return db.Model(&model.Authorization{}).Where("id = ?", id).Updates(updates).Error
}

func (r *AuthorizationRepository) ExpireElapsedAuthorizations(now time.Time) (int64, error) {
	db := r.conn()
	if db == nil {
		return 0, errors.New("database not initialized")
	}
	res := db.Model(&model.Authorization{}).
		Where("status = ? AND auth_target_type != 'PRIVATE' AND end_time > ? AND end_time <= ?", "ACTIVE", time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), now).
		Updates(map[string]interface{}{
			"status":     "EXPIRED",
			"updated_at": now,
		})
	return res.RowsAffected, res.Error
}

func (r *AuthorizationRepository) GetPatientAuthNos(patientID uint64) []string {
	db := r.conn()
	if db == nil {
		return nil
	}
	var authNos []string
	db.Model(&model.Authorization{}).Where("patient_id = ?", patientID).Pluck("auth_no", &authNos)
	return authNos
}

func (r *AuthorizationRepository) FindPatientAuthorization(id uint64, patientID uint64) (*model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var auth model.Authorization
	if err := db.Where("id = ? AND patient_id = ?", id, patientID).First(&auth).Error; err != nil {
		return nil, err
	}
	return &auth, nil
}

func (r *AuthorizationRepository) RevokeConflictingAuthorizations(patientID uint64, scopeType string, recordID uint64, targetType string, targetID uint64) ([]string, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var supersededNos []string
	err := db.Transaction(func(tx *gorm.DB) error {
		q := tx.Where("patient_id = ? AND scope_type = ? AND status = 'ACTIVE' AND auth_target_type = ? AND auth_target_id = ?",
			patientID, scopeType, targetType, targetID)
		if scopeType == "SINGLE" {
			q = q.Where("record_id = ?", recordID)
		}
		var oldAuths []model.Authorization
		if err := q.Find(&oldAuths).Error; err != nil {
			return err
		}
		if len(oldAuths) == 0 {
			return nil
		}
		ids := make([]uint64, 0, len(oldAuths))
		supersededNos = make([]string, 0, len(oldAuths))
		for _, oa := range oldAuths {
			ids = append(ids, oa.ID)
			supersededNos = append(supersededNos, oa.AuthNo)
		}
		return tx.Model(&model.Authorization{}).
			Where("id IN ?", ids).
			Updates(map[string]interface{}{
				"status":     "REVOKED",
				"updated_at": time.Now(),
			}).Error
	})
	if err != nil {
		return nil, err
	}
	return supersededNos, nil
}

func (r *AuthorizationRepository) TryClaimRevoking(id uint64, patientID uint64, deadline time.Time) (bool, error) {
	db := r.conn()
	if db == nil {
		return false, errors.New("database not initialized")
	}
	res := db.Model(&model.Authorization{}).
		Where("id = ? AND patient_id = ? AND (status = 'ACTIVE' OR (status = 'REVOKING' AND updated_at < ?))", id, patientID, deadline).
		Updates(map[string]interface{}{
			"status":     "REVOKING",
			"updated_at": time.Now(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *AuthorizationRepository) TryClaimRetryRevoking(id uint64, patientID uint64, deadline time.Time) (bool, error) {
	db := r.conn()
	if db == nil {
		return false, errors.New("database not initialized")
	}
	res := db.Model(&model.Authorization{}).
		Where("id = ? AND patient_id = ? AND (status IN ('REVOKE_FAILED', 'NEEDS_RECONCILIATION') OR (status = 'REVOKE_PENDING' AND updated_at < ?))", id, patientID, deadline).
		Updates(map[string]interface{}{
			"status":     "REVOKE_PENDING",
			"updated_at": time.Now(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *AuthorizationRepository) UpdateAuthorizationFields(id uint64, updates map[string]interface{}) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.Authorization{}).Where("id = ?", id).Updates(updates).Error
}

func (r *AuthorizationRepository) FindActiveAuthorizationsByPatient(patientID uint64) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var activeAuths []model.Authorization
	err := db.Where("patient_id = ? AND status = 'ACTIVE' AND auth_target_type != 'PRIVATE'", patientID).Find(&activeAuths).Error
	return activeAuths, err
}

func (r *AuthorizationRepository) FindFailedRevokeAuthorizationsByPatient(patientID uint64) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var failedAuths []model.Authorization
	err := db.Where("patient_id = ? AND auth_target_type != 'PRIVATE' AND status IN ('REVOKE_FAILED', 'REVOKE_PENDING', 'NEEDS_RECONCILIATION')", patientID).Find(&failedAuths).Error
	return failedAuths, err
}

func (r *AuthorizationRepository) FindActiveAuthorizationsForScope(patientID uint64, scopeType string, recordID uint64) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	q := db.Where("patient_id = ? AND scope_type = ? AND status = 'ACTIVE'", patientID, scopeType)
	if scopeType == "SINGLE" {
		q = q.Where("record_id = ?", recordID)
	}
	var oldAuths []model.Authorization
	err := q.Find(&oldAuths).Error
	return oldAuths, err
}

func (r *AuthorizationRepository) ListActiveAuthorizationsForDoctorAtTime(doctorID, hospitalID, patientID uint64, atTime time.Time) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	query := db.Model(&model.Authorization{}).
		Where("status = 'ACTIVE' AND start_time <= ? AND end_time > ?", atTime, atTime).
		Where("(auth_target_type = 'DOCTOR' AND auth_target_id = ?) OR (auth_target_type = 'HOSPITAL' AND auth_target_id = ?) OR auth_target_type = 'ALL_DOCTORS'",
			doctorID, hospitalID)
	if patientID > 0 {
		query = query.Where("patient_id = ?", patientID)
	}
	var list []model.Authorization
	err := query.Order("created_at DESC, id DESC").Find(&list).Error
	return list, err
}

func (r *AuthorizationRepository) ListActiveAuthorizationsForDoctorByPatients(doctorID, hospitalID uint64, patientIDs []uint64, atTime time.Time) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	if len(patientIDs) == 0 {
		return []model.Authorization{}, nil
	}
	var list []model.Authorization
	err := db.Model(&model.Authorization{}).
		Where("patient_id IN ? AND status = 'ACTIVE' AND start_time <= ? AND end_time > ?", patientIDs, atTime, atTime).
		Where("(auth_target_type = 'DOCTOR' AND auth_target_id = ?) OR (auth_target_type = 'HOSPITAL' AND auth_target_id = ?) OR auth_target_type = 'ALL_DOCTORS'",
			doctorID, hospitalID).
		Order("created_at DESC, id DESC").
		Find(&list).Error
	return list, err
}

func (r *AuthorizationRepository) TryClaimRevokingActive(id, patientID uint64) (int64, error) {
	db := r.conn()
	if db == nil {
		return 0, errors.New("database not initialized")
	}
	res := db.Model(&model.Authorization{}).
		Where("id = ? AND patient_id = ? AND status = 'ACTIVE' AND auth_target_type != 'PRIVATE'", id, patientID).
		Updates(map[string]interface{}{
			"status":       "REVOKE_PENDING",
			"revoke_error": "",
			"operator_id":  patientID,
			"updated_at":   time.Now(),
		})
	return res.RowsAffected, res.Error
}

func (r *AuthorizationRepository) TryClaimRetryRevokingFailed(id, patientID uint64, staleBefore time.Time) (int64, error) {
	db := r.conn()
	if db == nil {
		return 0, errors.New("database not initialized")
	}
	res := db.Model(&model.Authorization{}).
		Where("id = ? AND patient_id = ? AND auth_target_type != 'PRIVATE' AND (status = 'REVOKE_FAILED' OR (status = 'NEEDS_RECONCILIATION' AND (revoke_tx_id = '' OR revoke_tx_id IS NULL)) OR (status = 'REVOKE_PENDING' AND updated_at < ?))", id, patientID, staleBefore).
		Updates(map[string]interface{}{
			"status":      "REVOKE_PENDING",
			"operator_id": patientID,
			"updated_at":  time.Now(),
		})
	return res.RowsAffected, res.Error
}

func (r *AuthorizationRepository) ListPrivAuthsByTime(startTime, endTime time.Time) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var list []model.Authorization
	err := db.Where("scope_type = 'SINGLE' AND auth_target_type = 'PRIVATE' AND status = 'ACTIVE' AND start_time <= ? AND end_time > ?", startTime, endTime).
		Order("created_at DESC, id DESC").Limit(2000).Find(&list).Error
	return list, err
}

func (r *AuthorizationRepository) ListPrivAuthsByPatients(patientIDs []uint64, atTime time.Time) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	if len(patientIDs) == 0 {
		return []model.Authorization{}, nil
	}
	var list []model.Authorization
	err := db.Where("patient_id IN ? AND scope_type = 'SINGLE' AND auth_target_type = 'PRIVATE' AND status = 'ACTIVE' AND start_time <= ? AND end_time > ?", patientIDs, atTime, atTime).
		Order("created_at DESC, id DESC").Find(&list).Error
	return list, err
}

func (r *AuthorizationRepository) ListPrivAuthsByRecordIDs(recordIDs []uint64, atTime time.Time) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	if len(recordIDs) == 0 {
		return []model.Authorization{}, nil
	}
	var list []model.Authorization
	err := db.Where("record_id IN ? AND scope_type = 'SINGLE' AND auth_target_type = 'PRIVATE' AND status = 'ACTIVE' AND start_time <= ? AND end_time > ?", recordIDs, atTime, atTime).
		Order("created_at DESC, id DESC").Find(&list).Error
	return list, err
}

func (r *AuthorizationRepository) ListPatientAuthsAtTime(patientID uint64, startTime, endTime time.Time) ([]model.Authorization, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var list []model.Authorization
	err := db.Where("patient_id = ? AND status = 'ACTIVE' AND start_time <= ? AND end_time > ?", patientID, startTime, endTime).
		Order("created_at DESC, id DESC").Find(&list).Error
	return list, err
}
