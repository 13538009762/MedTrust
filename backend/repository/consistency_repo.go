package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"medtrust-backend/model"
)

// ConsistencyRepository 收口 Outbox 补偿队列、病历一致性对账与跨实体链上回填持久化操作。
type ConsistencyRepository struct {
	db *gorm.DB
}

var DefaultConsistencyRepository = &ConsistencyRepository{}

func NewConsistencyRepository(db *gorm.DB) *ConsistencyRepository {
	return &ConsistencyRepository{db: db}
}

func (r *ConsistencyRepository) conn() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return DB
}

func (r *ConsistencyRepository) connWithCtx(ctx context.Context) *gorm.DB {
	db := r.conn()
	if db != nil && ctx != nil {
		return db.WithContext(ctx)
	}
	return db
}

// --- Outbox / ConsistencyTask 队列操作 ---

func (r *ConsistencyRepository) CreateTask(task *model.ConsistencyTask) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Create(task).Error
}

func (r *ConsistencyRepository) ExistsActiveTask(businessType, businessID, payloadJSON string, matchPayload bool) (bool, error) {
	db := r.conn()
	if db == nil {
		return false, errors.New("database not initialized")
	}
	var existing model.ConsistencyTask
	var err error
	if matchPayload {
		err = db.Where("business_type = ? AND business_id = ? AND payload_json = ? AND status IN (?)",
			businessType, businessID, payloadJSON, []string{"PENDING_RETRY", "PROCESSING"}).First(&existing).Error
	} else {
		err = db.Where("business_type = ? AND business_id = ? AND status IN (?)",
			businessType, businessID, []string{"PENDING_RETRY", "PROCESSING"}).First(&existing).Error
	}
	if IsRecordNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (r *ConsistencyRepository) RecoverStaleProcessingTasks(cutoff, now time.Time) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.ConsistencyTask{}).
		Where("status = ? AND updated_at < ?", "PROCESSING", cutoff).
		Updates(map[string]interface{}{
			"status":     "PENDING_RETRY",
			"updated_at": now,
		}).Error
}

func (r *ConsistencyRepository) ListDuePendingTasks(now time.Time, limit int) ([]model.ConsistencyTask, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 {
		limit = 50
	}
	var tasks []model.ConsistencyTask
	err := db.Where("status = ? AND (next_retry_at IS NULL OR next_retry_at <= ?)", "PENDING_RETRY", now).
		Order("id asc").
		Limit(limit).
		Find(&tasks).Error
	return tasks, err
}

func (r *ConsistencyRepository) CountEarlierFailedTasks(taskID uint64, businessID string) (int64, error) {
	db := r.conn()
	if db == nil {
		return 0, errors.New("database not initialized")
	}
	var count int64
	err := db.Model(&model.ConsistencyTask{}).
		Where("id < ? AND business_id = ? AND status = 'FAILED'", taskID, businessID).
		Count(&count).Error
	return count, err
}

func (r *ConsistencyRepository) FindEarliestEarlierActiveTask(taskID uint64, businessID string) (*model.ConsistencyTask, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var task model.ConsistencyTask
	err := db.Model(&model.ConsistencyTask{}).
		Where("id < ? AND business_id = ? AND status IN ('PENDING_RETRY', 'PROCESSING')", taskID, businessID).
		Order("id asc").
		First(&task).Error
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (r *ConsistencyRepository) MarkTaskFailedCascade(taskID uint64, reason string, now time.Time) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.ConsistencyTask{}).
		Where("id = ? AND status = 'PENDING_RETRY'", taskID).
		Updates(map[string]interface{}{
			"status":        "FAILED",
			"last_error":    reason,
			"next_retry_at": nil,
			"updated_at":    now,
		}).Error
}

func (r *ConsistencyRepository) DeferPendingTask(taskID uint64, nextRetryAt *time.Time, now time.Time) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.ConsistencyTask{}).
		Where("id = ? AND status = 'PENDING_RETRY'", taskID).
		Updates(map[string]interface{}{
			"next_retry_at": nextRetryAt,
			"updated_at":    now,
		}).Error
}

func (r *ConsistencyRepository) ClaimPendingTask(taskID uint64, claimTime time.Time) (int64, error) {
	db := r.conn()
	if db == nil {
		return 0, errors.New("database not initialized")
	}
	res := db.Model(&model.ConsistencyTask{}).
		Where("id = ? AND status = ? AND (next_retry_at IS NULL OR next_retry_at <= ?)", taskID, "PENDING_RETRY", claimTime).
		Updates(map[string]interface{}{
			"status":     "PROCESSING",
			"updated_at": claimTime,
		})
	return res.RowsAffected, res.Error
}

func (r *ConsistencyRepository) MarkTaskDoneFromProcessing(taskID uint64, now time.Time) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.ConsistencyTask{}).
		Where("id = ? AND status = ?", taskID, "PROCESSING").
		Updates(map[string]interface{}{
			"status":        "DONE",
			"last_error":    "",
			"next_retry_at": nil,
			"updated_at":    now,
		}).Error
}

func (r *ConsistencyRepository) MarkTaskRetryOrFailed(taskID uint64, nextStatus string, retryCount int, lastError string, nextRetryAt *time.Time, now time.Time) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.ConsistencyTask{}).
		Where("id = ? AND status = ?", taskID, "PROCESSING").
		Updates(map[string]interface{}{
			"status":        nextStatus,
			"retry_count":   retryCount,
			"last_error":    lastError,
			"next_retry_at": nextRetryAt,
			"updated_at":    now,
		}).Error
}

func (r *ConsistencyRepository) UpdateTaskErrorImmediate(taskID uint64, lastError string, now time.Time) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.ConsistencyTask{}).
		Where("id = ?", taskID).
		Updates(map[string]interface{}{
			"last_error":    lastError,
			"next_retry_at": nil,
			"updated_at":    now,
		}).Error
}

