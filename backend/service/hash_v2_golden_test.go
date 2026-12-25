package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"medtrust-backend/model"
)

type hashV2GoldenRecord struct {
	RecordNo         string `json:"record_no"`
	PatientID        uint64 `json:"patient_id"`
	DoctorID         uint64 `json:"doctor_id"`
	HospitalID       uint64 `json:"hospital_id"`
	DataType         string `json:"data_type"`
	Title            string `json:"title"`
	EncounterType    string `json:"encounter_type"`
	DepartmentName   string `json:"department_name"`
	OnsetTime        string `json:"onset_time"`
	Duration         string `json:"duration"`
	Symptoms         string `json:"symptoms"`
	Etiology         string `json:"etiology"`
	TreatmentPlan    string `json:"treatment_plan"`
	Diagnosis        string `json:"diagnosis"`
	ChiefComplaint   string `json:"chief_complaint"`
	PresentIllness   string `json:"present_illness"`
	VitalSigns       string `json:"vital_signs"`
	InitialDiagnosis string `json:"initial_diagnosis"`
	DiagnosticBasis  string `json:"diagnostic_basis"`
	NeedExam         bool   `json:"need_exam"`
	ExamItems        string `json:"exam_items"`
	ExamReason       string `json:"exam_reason"`
	ExamResult       string `json:"exam_result"`
	ExamDoctor       string `json:"exam_doctor"`
	ExamTime         string `json:"exam_time"`
	CreatedAt        string `json:"created_at"`
}

type hashV2GoldenFile struct {
	FileHash string `json:"file_hash"`
	IPFSCID  string `json:"ipfs_cid"`
	FileName string `json:"file_name"`
}

type hashV2GoldenVector struct {
	Name            string             `json:"name"`
	Record          hashV2GoldenRecord `json:"record"`
	PrimaryFileHash string             `json:"primary_file_hash"`
	Files           []hashV2GoldenFile `json:"files"`
	ExpectedHash    string             `json:"expected_hash"`
}

func TestComputeRecordHashV2_GoldenVectors(t *testing.T) {
	path := filepath.Join("..", "..", "tests", "golden", "record_hash_v2_vectors.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden vectors failed: %v", err)
	}

	var vectors []hashV2GoldenVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatalf("unmarshal golden vectors failed: %v", err)
	}
	if len(vectors) < 5 {
		t.Fatalf("expected at least 5 golden vectors, got %d", len(vectors))
	}

	for _, vec := range vectors {
		vec := vec
		t.Run(vec.Name, func(t *testing.T) {
			var createdAt time.Time
			if vec.Record.CreatedAt != "" {
				parsed, err := time.Parse(time.RFC3339Nano, vec.Record.CreatedAt)
				if err != nil {
					t.Fatalf("parse created_at %q: %v", vec.Record.CreatedAt, err)
				}
				createdAt = parsed
			}

			rec := model.MedicalRecord{
				RecordNo:         vec.Record.RecordNo,
				PatientID:        vec.Record.PatientID,
				DoctorID:         vec.Record.DoctorID,
				HospitalID:       vec.Record.HospitalID,
				DataType:         vec.Record.DataType,
				Title:            vec.Record.Title,
				EncounterType:    vec.Record.EncounterType,
				DepartmentName:   vec.Record.DepartmentName,
				OnsetTime:        vec.Record.OnsetTime,
				Duration:         vec.Record.Duration,
				Symptoms:         vec.Record.Symptoms,
				Etiology:         vec.Record.Etiology,
				TreatmentPlan:    vec.Record.TreatmentPlan,
				Diagnosis:        vec.Record.Diagnosis,
				ChiefComplaint:   vec.Record.ChiefComplaint,
				PresentIllness:   vec.Record.PresentIllness,
				VitalSigns:       vec.Record.VitalSigns,
				InitialDiagnosis: vec.Record.InitialDiagnosis,
				DiagnosticBasis:  vec.Record.DiagnosticBasis,
				NeedExam:         vec.Record.NeedExam,
				ExamItems:        vec.Record.ExamItems,
				ExamReason:       vec.Record.ExamReason,
				ExamResult:       vec.Record.ExamResult,
				ExamDoctor:       vec.Record.ExamDoctor,
				ExamTime:         vec.Record.ExamTime,
				CreatedAt:        createdAt,
			}

			files := make([]model.MedicalFile, 0, len(vec.Files))
			for _, f := range vec.Files {
				files = append(files, model.MedicalFile{
					FileHash: f.FileHash,
					IPFSCID:  f.IPFSCID,
					FileName: f.FileName,
				})
			}

			got := ComputeRecordHashV2WithFiles(&rec, vec.PrimaryFileHash, files)
			if got != vec.ExpectedHash {
				t.Fatalf("vector %s hash mismatch:\n  got:      %s\n  expected: %s", vec.Name, got, vec.ExpectedHash)
			}
		})
	}
}
