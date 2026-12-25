package service

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"medtrust-backend/model"
	"medtrust-backend/repository"
)

func TestCategory2_ResolveHospitalNameUsesDynamicMap(t *testing.T) {
	hospMap := map[uint64]string{
		1: "自定义第一医院",
		4: "市第四人民医院",
	}
	if got := resolveHospitalName(1, hospMap); got != "自定义第一医院" {
		t.Fatalf("expected renamed hospital from map, got %q", got)
	}
	if got := resolveHospitalName(4, hospMap); got != "市第四人民医院" {
		t.Fatalf("expected hospital #4 from map, got %q", got)
	}
	if got := resolveHospitalName(9, hospMap); got != "医疗机构 #9" {
		t.Fatalf("expected truthful fallback for unmapped id, got %q", got)
	}
	if got := resolveHospitalName(0, hospMap); got != "未知医疗机构" {
		t.Fatalf("expected unknown label for id 0, got %q", got)
	}
}

func TestCategory2_CompleteExamOrderDoesNotFallbackToHardcodedSupervisor(t *testing.T) {
	initEncounterConcurrencyTestEnv(t)

	ts := time.Now().UnixNano()
	hosp := model.Hospital{
		HospitalNo: fmt.Sprintf("HOSP_C2_%d", ts),
		Name:       fmt.Sprintf("动态检验中心医院_%d", ts%10000),
		Level:      "三甲",
		Status:     1,
	}
	if err := repository.DB.Create(&hosp).Error; err != nil {
		t.Fatalf("create hospital failed: %v", err)
	}
	tech := model.User{
		UserNo:     fmt.Sprintf("TECH_C2_%d", ts),
		Username:   fmt.Sprintf("tech_c2_%d", ts),
		RealName:   "周明检验师",
		Role:       "technician",
		HospitalID: hosp.ID,
		Status:     "NORMAL",
	}
	doc := model.User{
		UserNo:     fmt.Sprintf("DOC_C2_%d", ts),
		Username:   fmt.Sprintf("doc_c2_%d", ts),
		RealName:   "孙主治",
		Role:       "doctor",
		HospitalID: hosp.ID,
		Status:     "NORMAL",
	}
	pat := model.User{
		UserNo:   fmt.Sprintf("PAT_C2_%d", ts),
		Username: fmt.Sprintf("pat_c2_%d", ts),
		RealName: "检验测试患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	for _, u := range []*model.User{&tech, &doc, &pat} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user %s failed: %v", u.Username, err)
		}
	}
	rec := model.MedicalRecord{
		RecordNo:      fmt.Sprintf("REC_C2_%d", ts),
		PatientID:     pat.ID,
		DoctorID:      doc.ID,
		HospitalID:    hosp.ID,
		DataType:      "EMR",
		EncounterType: "OUTPATIENT",
		Status:        "PROCESSING_EXAM",
		ExamItems:     "血常规",
		CreatedAt:     time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create record failed: %v", err)
	}
	order := model.MedicalExamOrder{
		OrderNo:    fmt.Sprintf("ORD_C2_%d", ts),
		RecordID:   rec.ID,
		RecordNo:   rec.RecordNo,
		PatientID:  pat.ID,
		DoctorID:   doc.ID,
		HospitalID: hosp.ID,
		ExamItem:   "血常规",
		Status:     "PROCESSING",
		CreatedAt:  time.Now(),
	}
	if err := repository.DB.Create(&order).Error; err != nil {
		t.Fatalf("create exam order failed: %v", err)
	}
	t.Cleanup(func() {
		repository.DB.Unscoped().Delete(&order)
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&tech)
		repository.DB.Unscoped().Delete(&doc)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&hosp)
	})

	_, err := DefaultMedicalService.CompleteExamOrder(CompleteExamOrderParams{
		OrderID:        order.ID,
		TechnicianID:   tech.ID,
		TechnicianName: "", // 刻意留空，验证不回落到写死的“刘主管”
		ExamResult:     "WBC 6.1 x10^9/L",
		ExamConclusion: "未见明显异常",
	})
	if err != nil {
		t.Fatalf("CompleteExamOrder failed: %v", err)
	}

	var updated model.MedicalRecord
	if err := repository.DB.First(&updated, rec.ID).Error; err != nil {
		t.Fatalf("reload record failed: %v", err)
	}
	if strings.Contains(updated.ExamDoctor, "刘主管") || strings.Contains(updated.ExamDoctor, "省立中心医院") {
		t.Fatalf("exam_doctor must NOT fall back to hardcoded 刘主管/省立中心医院, got %q", updated.ExamDoctor)
	}
	if !strings.Contains(updated.ExamDoctor, tech.RealName) || !strings.Contains(updated.ExamDoctor, hosp.Name) {
		t.Fatalf("expected exam_doctor to contain real technician %q and hospital %q, got %q", tech.RealName, hosp.Name, updated.ExamDoctor)
	}
}
