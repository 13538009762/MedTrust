package service

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

func initEncounterConcurrencyTestEnv(t *testing.T) {
	t.Helper()
	cfg, _ := config.LoadConfig("../config/config.yaml")
	if _, err := repository.InitDB(); err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	blockchain.InitBlockchainService(filepath.Join(t.TempDir(), "ledger"), blockchain.FabricGatewayConfig{Mode: "mock"})
	InitMedicalService("mock", cfg.IPFS.APIURL, filepath.Join(t.TempDir(), "ipfs"))
	InitAccessEngine(cfg.Risk.LowThreshold, cfg.Risk.HighThreshold)
}

func TestCompleteEncounterFinal_RejectsAlreadyCompletedOrAnchored(t *testing.T) {
	initEncounterConcurrencyTestEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{
		UserNo:   fmt.Sprintf("P_EC1_%d", ts),
		Username: fmt.Sprintf("p_ec1_%d", ts),
		RealName: "终诊防重患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	doc := model.User{
		UserNo:     fmt.Sprintf("D_EC1_%d", ts),
		Username:   fmt.Sprintf("d_ec1_%d", ts),
		RealName:   "终诊防重医师",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	if err := repository.DB.Create(&pat).Error; err != nil {
		t.Fatalf("create pat failed: %v", err)
	}
	if err := repository.DB.Create(&doc).Error; err != nil {
		t.Fatalf("create doc failed: %v", err)
	}

	// (a) Status == COMPLETED 且 FabricTxID == ""（链上 Outbox 待补偿态）
	recPendingChain := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_EC1A_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		ChiefComplaint: "胸闷",
		Diagnosis:      "原始已终诊诊断A",
		TreatmentPlan:  "原始方案A",
		Status:         "COMPLETED",
		FabricTxID:     "",
		SyncStatus:     SyncStatusRetrying,
		CreatedAt:      time.Now(),
	}
	// (b) 已上链锚定记录（FabricTxID != ""）
	recAnchored := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_EC1B_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		ChiefComplaint: "心悸",
		Diagnosis:      "已上链原始诊断B",
		TreatmentPlan:  "已上链原始方案B",
		Status:         "EXAM_COMPLETED",
		FabricTxID:     fmt.Sprintf("tx_anchored_%d", ts),
		BlockHeight:    100,
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&recPendingChain).Error; err != nil {
		t.Fatalf("create recPendingChain failed: %v", err)
	}
	if err := repository.DB.Create(&recAnchored).Error; err != nil {
		t.Fatalf("create recAnchored failed: %v", err)
	}

	t.Cleanup(func() {
		repository.DB.Where("record_id IN ?", []uint64{recPendingChain.ID, recAnchored.ID}).Delete(&model.MedicalFile{})
		repository.DB.Where("business_id IN ?", []string{recPendingChain.RecordNo, recAnchored.RecordNo}).Delete(&model.ConsistencyTask{})
		repository.DB.Unscoped().Delete(&recPendingChain)
		repository.DB.Unscoped().Delete(&recAnchored)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
	})

	// 断言 (a): 链待补偿态 COMPLETED 记录禁止重调 CompleteEncounterFinal，且 medical_files 不增加
	_, errA := DefaultMedicalService.CompleteEncounterFinal(CompleteEncounterFinalParams{
		RecordID:      recPendingChain.ID,
		DoctorID:      doc.ID,
		Diagnosis:     "二次覆写诊断A",
		TreatmentPlan: "二次覆写方案A",
	})
	if errA == nil || !errors.Is(errA, ErrEncounterAlreadyCompleted) {
		t.Fatalf("【DOC-04】Status=COMPLETED 且 FabricTxID='' 应返回 ErrEncounterAlreadyCompleted，实际 err=%v", errA)
	}
	var fileCountA int64
	repository.DB.Model(&model.MedicalFile{}).Where("record_id = ?", recPendingChain.ID).Count(&fileCountA)
	if fileCountA != 0 {
		t.Fatalf("【DOC-04】拦截重复终诊后 medical_files 应保持 0，实际=%d", fileCountA)
	}

	// 断言 (b): 带 FabricTxID 的已上链记录禁止重调 CompleteEncounterFinal，且 MySQL 字段不得被修改
	_, errB := DefaultMedicalService.CompleteEncounterFinal(CompleteEncounterFinalParams{
		RecordID:      recAnchored.ID,
		DoctorID:      doc.ID,
		Diagnosis:     "非法覆写诊断B",
		TreatmentPlan: "非法覆写方案B",
	})
	if errB == nil || !errors.Is(errB, ErrEncounterAlreadyCompleted) {
		t.Fatalf("【DOC-04】FabricTxID!='' 记录应返回 ErrEncounterAlreadyCompleted，实际 err=%v", errB)
	}
	var reloadedB model.MedicalRecord
	if err := repository.DB.First(&reloadedB, recAnchored.ID).Error; err != nil {
		t.Fatalf("reload recAnchored failed: %v", err)
	}
	if reloadedB.Diagnosis != "已上链原始诊断B" {
		t.Fatalf("【DOC-04】已上链记录 MySQL 诊断字段被覆写！实际=%s", reloadedB.Diagnosis)
	}
}

