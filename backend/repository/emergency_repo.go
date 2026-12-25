package repository

import (
	"gorm.io/gorm"
	"context"
	"errors"
	"time"

	"medtrust-backend/model"
)

type EmergencyRepository struct {
	db *gorm.DB
}

var DefaultEmergencyRepository = &EmergencyRepository{}

func NewEmergencyRepository(db *gorm.DB) *EmergencyRepository {
	return &EmergencyRepository{db: db}
}

func (r *EmergencyRepository) conn() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return DB
}

func (r *EmergencyRepository) connWithCtx(ctx context.Context) *gorm.DB {
	db := r.conn()
	if db != nil && ctx != nil {
		return db.WithContext(ctx)
	}
	return db
}

func (r *EmergencyRepository) CreateEvent(ev *model.EmergencyAccessEvent) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Create(ev).Error
}

func (r *EmergencyRepository) FindByEventNo(eventNo string) (*model.EmergencyAccessEvent, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var ev model.EmergencyAccessEvent
	if err := r.conn().Where("event_no = ?", eventNo).First(&ev).Error; err != nil {
		return nil, err
	}
	return &ev, nil
}

func (r *EmergencyRepository) FindByID(id uint64) (*model.EmergencyAccessEvent, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var ev model.EmergencyAccessEvent
	if err := r.conn().First(&ev, id).Error; err != nil {
		return nil, err
	}
	return &ev, nil
}

func (r *EmergencyRepository) ListEvents(doctorID, patientID uint64, auditStatus string) ([]model.EmergencyAccessEvent, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	query := r.conn().Model(&model.EmergencyAccessEvent{})
	if doctorID > 0 {
		query = query.Where("doctor_id = ?", doctorID)
	}
	if patientID > 0 {
		query = query.Where("patient_id = ?", patientID)
	}
	if auditStatus != "" {
		query = query.Where("audit_status = ?", auditStatus)
	}
	var list []model.EmergencyAccessEvent
	err := query.Order("created_at DESC").Find(&list).Error
	return list, err
}

func (r *EmergencyRepository) UpdatePatientFeedback(eventNo string, patientID uint64, feedback, comment string) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Model(&model.EmergencyAccessEvent{}).
		Where("event_no = ? AND patient_id = ?", eventNo, patientID).
		Updates(map[string]interface{}{
			"patient_feedback": feedback,
			"patient_comment":  comment,
			"updated_at":       time.Now(),
		}).Error
}

func (r *EmergencyRepository) UpdateAuditDecision(eventNo string, supervisorID uint64, auditStatus, comment string) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Model(&model.EmergencyAccessEvent{}).
		Where("event_no = ?", eventNo).
		Updates(map[string]interface{}{
			"audit_status":  auditStatus,
			"supervisor_id": supervisorID,
			"audit_comment": comment,
			"updated_at":    time.Now(),
		}).Error
}

func (r *EmergencyRepository) FindPendingFeedbackEventsByPatient(patientID uint64, limit int) ([]model.EmergencyAccessEvent, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 {
		limit = 10
	}
	var emgs []model.EmergencyAccessEvent
	err := r.conn().Where("patient_id = ? AND patient_feedback = 'PENDING'", patientID).Order("id desc").Limit(limit).Find(&emgs).Error
	return emgs, err
}

// ListPendingAuditEvents G-08: 查询监管待审核或立案调查中的紧急破窗事件（供监管端离线/刷新后通知中心聚合）
func (r *EmergencyRepository) ListPendingAuditEvents(limit int) ([]model.EmergencyAccessEvent, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	if limit <= 0 {
		limit = 20
	}
	var emgs []model.EmergencyAccessEvent
	err := r.conn().Where("audit_status IN ('PENDING_AUDIT', 'UNDER_INVESTIGATION')").
		Order("updated_at desc, id desc").
		Limit(limit).
		Find(&emgs).Error
	return emgs, err
}

func (r *EmergencyRepository) CountTotal() int64 {
	if r.conn() == nil {
		return 0
	}
	var count int64
	r.conn().Model(&model.EmergencyAccessEvent{}).Count(&count)
	return count
}

func (r *EmergencyRepository) CountPendingAudits() int64 {
	if r.conn() == nil {
		return 0
	}
	var count int64
	r.conn().Model(&model.EmergencyAccessEvent{}).Where("audit_status IN ('PENDING_AUDIT', 'UNDER_INVESTIGATION')").Count(&count)
	return count
}

