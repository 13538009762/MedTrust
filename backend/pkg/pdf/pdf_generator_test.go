package pdf

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestGenerateAttestationPDF(t *testing.T) {
	data := AttestationData{
		RecordNo:         "ENC202603129999",
		HospitalName:     "华东第一人民医院",
		EncounterType:    "专家门诊",
		DepartmentName:   "心血管内科",
		PatientName:      "张三",
		PatientIDCard:    "310101199001011234",
		PatientPhone:     "13800138000",
		DoctorName:       "李建国主任医师",
		CreatedAt:        time.Now(),
		ChiefComplaint:   "持续胸痛3小时，伴大汗淋漓",
		PresentIllness:   "患者3小时前突发胸骨后剧烈绞痛，持续不缓解",
		OnsetTime:        "2026-03-12 08:30",
		Duration:         "3小时",
		VitalSigns:       "血压 145/95mmHg, 脉搏 88次/分, 呼吸 20次/分",
		ExamResult:       "心电图提示V1-V4导联ST段抬高0.3mV，肌钙蛋白I阳性",
		InitialDiagnosis: "急性前壁心肌梗死",
		DiagnosticBasis:  "典型胸痛症状伴心电图缺血性改变及心肌标志物升高",
		Diagnosis:        "急性ST段抬高型前壁心肌梗死",
		Etiology:         "冠状动脉粥样硬化伴斑块破裂及急性血栓闭塞",
		TreatmentPlan:    "急诊行经皮冠状动脉介入术(PCI)，予阿司匹林、氯吡格雷双联抗血小板",
		FabricTxID:       "0x9f8e7d6c5b4a3210efedcba0123456789abcdef0123456789abcdef012345678",
		BlockHeight:      108,
		IPFSCID:          "QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG",
		FileHash:         "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		ClinicalHash:     "ca978112ca1bbdcafac231b39a23dc4da78608144160670c3547f480e6085a86",
	}

	pdfBytes, err := GenerateAttestationPDF(data)
	if err != nil {
		t.Fatalf("GenerateAttestationPDF failed: %v", err)
	}

	if len(pdfBytes) < 500 {
		t.Fatalf("PDF output too small: %d bytes", len(pdfBytes))
	}

	outPath := filepath.Join(t.TempDir(), "sample_attestation.pdf")
	if err := os.WriteFile(outPath, pdfBytes, 0644); err != nil {
		t.Fatalf("write sample pdf failed: %v", err)
	}
	t.Logf("Generated valid PDF: %d bytes", len(pdfBytes))
}

func TestGenerateAttestationPDF_MultiPageAndXref(t *testing.T) {
	longParagraph := strings.Repeat("患者持续胸痛伴随放射痛及呼吸困难，复查心肌酶谱及心电图动态演变，需严密监护并持续抗栓治疗。", 12)
	data := AttestationData{
		RecordNo:         "ENC202604018888",
		HospitalName:     "广州第一附属医院",
		EncounterType:    "急诊抢救",
		DepartmentName:   "急诊重症医学科",
		PatientName:      "王五",
		PatientIDCard:    "440101198505051234",
		PatientPhone:     "13900139000",
		DoctorName:       "陈明远主任医师",
		CreatedAt:        time.Date(2026, 4, 1, 14, 30, 0, 0, time.Local),
		ChiefComplaint:   "突发意识障碍伴胸闷气促 2 小时",
		PresentIllness:   longParagraph + "\n" + longParagraph,
		OnsetTime:        "2026-04-01 12:30",
		Duration:         "2小时",
		VitalSigns:       "BP 92/58mmHg, HR 118bpm, SpO2 88%",
		ExamResult:       longParagraph,
		InitialDiagnosis: "急性冠脉综合征合并心源性休克",
		DiagnosticBasis:  "肌钙蛋白显著升高及床旁超声心动图左室射血分数下降",
		Diagnosis:        "急性心肌梗死合并心源性休克",
		Etiology:         "冠状动脉左主干次全闭塞",
		TreatmentPlan:    longParagraph + "\n" + strings.Repeat("多巴胺泵入维持灌注压并准备急诊冠脉介入。", 8),
		FabricTxID:       "0xabcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890",
		BlockHeight:      2048,
		IPFSCID:          "bafybeigdyrzt5sfp7udm7hu76uh7y26nf3efuylqabf3oclgtqy55fbzdi",
		FileHash:         "1111222233334444555566667777888899990000aaaabbbbccccddddeeeeffff",
		ClinicalHash:     "ffff0000eeee1111dddd2222cccc3333bbbb4444aaaa55559999666688887777",
	}

	pdfBytes, err := GenerateAttestationPDF(data)
	if err != nil {
		t.Fatalf("GenerateAttestationPDF failed: %v", err)
	}

	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-1.4\n")) {
		t.Fatalf("missing PDF-1.4 header")
	}
	if !bytes.HasSuffix(bytes.TrimSpace(pdfBytes), []byte("%%EOF")) {
		t.Fatalf("missing %%%%EOF trailer")
	}

	// Verify /Count N >= 2
	countMatch := regexp.MustCompile(`/Count (\d+)`).FindSubmatch(pdfBytes)
	if len(countMatch) < 2 {
		t.Fatalf("missing /Count in Pages object")
	}
	pageCount, err := strconv.Atoi(string(countMatch[1]))
	if err != nil || pageCount < 2 {
		t.Fatalf("expected multi-page PDF (/Count >= 2), got %q", string(countMatch[1]))
	}

	// Verify every xref offset points to exact "<id> 0 obj"
	xrefIdx := bytes.Index(pdfBytes, []byte("\nxref\n"))
	if xrefIdx < 0 {
		t.Fatalf("missing xref table")
	}
	xrefSection := string(pdfBytes[xrefIdx+6:])
	lines := strings.Split(xrefSection, "\n")
	if len(lines) < 3 {
		t.Fatalf("malformed xref table")
	}
	expectedTotalObjs := 6 + 2*pageCount
	if strings.TrimSpace(lines[0]) != fmt.Sprintf("0 %d", expectedTotalObjs+1) {
		t.Fatalf("unexpected xref header %q, want %q", lines[0], fmt.Sprintf("0 %d", expectedTotalObjs+1))
	}
	for i := 1; i <= expectedTotalObjs; i++ {
		fields := strings.Fields(lines[i+1])
		if len(fields) < 3 || fields[2] != "n" {
			t.Fatalf("invalid xref entry %d: %q", i, lines[i+1])
		}
		off, err := strconv.Atoi(fields[0])
		if err != nil || off < 0 || off >= len(pdfBytes) {
			t.Fatalf("out-of-range xref offset %d: %v", i, lines[i+1])
		}
		wantPrefix := fmt.Sprintf("%d 0 obj", i)
		if !bytes.HasPrefix(pdfBytes[off:], []byte(wantPrefix)) {
			t.Fatalf("xref object %d offset %d does not start with %q (got %q)", i, off, wantPrefix, pdfBytes[off:minInt(off+20, len(pdfBytes))])
		}
	}

	// Verify tail credentials & signature are preserved across continuation pages
	for _, needle := range []string{data.FabricTxID, data.ClinicalHash, data.DoctorName} {
		encodedHex := strings.TrimSuffix(strings.TrimPrefix(encodeUTF16BEHex(needle), "<FEFF"), ">")
		if !bytes.Contains(pdfBytes, []byte(encodedHex)) {
			t.Fatalf("expected encoded %q (%s) in multi-page PDF output", needle, encodedHex)
		}
	}
}