func TestCompleteEncounterFinal_RejectsWhenPendingExamOrdersExist(t *testing.T) {
	initEncounterConcurrencyTestEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{
		UserNo:   fmt.Sprintf("P_EC2_%d", ts),
		Username: fmt.Sprintf("p_ec2_%d", ts),
		RealName: "待检拦截患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	doc := model.User{
		UserNo:     fmt.Sprintf("D_EC2_%d", ts),
		Username:   fmt.Sprintf("d_ec2_%d", ts),
		RealName:   "待检拦截医师",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	if err := repository.DB.Create(&pat).Error; err != nil {
		t.Fatalf("create pat failed: %v", err)
	}
	if err := repository.DB.Create(&doc).Error; err != nil {
		t.Fatalf("create doc failed: %v", err)
	}

	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_EC2_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "呼吸内科",
		DataType:       "EMR",
		ChiefComplaint: "发热咳嗽",
		Status:         "WAITING_EXAM",
		NeedExam:       true,
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create rec failed: %v", err)
	}

	pendingOrder := model.MedicalExamOrder{
		OrderNo:        fmt.Sprintf("ORD_EC2_%d", ts),
		RecordID:       rec.ID,
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "呼吸内科",
		ExamItem:       "胸部高分辨CT",
		Status:         "PENDING",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&pendingOrder).Error; err != nil {
		t.Fatalf("create pendingOrder failed: %v", err)
	}

	t.Cleanup(func() {
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Where("business_id = ?", rec.RecordNo).Delete(&model.ConsistencyTask{})
		repository.DB.Unscoped().Delete(&pendingOrder)
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
	})

	_, err := DefaultMedicalService.CompleteEncounterFinal(CompleteEncounterFinalParams{
		RecordID:      rec.ID,
		DoctorID:      doc.ID,
		Diagnosis:     "未等检查单强行确诊",
		TreatmentPlan: "强行处置",
	})
	if err == nil || !errors.Is(err, ErrEncounterPendingExams) {
		t.Fatalf("【DOC-04】存在未完成检查单时必须返回 ErrEncounterPendingExams，实际 err=%v", err)
	}
}

