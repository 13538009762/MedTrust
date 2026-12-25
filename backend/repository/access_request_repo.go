package repository

import (
	"context"
	"errors"
	"strconv"
	"time"

	"gorm.io/gorm"
	"medtrust-backend/model"
)

// AccessRequestRepository 专注于 access_requests 聚合表的持久化操作。
type AccessRequestRepository struct {
	db *gorm.DB
}

var DefaultAccessRequestRepository = &AccessRequestRepository{}

func NewAccessRequestRepository(db *gorm.DB) *AccessRequestRepository {
	return &AccessRequestRepository{db: db}
}

func (r *AccessRequestRepository) conn() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return DB
}

func (r *AccessRequestRepository) connWithCtx(ctx context.Context) *gorm.DB {
	db := r.conn()
	if db != nil && ctx != nil {
		return db.WithContext(ctx)
	}
	return db
}

func (r *AccessRequestRepository) CreateAccessRequest(req *model.AccessRequest) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Create(req).Error
}

func (r *AccessRequestRepository) FindActivePendingRequest(doctorID, patientID, recordID uint64, scopeType string, now time.Time) (*model.AccessRequest, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	q := db.Where("doctor_id = ? AND patient_id = ? AND status = 'PENDING' AND (expire_at IS NULL OR expire_at > ?)",
		doctorID, patientID, now)
	if scopeType == "ALL" {
		q = q.Where("scope_type = 'ALL'")
	} else {
		q = q.Where("scope_type = 'SINGLE' AND record_id = ?", recordID)
	}
	var existing model.AccessRequest
	if err := q.Order("id desc").First(&existing).Error; err != nil {
		return nil, err
	}
	return &existing, nil
}

func (r *AccessRequestRepository) FindAccessRequestByNo(requestNo string) (*model.AccessRequest, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var req model.AccessRequest
	if err := db.Where("request_no = ?", requestNo).First(&req).Error; err != nil {
		return nil, err
	}
	return &req, nil
}

func (r *AccessRequestRepository) ListAccessRequests(doctorID, patientID uint64, status string) ([]model.AccessRequest, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	query := db.Model(&model.AccessRequest{})
	if doctorID > 0 {
		query = query.Where("doctor_id = ?", doctorID)
	}
	if patientID > 0 {
		query = query.Where("patient_id = ?", patientID)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var list []model.AccessRequest
	err := query.Order("created_at DESC").Find(&list).Error
	return list, err
}

func (r *AccessRequestRepository) UpdateAccessRequestDecision(requestNo string, decision, status string) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.AccessRequest{}).Where("request_no = ?", requestNo).Updates(map[string]interface{}{
		"decision": decision,
		"status":   status,
	}).Error
}

func (r *AccessRequestRepository) FindPatientAccessRequest(patientID uint64, reqNoOrID string) (*model.AccessRequest, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	var req model.AccessRequest
	var err error
	if id, parseErr := strconv.ParseUint(reqNoOrID, 10, 64); parseErr == nil && id > 0 {
		err = db.Where("(id = ? OR request_no = ?) AND patient_id = ?", id, reqNoOrID, patientID).First(&req).Error
	} else {
		err = db.Where("request_no = ? AND patient_id = ?", reqNoOrID, patientID).First(&req).Error
	}
	if err != nil {
		return nil, err
	}
	return &req, nil
}

func (r *AccessRequestRepository) SaveAccessRequest(req *model.AccessRequest) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Save(req).Error
}

func (r *AccessRequestRepository) FindPendingRequestsByPatient(patientID uint64, limit int) ([]model.AccessRequest, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 {
		limit = 10
	}
	var reqs []model.AccessRequest
	now := time.Now()
	err := db.Where(
		"patient_id = ? AND status = 'PENDING' AND (expire_at IS NULL OR expire_at <= ? OR expire_at > ?)",
		patientID, time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), now,
	).Order("id desc").Limit(limit).Find(&reqs).Error
	return reqs, err
}

func (r *AccessRequestRepository) ListRecentProcessedRequestsByDoctor(doctorID uint64, since time.Time, limit int) ([]model.AccessRequest, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 {
		limit = 15
	}
	var reqs []model.AccessRequest
	err := db.Where(
		"doctor_id = ? AND status IN ('APPROVED', 'REJECTED') AND created_at >= ?",
		doctorID, since,
	).Order("id desc").Limit(limit).Find(&reqs).Error
	return reqs, err
}

func (r *AccessRequestRepository) FindPendingRequestsByIDs(patientID uint64, ids []uint64) ([]model.AccessRequest, error) {
	db := r.conn()
	if db == nil {
		return nil, errors.New("database not initialized")
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var reqs []model.AccessRequest
	err := db.Where("patient_id = ? AND id IN (?) AND status = 'PENDING'", patientID, ids).Order("id desc").Find(&reqs).Error
	return reqs, err
}

func (r *AccessRequestRepository) GetPatientRequestNos(patientID uint64) []string {
	db := r.conn()
	if db == nil {
		return nil
	}
	var requestNos []string
	db.Model(&model.AccessRequest{}).Where("patient_id = ?", patientID).Pluck("request_no", &requestNos)
	return requestNos
}

func (r *AccessRequestRepository) ApprovePendingRequests(recordID, doctorID uint64) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.AccessRequest{}).
		Where("record_id = ? AND doctor_id = ? AND status = 'PENDING'", recordID, doctorID).
		Updates(map[string]interface{}{"status": "APPROVED", "decision": "ALLOWED"}).Error
}

func (r *AccessRequestRepository) ApprovePendingRequestsForPatient(patientID, doctorID uint64) error {
	db := r.conn()
	if db == nil {
		return errors.New("database not initialized")
	}
	return db.Model(&model.AccessRequest{}).
		Where("patient_id = ? AND doctor_id = ? AND status = 'PENDING'", patientID, doctorID).
		Updates(map[string]interface{}{"status": "APPROVED", "decision": "ALLOWED"}).Error
}