func (r *ConsistencyRepository) PluckActiveMedicalRecordTaskBizIDs() ([]string, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var ids []string
	err := db.Model(&model.ConsistencyTask{}).
		Where("business_type = ? AND status IN (?)", "MEDICAL_RECORD", []string{"PENDING_RETRY", "PROCESSING"}).
		Pluck("business_id", &ids).Error
	return ids, err
}

// --- MedicalRecord 同步状态与对账查询 ---

func (r *ConsistencyRepository) MarkRecordSyncPending(recordID uint64, syncError string) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.MedicalRecord{}).Where("id = ?", recordID).Updates(map[string]interface{}{
		"sync_status": "PENDING",
		"sync_error":  syncError,
	}).Error
}

func (r *ConsistencyRepository) CreatePendingMedicalRecord(record *model.MedicalRecord) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Create(record).Error
}

func (r *ConsistencyRepository) MarkRecordSyncRetryingByID(recordID uint64, syncError string) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.MedicalRecord{}).
		Where("id = ? AND sync_status != ?", recordID, "COMPLETED").
		Updates(map[string]interface{}{
			"sync_status": "RETRYING",
			"sync_error":  syncError,
		}).Error
}

func (r *ConsistencyRepository) MarkRecordSyncRetryingByNo(recordNo, syncError string) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.MedicalRecord{}).
		Where("record_no = ?", recordNo).
		Updates(map[string]interface{}{
			"sync_status": "RETRYING",
			"sync_error":  syncError,
		}).Error
}

func (r *ConsistencyRepository) UpdateRecordSyncFields(recordID uint64, updates map[string]interface{}) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.MedicalRecord{}).Where("id = ?", recordID).Updates(updates).Error
}

func (r *ConsistencyRepository) BackfillRecordTxMetaIfEmpty(recordID uint64, updates map[string]interface{}) (int64, error) {
	db := r.conn()
	if db == nil {
		return 0, errors.New("database not initialized")
	}
	res := db.Model(&model.MedicalRecord{}).
		Where("id = ? AND (fabric_tx_id = '' OR fabric_tx_id IS NULL)", recordID).
		Updates(updates)
	return res.RowsAffected, res.Error
}

func (r *ConsistencyRepository) ListRecordsPendingReconciliation(statuses []string, maxRetries, limit int) ([]model.MedicalRecord, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 {
		limit = 50
	}
	var records []model.MedicalRecord
	err := db.
		Where("sync_status IN (?)", statuses).
		Where("retry_count < ?", maxRetries).
		Where("status NOT IN (?)", []string{"INITIAL_DIAGNOSIS", "WAITING_EXAM", "PROCESSING_EXAM", "EXAM_COMPLETED"}).
		Where("NOT (sync_status = ? AND NOT EXISTS (SELECT 1 FROM medical_files mf WHERE mf.record_id = medical_records.id AND mf.ipfs_cid <> ''))", "PENDING").
		Order("id asc").
		Limit(limit).
		Find(&records).Error
	return records, err
}

func (r *ConsistencyRepository) FindLatestBlockchainTxByTypesAndBizID(types []string, businessID string) (*model.BlockchainTransaction, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var btx model.BlockchainTransaction
	err := db.Where("business_type IN ? AND business_id = ? AND tx_id <> ''", types, businessID).
		Order("id desc").First(&btx).Error
	if err != nil {
		return nil, err
	}
	return &btx, nil
}

// --- 补偿重放与幂等收敛实体回写 ---

func (r *ConsistencyRepository) BackfillAuthorizationTxID(authNo, txID string, onlyIfEmpty bool, now time.Time) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	q := db.Model(&model.Authorization{})
	if onlyIfEmpty {
		q = q.Where("auth_no = ? AND fabric_tx_id = ''", authNo)
	} else {
		q = q.Where("auth_no = ?", authNo)
	}
	return q.Updates(map[string]interface{}{"fabric_tx_id": txID, "updated_at": now}).Error
}

func (r *ConsistencyRepository) MarkAuthorizationRevokedTx(authNo, revokeTxID string, now time.Time) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	updates := map[string]interface{}{
		"status":       "REVOKED",
		"revoke_error": "",
		"updated_at":   now,
	}
	if revokeTxID != "" {
		updates["revoke_tx_id"] = revokeTxID
	}
	return db.Model(&model.Authorization{}).
		Where("auth_no = ?", authNo).
		Updates(updates).Error
}

func (r *ConsistencyRepository) BackfillAuthorizationRevokeTxIDByID(authID uint64, txID string) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.Authorization{}).
		Where("id = ? AND (revoke_tx_id = '' OR revoke_tx_id IS NULL)", authID).
		Update("revoke_tx_id", txID).Error
}

func (r *ConsistencyRepository) BackfillEmergencyTxID(eventNo, txID string, onlyIfEmpty bool) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	q := db.Model(&model.EmergencyAccessEvent{})
	if onlyIfEmpty {
		q = q.Where("event_no = ? AND (fabric_tx_id = '' OR fabric_tx_id IS NULL)", eventNo)
	} else {
		q = q.Where("event_no = ?", eventNo)
	}
	return q.Update("fabric_tx_id", txID).Error
}

func (r *ConsistencyRepository) BackfillAuditLogTxID(logID, txID string, onlyIfEmpty bool) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	q := db.Model(&model.AuditLog{})
	if onlyIfEmpty {
		q = q.Where("log_id = ? AND fabric_tx_id = ''", logID)
	} else {
		q = q.Where("log_id = ?", logID)
	}
	return q.Update("fabric_tx_id", txID).Error
}