func TestCompleteExamOrder_ConcurrentMultiOrders_NoLostUpdateOrStuckState(t *testing.T) {
	initEncounterConcurrencyTestEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{
		UserNo:   fmt.Sprintf("P_EC3_%d", ts),
		Username: fmt.Sprintf("p_ec3_%d", ts),
		RealName: "并发多检患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	doc := model.User{
		UserNo:     fmt.Sprintf("D_EC3_%d", ts),
		Username:   fmt.Sprintf("d_ec3_%d", ts),
		RealName:   "并发多检医师",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	tech1 := model.User{
		UserNo:     fmt.Sprintf("T_EC3A_%d", ts),
		Username:   fmt.Sprintf("tech_ec3a_%d", ts),
		RealName:   "检验技师甲",
		Role:       "technician",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	tech2 := model.User{
		UserNo:     fmt.Sprintf("T_EC3B_%d", ts),
		Username:   fmt.Sprintf("tech_ec3b_%d", ts),
		RealName:   "影像技师乙",
		Role:       "technician",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	for _, u := range []*model.User{&pat, &doc, &tech1, &tech2} {
		if err := repository.DB.Create(u).Error; err != nil {
			t.Fatalf("create user failed: %v", err)
		}
	}

	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_EC3_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "心内科",
		DataType:       "EMR",
		ChiefComplaint: "胸痛待查",
		Status:         "WAITING_EXAM",
		NeedExam:       true,
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create rec failed: %v", err)
	}

	order1 := model.MedicalExamOrder{
		OrderNo:        fmt.Sprintf("ORD_EC3_1_%d", ts),
		RecordID:       rec.ID,
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "心内科",
		ExamItem:       "心肌酶谱检验",
		Status:         "PROCESSING",
		CreatedAt:      time.Now(),
	}
	order2 := model.MedicalExamOrder{
		OrderNo:        fmt.Sprintf("ORD_EC3_2_%d", ts),
		RecordID:       rec.ID,
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "心内科",
		ExamItem:       "十二导联心电图",
		Status:         "PROCESSING",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&order1).Error; err != nil {
		t.Fatalf("create order1 failed: %v", err)
	}
	if err := repository.DB.Create(&order2).Error; err != nil {
		t.Fatalf("create order2 failed: %v", err)
	}

	t.Cleanup(func() {
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Unscoped().Delete(&order1)
		repository.DB.Unscoped().Delete(&order2)
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
		repository.DB.Unscoped().Delete(&tech1)
		repository.DB.Unscoped().Delete(&tech2)
	})

	token1 := fmt.Sprintf("肌钙蛋白I=0.85ng/mL_%d", ts)
	token2 := fmt.Sprintf("V2-V4导联ST段弓背抬高_%d", ts)

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, errs[0] = DefaultMedicalService.CompleteExamOrder(CompleteExamOrderParams{
			OrderID:        order1.ID,
			TechnicianID:   tech1.ID,
			TechnicianName: tech1.RealName,
			ExamResult:     token1,
			ExamConclusion: "心肌损伤标志物显著升高",
		})
	}()
	go func() {
		defer wg.Done()
		<-start
		_, errs[1] = DefaultMedicalService.CompleteExamOrder(CompleteExamOrderParams{
			OrderID:        order2.ID,
			TechnicianID:   tech2.ID,
			TechnicianName: tech2.RealName,
			ExamResult:     token2,
			ExamConclusion: "前壁心肌缺血改变",
		})
	}()
	close(start)
	wg.Wait()

	for i, e := range errs {
		if e != nil {
			t.Fatalf("并发检查单 %d 提交失败: %v", i+1, e)
		}
	}

	var reloaded model.MedicalRecord
	if err := repository.DB.First(&reloaded, rec.ID).Error; err != nil {
		t.Fatalf("reload record failed: %v", err)
	}
	if reloaded.Status != "EXAM_COMPLETED" {
		t.Fatalf("【DOC-05 并发卡死】两张检查单均已回传，病历状态应推进为 EXAM_COMPLETED，实际=%s", reloaded.Status)
	}
	if !strings.Contains(reloaded.ExamResult, token1) || !strings.Contains(reloaded.ExamResult, token2) {
		t.Fatalf("【DOC-05 并发覆盖丢数据】exam_result 必须同时包含两张检查单结果！实际=%s", reloaded.ExamResult)
	}
}

func TestCompleteEncounterFinal_ConcurrentDoubleSubmit_OnlyOneSucceedsAndRemainsVerified(t *testing.T) {
	initEncounterConcurrencyTestEnv(t)
	ts := time.Now().UnixNano()

	pat := model.User{
		UserNo:   fmt.Sprintf("P_EC4_%d", ts),
		Username: fmt.Sprintf("p_ec4_%d", ts),
		RealName: "并发终诊患者",
		Role:     "patient",
		Status:   "NORMAL",
	}
	doc := model.User{
		UserNo:     fmt.Sprintf("D_EC4_%d", ts),
		Username:   fmt.Sprintf("d_ec4_%d", ts),
		RealName:   "并发终诊医师",
		Role:       "doctor",
		HospitalID: 1,
		Status:     "NORMAL",
	}
	if err := repository.DB.Create(&pat).Error; err != nil {
		t.Fatalf("create pat failed: %v", err)
	}
	if err := repository.DB.Create(&doc).Error; err != nil {
		t.Fatalf("create doc failed: %v", err)
	}

	rec := model.MedicalRecord{
		RecordNo:       fmt.Sprintf("REC_EC4_%d", ts),
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "呼吸内科",
		DataType:       "EMR",
		ChiefComplaint: "反复咳嗽咳痰5天",
		Symptoms:       "发热伴黄痰",
		ExamResult:     "【血常规】WBC 12.6×10^9/L",
		Status:         "EXAM_COMPLETED",
		NeedExam:       true,
		CreatedAt:      time.Now().UTC().Truncate(time.Second),
	}
	if err := repository.DB.Create(&rec).Error; err != nil {
		t.Fatalf("create rec failed: %v", err)
	}

	doneOrder := model.MedicalExamOrder{
		OrderNo:        fmt.Sprintf("ORD_EC4_%d", ts),
		RecordID:       rec.ID,
		PatientID:      pat.ID,
		DoctorID:       doc.ID,
		HospitalID:     1,
		DepartmentName: "呼吸内科",
		ExamItem:       "血常规",
		Status:         "COMPLETED",
		ExamResult:     "WBC 12.6×10^9/L",
		CreatedAt:      time.Now(),
	}
	if err := repository.DB.Create(&doneOrder).Error; err != nil {
		t.Fatalf("create doneOrder failed: %v", err)
	}

	t.Cleanup(func() {
		repository.DB.Where("record_id = ?", rec.ID).Delete(&model.MedicalFile{})
		repository.DB.Where("business_id = ?", rec.RecordNo).Delete(&model.ConsistencyTask{})
		repository.DB.Unscoped().Delete(&doneOrder)
		repository.DB.Unscoped().Delete(&rec)
		repository.DB.Unscoped().Delete(&pat)
		repository.DB.Unscoped().Delete(&doc)
	})

	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]*model.MedicalRecord, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		idx := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[idx], errs[idx] = DefaultMedicalService.CompleteEncounterFinal(CompleteEncounterFinalParams{
				RecordID:      rec.ID,
				DoctorID:      doc.ID,
				Diagnosis:     fmt.Sprintf("社区获得性肺炎_请求%d", idx+1),
				Etiology:      "细菌性肺部感染",
				TreatmentPlan: "头孢呋辛酯抗感染及对症止咳化痰",
			})
		}()
	}
	close(start)
	wg.Wait()

	successCount := 0
	conflictCount := 0
	for i, e := range errs {
		if e == nil && results[i] != nil {
			successCount++
		} else if errors.Is(e, ErrEncounterAlreadyCompleted) {
			conflictCount++
		} else {
			t.Fatalf("并发终诊第 %d 路返回非预期错误: %v", i+1, e)
		}
	}
	if successCount != 1 || conflictCount != 1 {
		t.Fatalf("【DOC-05 并发双写】预期恰有 1 路成功 + 1 路返回 ErrEncounterAlreadyCompleted，实际 success=%d conflict=%d errs=%v",
			successCount, conflictCount, errs)
	}

	var files []model.MedicalFile
	if err := repository.DB.Where("record_id = ?", rec.ID).Find(&files).Error; err != nil {
		t.Fatalf("query medical_files failed: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("【DOC-05 并发双写】medical_files 应仅有 1 份归档 PDF，实际=%d", len(files))
	}

	reloaded, err := DefaultMedicalService.GetRecordByID(rec.ID)
	if err != nil || reloaded == nil {
		t.Fatalf("GetRecordByID failed: %v", err)
	}
	DefaultMedicalService.VerifyRecord(reloaded)
	if !reloaded.Verified || reloaded.IsTampered {
		t.Fatalf("【DOC-05 验真失败】并发终诊后链上验真应保持 VERIFIED，实际 verified=%v is_tampered=%v reason=%s",
			reloaded.Verified, reloaded.IsTampered, reloaded.TamperReason)
	}
}