func TestGenerateAttestationPDF_DeterministicIssuedAtPageCapAndRow2Truncation(t *testing.T) {
	fixedTime := time.Date(2026, 6, 15, 9, 30, 45, 0, time.UTC)
	base := AttestationData{
		RecordNo:       "ENC202606150001",
		HospitalName:   "广州第一附属医院",
		EncounterType:  "OUTPATIENT",
		DepartmentName: "心血管内科",
		PatientName:    "张三",
		DoctorName:     "李建国",
		CreatedAt:      fixedTime,
		IssuedAt:       fixedTime,
		ChiefComplaint: "活动后胸痛1周",
		Diagnosis:      "冠心病",
		TreatmentPlan:  "规范抗缺血治疗",
	}

	pdf1, err := GenerateAttestationPDF(base)
	if err != nil {
		t.Fatalf("first GenerateAttestationPDF failed: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	pdf2, err := GenerateAttestationPDF(base)
	if err != nil {
		t.Fatalf("second GenerateAttestationPDF failed: %v", err)
	}
	if !bytes.Equal(pdf1, pdf2) {
		t.Fatalf("expected deterministic PDF bytes across seconds when IssuedAt is fixed, got different outputs (len1=%d len2=%d)", len(pdf1), len(pdf2))
	}

	// Verify maxPages <= 50 cap with massive input
	huge := base
	huge.PresentIllness = strings.Repeat("患者反复出现胸骨后闷痛伴放射至左肩背部不适，活动后加重休息后稍缓解，持续监测生命体征与心肌标志物。\n", 2600)
	hugePDF, err := GenerateAttestationPDF(huge)
	if err != nil {
		t.Fatalf("huge GenerateAttestationPDF failed: %v", err)
	}
	countMatch := regexp.MustCompile(`/Count (\d+)`).FindSubmatch(hugePDF)
	if len(countMatch) < 2 {
		t.Fatalf("missing /Count in capped PDF")
	}
	pageCount, err := strconv.Atoi(string(countMatch[1]))
	if err != nil || pageCount > 50 {
		t.Fatalf("expected PDF page count capped at <= 50, got %d", pageCount)
	}

	// Verify drawRow2 truncates overly long left-column value instead of overflowing into right column
	longDept := strings.Repeat("超长科室名称", 15) // 90 runes = 180 display units
	overflow := base
	overflow.DepartmentName = longDept
	overflowPDF, err := GenerateAttestationPDF(overflow)
	if err != nil {
		t.Fatalf("overflow GenerateAttestationPDF failed: %v", err)
	}
	fullLongHex := strings.TrimSuffix(strings.TrimPrefix(encodeUTF16BEHex(longDept), "<FEFF"), ">")
	if bytes.Contains(overflowPDF, []byte(fullLongHex)) {
		t.Fatalf("expected drawRow2 to truncate overly long left-column value, but full untruncated string was emitted")
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