func (r *EmergencyRepository) ListEventsWithFilter(status string) ([]model.EmergencyAccessEvent, error) {
	return r.ListEventsByFilter(status, 0, 500)
}

// ListEventsByFilter 查询紧急访问事件列表，支持 SQL 级 patientID 下推与安全返回上限
func (r *EmergencyRepository) ListEventsByFilter(status string, patientID uint64, limit int) ([]model.EmergencyAccessEvent, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	query := r.conn().Model(&model.EmergencyAccessEvent{})
	if status != "" {
		query = query.Where("audit_status = ?", status)
	}
	if patientID > 0 {
		query = query.Where("patient_id = ?", patientID)
	}
	if limit <= 0 {
		limit = 500
	} else if limit > 1000 {
		limit = 1000
	}
	var list []model.EmergencyAccessEvent
	err := query.Order("id desc").Limit(limit).Find(&list).Error
	return list, err
}

func (r *EmergencyRepository) GetPatientEventNos(patientID uint64) []string {
	if r.conn() == nil {
		return nil
	}
	var eventNos []string
	r.conn().Model(&model.EmergencyAccessEvent{}).Where("patient_id = ?", patientID).Pluck("event_no", &eventNos)
	return eventNos
}

// FindRecentByDoctorAndPatient 查询某医生对某患者近窗口期内全部有效紧急访问事件 (批量破窗冷却判定的数据基础)
func (r *EmergencyRepository) FindRecentByDoctorAndPatient(doctorID, patientID uint64, windowStart time.Time) ([]model.EmergencyAccessEvent, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var list []model.EmergencyAccessEvent
	err := r.conn().Where("doctor_id = ? AND patient_id = ? AND created_at >= ? AND audit_status != 'CLOSED_VIOLATION'",
		doctorID, patientID, windowStart).Find(&list).Error
	return list, err
}

// CountRecentActiveBreakGlass WP-15: 统计某医生对某病历在窗口期内有效（未违规关闭、患者未异议）的紧急破窗次数
func (r *EmergencyRepository) CountRecentActiveBreakGlass(doctorID, recordID uint64, windowStart time.Time) int64 {
	if r.conn() == nil {
		return 0
	}
	var count int64
	r.conn().Model(&model.EmergencyAccessEvent{}).Where(
		"doctor_id = ? AND record_id = ? AND created_at >= ? AND audit_status != 'CLOSED_VIOLATION' AND patient_feedback != 'OBJECTED'",
		doctorID, recordID, windowStart,
	).Count(&count)
	return count
}

func (r *EmergencyRepository) FindRecentActiveEvent(doctorID, patientID, recordID uint64, windowStart time.Time) (*model.EmergencyAccessEvent, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var activeEvt model.EmergencyAccessEvent
	if err := r.conn().Where("doctor_id = ? AND patient_id = ? AND record_id = ? AND created_at >= ? AND audit_status != 'CLOSED_VIOLATION' AND patient_feedback != 'OBJECTED'",
		doctorID, patientID, recordID, windowStart).Order("created_at DESC, id DESC").First(&activeEvt).Error; err != nil {
		return nil, err
	}
	return &activeEvt, nil
}

// UpdateEventFields 更新紧急事件单指定字段（用于 r.conn() 先行后链上存证回填 fabric_tx_id）
func (r *EmergencyRepository) UpdateEventFields(id uint64, updates map[string]interface{}) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Model(&model.EmergencyAccessEvent{}).Where("id = ?", id).Updates(updates).Error
}

// ListEventsForBurstWindow 按医生与时间窗口拉取未经过 status 过滤的破窗事件元数据，供监管列表准确计算突发次数
func (r *EmergencyRepository) ListEventsForBurstWindow(doctorIDs []uint64, minTime, maxTime time.Time) ([]model.EmergencyAccessEvent, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	if len(doctorIDs) == 0 {
		return []model.EmergencyAccessEvent{}, nil
	}
	var list []model.EmergencyAccessEvent
	err := r.conn().Model(&model.EmergencyAccessEvent{}).
		Select("doctor_id, batch_no, event_no, created_at").
		Where("doctor_id IN ? AND created_at >= ? AND created_at <= ?", doctorIDs, minTime, maxTime).
		Find(&list).Error
	return list, err
}

