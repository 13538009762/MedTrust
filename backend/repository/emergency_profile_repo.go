package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"medtrust-backend/model"
)

type EmergencyProfileRepository struct {
	db *gorm.DB
}

var DefaultEmergencyProfileRepository = &EmergencyProfileRepository{}

func NewEmergencyProfileRepository(db *gorm.DB) *EmergencyProfileRepository {
	return &EmergencyProfileRepository{db: db}
}

func (r *EmergencyProfileRepository) conn() *gorm.DB {
	if r != nil && r.db != nil {
		return r.db
	}
	return DB
}

func (r *EmergencyProfileRepository) connWithCtx(ctx context.Context) *gorm.DB {
	db := r.conn()
	if db != nil && ctx != nil {
		return db.WithContext(ctx)
	}
	return db
}

func (r *EmergencyProfileRepository) FindByPatientID(patientID uint64) (*model.PatientEmergencyProfile, error) {
	if r.conn() == nil {
		return nil, errors.New("database not initialized")
	}
	var p model.PatientEmergencyProfile
	if err := r.conn().Where("patient_id = ?", patientID).First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// FindByPatientIDs 批量查询指定患者的急救健康档案映射（零 N+1）
func (r *EmergencyProfileRepository) FindByPatientIDs(patientIDs []uint64) (map[uint64]model.PatientEmergencyProfile, error) {
	res := make(map[uint64]model.PatientEmergencyProfile)
	if r.conn() == nil {
		return res, errors.New("database not initialized")
	}
	if len(patientIDs) == 0 {
		return res, nil
	}
	var list []model.PatientEmergencyProfile
	if err := r.conn().Where("patient_id IN ?", patientIDs).Find(&list).Error; err != nil {
		return res, err
	}
	for _, item := range list {
		res[item.PatientID] = item
	}
	return res, nil
}

// Upsert 按 patient_id 原子新建或更新患者急救健康档案，保留最新编辑人身份快照
func (r *EmergencyProfileRepository) Upsert(profile *model.PatientEmergencyProfile) error {
	if r.conn() == nil {
		return errors.New("database not initialized")
	}
	if profile == nil || profile.PatientID == 0 {
		return errors.New("invalid emergency profile")
	}
	now := time.Now()
	profile.CreatedAt = now
	profile.UpdatedAt = now
	return r.conn().Transaction(func(tx *gorm.DB) error {
		updates := map[string]interface{}{
			"blood_type":            profile.BloodType,
			"allergies":             profile.Allergies,
			"chronic_diseases":      profile.ChronicDiseases,
			"emergency_contact":     profile.EmergencyContact,
			"emergency_phone":       profile.EmergencyPhone,
			"updated_by_user_id":    profile.UpdatedByUserID,
			"updated_by_name":       profile.UpdatedByName,
			"updated_by_role":       profile.UpdatedByRole,
			"updated_by_title":      profile.UpdatedByTitle,
			"updated_by_hospital":   profile.UpdatedByHospital,
			"updated_by_department": profile.UpdatedByDepartment,
			"updated_at":            now,
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "patient_id"}},
			DoUpdates: clause.Assignments(updates),
		}).Create(profile).Error; err != nil {
			return err
		}
		var saved model.PatientEmergencyProfile
		if err := tx.Where("patient_id = ?", profile.PatientID).First(&saved).Error; err != nil {
			return err
		}
		profile.ID = saved.ID
		profile.CreatedAt = saved.CreatedAt
		profile.UpdatedAt = saved.UpdatedAt
		return nil
	})
}
