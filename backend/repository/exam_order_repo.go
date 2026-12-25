package repository

import (
	"gorm.io/gorm"
	"context"
	"errors"
	"strings"

	"medtrust-backend/model"
)

// ExamOrderRepository WP-15: 医技检查单数据访问收口
// 将 service 层（encounter_service / ai_diagnostic_service）中直接使用的
// repository.DB.* GORM 查询构建器封装为 repository 方法，领域逻辑不再依赖 GORM。
type ExamOrderRepository struct {
	db *gorm.DB
}

var DefaultExamOrderRepository = &ExamOrderRepository{}

func NewExamOrderRepository(db *gorm.DB) *ExamOrderRepository {
	return &ExamOrderRepository{db: db}
}

func (r *ExamOrderRepository) conn() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return DB
}

func (r *ExamOrderRepository) connWithCtx(ctx context.Context) *gorm.DB {
	db := r.conn()
	if db != nil && ctx != nil {
		return db.WithContext(ctx)
	}
	return db
}

func (r *ExamOrderRepository) ensureDB() error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return nil
}

// CreateExamOrder 创建单个检查单
func (r *ExamOrderRepository) CreateExamOrder(order *model.MedicalExamOrder) error {
	if err := r.ensureDB(); err != nil {
		return err
	}
	return r.conn().Create(order).Error
}

// ListExamOrdersByFilter 检查中心列表查询：按状态/医院/患者过滤，ID 倒序
func (r *ExamOrderRepository) ListExamOrdersByFilter(status string, hospitalID, patientID uint64) ([]model.MedicalExamOrder, error) {
	if err := r.ensureDB(); err != nil {
		return nil, err
	}
	query := r.conn().Model(&model.MedicalExamOrder{})
	if status != "" && status != "ALL" {
		query = query.Where("status = ?", status)
	}
	if hospitalID > 0 {
		query = query.Where("hospital_id = ?", hospitalID)
	}
	if patientID > 0 {
		query = query.Where("patient_id = ?", patientID)
	}
	var list []model.MedicalExamOrder
	err := query.Order("id desc").Find(&list).Error
	return list, err
}

// SaveExamOrder 整体保存检查单更新
func (r *ExamOrderRepository) SaveExamOrder(order *model.MedicalExamOrder) error {
	if err := r.ensureDB(); err != nil {
		return err
	}
	return r.conn().Save(order).Error
}

// FindExamOrdersByRecordID 查询就诊记录下全部检查单
func (r *ExamOrderRepository) FindExamOrdersByRecordID(recordID uint64) ([]model.MedicalExamOrder, error) {
	if err := r.ensureDB(); err != nil {
		return nil, err
	}
	var orders []model.MedicalExamOrder
	err := r.conn().Where("record_id = ?", recordID).Find(&orders).Error
	return orders, err
}

// FindExamOrdersByPatientID 按患者查询全部检查单（ID 正序，用于病历时序轴）
func (r *ExamOrderRepository) FindExamOrdersByPatientID(patientID uint64) ([]model.MedicalExamOrder, error) {
	if err := r.ensureDB(); err != nil {
		return nil, err
	}
	var orders []model.MedicalExamOrder
	err := r.conn().Where("patient_id = ?", patientID).Order("id asc").Find(&orders).Error
	return orders, err
}

// FindExamOrdersByPatientIDs 按患者集合批量查询检查单，消除列表中循环排查传染病风险的 N+1
func (r *ExamOrderRepository) FindExamOrdersByPatientIDs(patientIDs []uint64) ([]model.MedicalExamOrder, error) {
	if err := r.ensureDB(); err != nil {
		return nil, err
	}
	if len(patientIDs) == 0 {
		return []model.MedicalExamOrder{}, nil
	}
	var orders []model.MedicalExamOrder
	err := r.conn().Where("patient_id IN ?", patientIDs).Order("patient_id asc, id asc").Find(&orders).Error
	return orders, err
}

// FindFileIDsByCIDs 按 IPFS CID 批量查询附件 ID 映射
func (r *ExamOrderRepository) FindFileIDsByCIDs(cids []string) (map[string]uint64, error) {
	result := make(map[string]uint64)
	if err := r.ensureDB(); err != nil {
		return result, err
	}
	if len(cids) == 0 {
		return result, nil
	}
	var files []model.MedicalFile
	if err := r.conn().Where("ipfs_cid IN ?", cids).Find(&files).Error; err != nil {
		return result, err
	}
	for _, mf := range files {
		result[mf.IPFSCID] = mf.ID
	}
	return result, nil
}

// UpdateRecordStatusIf 条件更新就诊记录状态（仅当当前状态匹配时生效）
func (r *ExamOrderRepository) UpdateRecordStatusIf(recordID uint64, fromStatus, toStatus string) error {
	if err := r.ensureDB(); err != nil {
		return err
	}
	return r.conn().Model(&model.MedicalRecord{}).
		Where("id = ? AND status = ?", recordID, fromStatus).
		Update("status", toStatus).Error
}

// --- 医技人员展示名清洗所需的关联查询 ---

// FindUserHospitalName 返回技师所属医院名称（任一环节缺失返回空串）
func (r *ExamOrderRepository) FindUserHospitalName(userID uint64) string {
	if err := r.ensureDB(); err != nil {
		return ""
	}
	var u model.User
	if err := r.conn().First(&u, userID).Error; err != nil || u.HospitalID == 0 {
		return ""
	}
	var h model.Hospital
	if err := r.conn().First(&h, u.HospitalID).Error; err != nil {
		return ""
	}
	return h.Name
}

// SaveRecord 整体保存就诊记录更新
func (r *ExamOrderRepository) SaveRecord(rec *model.MedicalRecord) error {
	if err := r.ensureDB(); err != nil {
		return err
	}
	return r.conn().Save(rec).Error
}

// HasTechnicianOwnedFile 校验指定附件是否属于该医技人员在本院承接/回传的检查单关联附件
func (r *ExamOrderRepository) HasTechnicianOwnedFile(technicianID, hospitalID, recordID uint64, ipfsCID string) (bool, error) {
	if err := r.ensureDB(); err != nil {
		return false, err
	}
	ipfsCID = strings.TrimSpace(ipfsCID)
	if technicianID == 0 || hospitalID == 0 || recordID == 0 || ipfsCID == "" {
		return false, nil
	}
	var count int64
	err := r.conn().Model(&model.MedicalExamOrder{}).
		Where("technician_id = ? AND hospital_id = ? AND record_id = ? AND ipfs_cid = ?",
			technicianID, hospitalID, recordID, ipfsCID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}