// CountRecentBreakGlassBursts 统计某医生在窗口期内的破窗突发次数（DOC-11: 按 batch_no 去重，同一批次破窗 N 条病历仅记 1 次突发）
func (r *EmergencyRepository) CountRecentBreakGlassBursts(doctorID uint64, eventTime time.Time) int64 {
	if r.conn() == nil {
		return 0
	}
	var count int64
	windowStart := eventTime.Add(-1 * time.Hour)
	r.conn().Model(&model.EmergencyAccessEvent{}).
		Select("COUNT(DISTINCT COALESCE(NULLIF(batch_no, ''), event_no))").
		Where("doctor_id = ? AND created_at >= ? AND created_at <= ?", doctorID, windowStart, eventTime).
		Scan(&count)
	return count
}

// CountHistoricalViolations 统计某医生近期被裁定违规的破窗历史次数（WP-15 风控引擎数据源收口）
func (r *EmergencyRepository) CountHistoricalViolations(doctorID uint64, days int) int64 {
	count, _ := r.CountHistoricalViolationsWithErr(doctorID, days)
	return count
}

// CountHistoricalViolationsWithErr 统计某医生近期被裁定违规的破窗历史次数并显式返回 r.conn() 错误
func (r *EmergencyRepository) CountHistoricalViolationsWithErr(doctorID uint64, days int) (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	var count int64
	since := time.Now().AddDate(0, 0, -days)
	err := r.conn().Model(&model.EmergencyAccessEvent{}).
		Where("doctor_id = ? AND audit_status = 'CLOSED_VIOLATION' AND created_at >= ?", doctorID, since).
		Count(&count).Error
	if err != nil {
		return 0, err
	}
	return count, nil
}

// HasRecentObjectedOrViolationEvent 检查同一医生在近窗口期内（如 24h）是否对目标患者/病历存在已异议 (OBJECTED) 或违规结案 (CLOSED_VIOLATION) 的破窗记录
func (r *EmergencyRepository) HasRecentObjectedOrViolationEvent(doctorID, patientID, recordID uint64, windowStart time.Time) (bool, error) {
	if r.conn() == nil {
		return false, errors.New("database not initialized")
	}
	q := r.conn().Model(&model.EmergencyAccessEvent{}).
		Where("doctor_id = ? AND (created_at >= ? OR updated_at >= ?) AND (patient_feedback = 'OBJECTED' OR audit_status = 'CLOSED_VIOLATION')",
			doctorID, windowStart, windowStart)
	if recordID > 0 && patientID > 0 {
		q = q.Where("(record_id = ? OR patient_id = ?)", recordID, patientID)
	} else if recordID > 0 {
		q = q.Where("record_id = ?", recordID)
	} else if patientID > 0 {
		q = q.Where("patient_id = ?", patientID)
	}
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// ListRecentActiveEmgs 查询某用户在窗口期内全部有效的紧急破窗事件（跨院调阅绿色通道判定，WP-15 收口）
func (r *EmergencyRepository) ListRecentActiveEmgs(userID uint64, windowStart time.Time) ([]model.EmergencyAccessEvent, error) {
	var list []model.EmergencyAccessEvent
	if r.conn() == nil {
		return list, errors.New("database not initialized")
	}
	err := r.conn().Where("doctor_id = ? AND created_at >= ? AND audit_status != 'CLOSED_VIOLATION' AND patient_feedback != 'OBJECTED'", userID, windowStart).Find(&list).Error
	return list, err
}

// FindPendingFeedbackSiblings 查询同批次（或 24h 内同医生-患者）尚未反馈的关联破窗事件，供患者整批异议级联处置 (PAT-04)
func (r *EmergencyRepository) FindPendingFeedbackSiblings(event model.EmergencyAccessEvent, windowStart time.Time) ([]model.EmergencyAccessEvent, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var list []model.EmergencyAccessEvent
	q := r.conn().Where("doctor_id = ? AND patient_id = ? AND event_no != ? AND (patient_feedback = 'PENDING' OR patient_feedback = '')",
		event.DoctorID, event.PatientID, event.EventNo)
	if event.BatchNo != "" {
		q = q.Where("(batch_no = ? OR created_at >= ?)", event.BatchNo, windowStart)
	} else {
		q = q.Where("created_at >= ?", windowStart)
	}
	err := q.Find(&list).Error
	return list, err
}
