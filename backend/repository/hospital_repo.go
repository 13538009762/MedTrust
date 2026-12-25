package repository

import (
	"gorm.io/gorm"
	"context"
	"errors"

	"medtrust-backend/model"
)

type HospitalRepository struct {
	db *gorm.DB
}

var DefaultHospitalRepository = &HospitalRepository{}

func NewHospitalRepository(db *gorm.DB) *HospitalRepository {
	return &HospitalRepository{db: db}
}

func (r *HospitalRepository) conn() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return DB
}

func (r *HospitalRepository) connWithCtx(ctx context.Context) *gorm.DB {
	db := r.conn()
	if db != nil && ctx != nil {
		return db.WithContext(ctx)
	}
	return db
}

func (r *HospitalRepository) FindByID(id uint64) (*model.Hospital, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var h model.Hospital
	if err := r.conn().First(&h, id).Error; err != nil {
		return nil, err
	}
	return &h, nil
}

func (r *HospitalRepository) FindByHospitalNo(hospitalNo string) (*model.Hospital, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var h model.Hospital
	if err := r.conn().Where("hospital_no = ?", hospitalNo).First(&h).Error; err != nil {
		return nil, err
	}
	return &h, nil
}

// FindByIDs WP-13: 批量拉取机构并建立 ID 映射 (WHERE id IN，消除列表端点 N+1)
func (r *HospitalRepository) FindByIDs(ids []uint64) (map[uint64]model.Hospital, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	result := make(map[uint64]model.Hospital)
	if len(ids) == 0 {
		return result, nil
	}
	var list []model.Hospital
	if err := r.conn().Where("id IN ?", ids).Find(&list).Error; err != nil {
		return nil, err
	}
	for _, h := range list {
		result[h.ID] = h
	}
	return result, nil
}

// FindDepartmentsByIDs WP-13: 批量拉取科室并建立 ID 映射 (WHERE id IN，消除列表端点 N+1)
func (r *HospitalRepository) FindDepartmentsByIDs(ids []uint64) (map[uint64]model.Department, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	result := make(map[uint64]model.Department)
	if len(ids) == 0 {
		return result, nil
	}
	var list []model.Department
	if err := r.conn().Where("id IN ?", ids).Find(&list).Error; err != nil {
		return nil, err
	}
	for _, d := range list {
		result[d.ID] = d
	}
	return result, nil
}

func (r *HospitalRepository) ListHospitals() ([]model.Hospital, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var list []model.Hospital
	err := r.conn().Find(&list).Error
	return list, err
}

func (r *HospitalRepository) CreateHospital(h *model.Hospital) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Create(h).Error
}

func (r *HospitalRepository) UpdateHospital(id uint64, updates map[string]interface{}) (*model.Hospital, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var h model.Hospital
	if err := r.conn().First(&h, id).Error; err != nil {
		return nil, err
	}
	if err := r.conn().Model(&h).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := r.conn().First(&h, id).Error; err != nil {
		return nil, err
	}
	return &h, nil
}

func (r *HospitalRepository) UpdateHospitalStatus(id uint64, status int8) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Model(&model.Hospital{}).Where("id = ?", id).Update("status", status).Error
}

func (r *HospitalRepository) FindDepartmentByID(id uint64) (*model.Department, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var d model.Department
	if err := r.conn().First(&d, id).Error; err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *HospitalRepository) FindDepartmentByHospAndNo(hospitalID uint64, deptNo string) (*model.Department, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var d model.Department
	if err := r.conn().Where("hospital_id = ? AND dept_no = ?", hospitalID, deptNo).First(&d).Error; err != nil {
		return nil, err
	}
	return &d, nil
}

// FindDepartmentByHospAndName ADM-06: 校验同一医疗机构下是否已存在同名科室
func (r *HospitalRepository) FindDepartmentByHospAndName(hospitalID uint64, name string, excludeID uint64) (*model.Department, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var d model.Department
	q := r.conn().Where("hospital_id = ? AND name = ?", hospitalID, name)
	if excludeID > 0 {
		q = q.Where("id != ?", excludeID)
	}
	if err := q.First(&d).Error; err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *HospitalRepository) ListDepartments(hospitalID uint64) ([]model.Department, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var list []model.Department
	query := r.conn().Model(&model.Department{})
	if hospitalID > 0 {
		query = query.Where("hospital_id = ?", hospitalID)
	}
	err := query.Find(&list).Error
	return list, err
}

func (r *HospitalRepository) CreateDepartment(dept *model.Department) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Create(dept).Error
}

func (r *HospitalRepository) UpdateDepartment(id uint64, updates map[string]interface{}) (*model.Department, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var dept model.Department
	if err := r.conn().First(&dept, id).Error; err != nil {
		return nil, err
	}
	if err := r.conn().Model(&dept).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := r.conn().First(&dept, id).Error; err != nil {
		return nil, err
	}
	return &dept, nil
}

func (r *HospitalRepository) CountUsersByDepartment(deptID uint64) (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	var count int64
	err := r.conn().Model(&model.User{}).Where("department_id = ?", deptID).Count(&count).Error
	return count, err
}

func (r *HospitalRepository) CountRecordsByDepartment(deptID uint64) (int64, error) {
	if r.conn() == nil {
		return 0, errors.New("database not initialized")
	}
	var count int64
	err := r.conn().Model(&model.MedicalRecord{}).Where("department_id = ?", deptID).Count(&count).Error
	return count, err
}

func (r *HospitalRepository) DeleteDepartment(id uint64) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	return r.conn().Delete(&model.Department{}, id).Error
}
