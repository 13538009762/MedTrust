package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"
)

// AttestationData 医疗病历规范凭证数据模型
type AttestationData struct {
	RecordNo         string
	HospitalName     string
	EncounterType    string
	DepartmentName   string
	PatientName      string
	PatientIDCard    string
	PatientPhone     string
	DoctorName       string
	CreatedAt        time.Time
	IssuedAt         time.Time
	ChiefComplaint   string
	PresentIllness   string
	OnsetTime        string
	Duration         string
	VitalSigns       string
	ExamResult       string
	InitialDiagnosis string
	DiagnosticBasis  string
	Diagnosis        string
	Etiology         string
	TreatmentPlan    string
	SOAPContent      string
	FabricTxID       string
	BlockHeight      uint64
	IPFSCID          string
	FileHash         string
	ClinicalHash     string
}

// encodeUTF16BEHex 将字符串转为 UniGB-UTF16-H 规范的 UTF-16BE 16 进制字符串（带 BOM <FEFF...>）
func encodeUTF16BEHex(s string) string {
	runes := []rune(s)
	u16 := utf16.Encode(runes)
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, code := range u16 {
		b.WriteString(fmt.Sprintf("%04X", code))
	}
	b.WriteString(">")
	return b.String()
}

const maxPDFPages = 50

// truncateDisplayWidth 按中英文显示宽度（汉字=2，ASCII=1）截断单行文本，防止双列重叠或越界
func truncateDisplayWidth(s string, maxUnits int) string {
	if maxUnits <= 0 {
		return ""
	}
	runes := []rune(s)
	total := 0
	for _, r := range runes {
		if r <= 0x7F {
			total++
		} else {
			total += 2
		}
	}
	if total <= maxUnits {
		return s
	}
	if maxUnits <= 3 {
		return strings.Repeat(".", maxUnits)
	}
	limit := maxUnits - 3
	units := 0
	end := 0
	for end < len(runes) {
		w := 2
		if runes[end] <= 0x7F {
			w = 1
		}
		if units+w > limit {
			break
		}
		units += w
		end++
	}
	return string(runes[:end]) + "..."
}

// GenerateAttestationPDF 生成符合 PDF 1.4 标准的合法二进制电子病历存证文档
func GenerateAttestationPDF(data AttestationData) ([]byte, error) {
	if data.HospitalName == "" {
		data.HospitalName = "MedTrust 医疗可信协同中心"
	}
	if data.EncounterType == "" {
		data.EncounterType = "门诊就诊"
	}
	if data.DepartmentName == "" {
		data.DepartmentName = "综合门诊"
	}
	if data.DoctorName == "" {
		data.DoctorName = "经治责任医师"
	}
	if data.PatientName == "" {
		data.PatientName = "匿名患者"
	}
	if data.CreatedAt.IsZero() {
		data.CreatedAt = time.Now()
	}
	if data.IssuedAt.IsZero() {
		data.IssuedAt = data.CreatedAt
	}

	// 构造多页 PDF 内容流 (Content Streams)，并严格限制最大页数防止超大输入内存放大
	var pages []*bytes.Buffer
	var stream *bytes.Buffer
	curY := 760
	truncated := false

	startPage := func(isFirst bool) bool {
		if !isFirst && len(pages) >= maxPDFPages {
			if !truncated && stream != nil {
				truncated = true
				stream.WriteString("BT\n0.75 0.15 0.15 rg\n/F2 8 Tf\n52 56 Td\n")
				stream.WriteString(encodeUTF16BEHex(fmt.Sprintf("（文档内容超过 %d 页安全上限，剩余内容已按规范截断）", maxPDFPages)))
				stream.WriteString(" Tj\nET\n")
			}
			return false
		}
		stream = &bytes.Buffer{}
		pages = append(pages, stream)

		if isFirst {
			// 首页深蓝标题栏矩形 (x=40, y=780, w=515, h=42)
			stream.WriteString("q\n")
			stream.WriteString("0.09 0.28 0.58 rg\n")
			stream.WriteString("40 780 515 42 re f\n")
			stream.WriteString("0.2 0.45 0.75 RG 1.5 w\n")
			stream.WriteString("40 780 515 42 re S\n")
			stream.WriteString("Q\n")

			// 标题文字 (白色)
			stream.WriteString("BT\n1 1 1 rg\n/F2 15 Tf\n55 795 Td\n")
			stream.WriteString(encodeUTF16BEHex(fmt.Sprintf("【%s】临床规范电子病历存证凭据", data.HospitalName)))
			stream.WriteString(" Tj\nET\n")

			// 首页主体外框
			stream.WriteString("q\n0.85 0.88 0.92 RG 1 w\n40 50 515 720 re S\nQ\n")
			curY = 760
			return true
		}

		// 续页简洁标题栏 (x=40, y=792, w=515, h=26)
		stream.WriteString("q\n")
		stream.WriteString("0.09 0.28 0.58 rg\n")
		stream.WriteString("40 792 515 26 re f\n")
		stream.WriteString("0.2 0.45 0.75 RG 1 w\n")
		stream.WriteString("40 792 515 26 re S\n")
		stream.WriteString("Q\n")

		contTitle := fmt.Sprintf("【%s】临床规范电子病历存证凭据（续页）", data.HospitalName)
		if data.RecordNo != "" {
			contTitle = fmt.Sprintf("%s - %s", contTitle, data.RecordNo)
		}
		stream.WriteString("BT\n1 1 1 rg\n/F2 11 Tf\n55 801 Td\n")
		stream.WriteString(encodeUTF16BEHex(contTitle))
		stream.WriteString(" Tj\nET\n")

		// 续页主体外框
		stream.WriteString("q\n0.85 0.88 0.92 RG 1 w\n40 50 515 735 re S\nQ\n")
		curY = 778
		return true
	}

	ensureSpace := func(needed int) bool {
		if truncated {
			return false
		}
		if curY-needed < 68 {
			return startPage(false)
		}
		return true
	}

	startPage(true)

	// 辅助绘制水平分割线
	drawHLine := func(y int) {
		if truncated {
			return
		}
		stream.WriteString(fmt.Sprintf("q 0.88 0.90 0.94 RG 0.75 w 45 %d m 550 %d l S Q\n", y, y))
	}

	// 辅助绘制区块小标题
	drawSectionTitle := func(title string) {
		if !ensureSpace(44) {
			return
		}
		curY -= 18
		stream.WriteString("q 0.94 0.96 0.98 rg 45 " + fmt.Sprintf("%d", curY-4) + " 505 18 re f Q\n")
		stream.WriteString("BT\n0.09 0.28 0.58 rg\n/F2 10 Tf\n")
		stream.WriteString(fmt.Sprintf("52 %d Td\n", curY))
		stream.WriteString(encodeUTF16BEHex(title))
		stream.WriteString(" Tj\nET\n")
		curY -= 8
	}

	// 辅助输出键值对单行（按列宽安全截断，杜绝左列侵入右列或右列越界）
	drawRow2 := func(k1, v1, k2, v2 string) {
		if !ensureSpace(18) {
			return
		}
		curY -= 15
		col1Limit := 72
		if k2 != "" {
			col1Limit = 36
		}
		col1Text := truncateDisplayWidth(fmt.Sprintf("%-6s %s", k1, v1), col1Limit)
		stream.WriteString("BT\n0.2 0.2 0.2 rg\n/F2 8.5 Tf\n")
		stream.WriteString(fmt.Sprintf("52 %d Td\n", curY))
		stream.WriteString(encodeUTF16BEHex(col1Text))
		stream.WriteString(" Tj\nET\n")

		if k2 != "" {
			col2Text := truncateDisplayWidth(fmt.Sprintf("%-6s %s", k2, v2), 34)
			stream.WriteString("BT\n0.2 0.2 0.2 rg\n/F2 8.5 Tf\n")
			stream.WriteString(fmt.Sprintf("310 %d Td\n", curY))
			stream.WriteString(encodeUTF16BEHex(col2Text))
			stream.WriteString(" Tj\nET\n")
		}
	}

	// 辅助输出换行长文本（支持换行符、自动分页与最大页数安全截断）
	drawLongText := func(label, content string) {
		if content == "" {
			content = "无特殊记录 / 暂缺"
		}
		if !ensureSpace(32) {
			return
		}
		curY -= 15
		stream.WriteString("BT\n0.15 0.15 0.15 rg\n/F2 8.5 Tf\n")
		stream.WriteString(fmt.Sprintf("52 %d Td\n", curY))
		stream.WriteString(encodeUTF16BEHex(label + ": "))
		stream.WriteString(" Tj\nET\n")

		normalized := strings.ReplaceAll(content, "\r\n", "\n")
		paragraphs := strings.Split(normalized, "\n")
		// 按显示宽度折行 (每行约 36 个汉字 / 72 个 ASCII 字符)
		const maxUnitsPerLine = 72
		for _, para := range paragraphs {
			if truncated {
				return
			}
			runes := []rune(para)
			if len(runes) == 0 {
				if !ensureSpace(16) {
					return
				}
				curY -= 10
				continue
			}
			for start := 0; start < len(runes); {
				units := 0
				end := start
				for end < len(runes) {
					w := 2
					if runes[end] <= 0x7F {
						w = 1
					}
					if end > start && units+w > maxUnitsPerLine {
						break
					}
					units += w
					end++
				}
				chunk := string(runes[start:end])
				if !ensureSpace(16) {
					return
				}
				curY -= 13
				stream.WriteString("BT\n0.25 0.25 0.25 rg\n/F2 8 Tf\n")
				stream.WriteString(fmt.Sprintf("65 %d Td\n", curY))
				stream.WriteString(encodeUTF16BEHex(chunk))
				stream.WriteString(" Tj\nET\n")
				start = end
			}
		}
	}

	// 2. 基础就诊信息
	drawSectionTitle("一、就诊档案与经治机构")
	drawRow2("病历编号:", data.RecordNo, "就诊类型:", data.EncounterType)
	drawRow2("接诊科室:", data.DepartmentName, "就诊时间:", data.CreatedAt.Format("2006-01-02 15:04:05"))
	drawRow2("患者姓名:", data.PatientName, "身份证号:", data.PatientIDCard)
	drawRow2("联系电话:", data.PatientPhone, "经治医师:", data.DoctorName)
	curY -= 4
	drawHLine(curY)

	// 3. 临床病情与诊治明细
	drawSectionTitle("二、临床病情与诊治明细")
	drawRow2("发病时间:", data.OnsetTime, "持续病程:", data.Duration)
	drawLongText("主诉症状", data.ChiefComplaint)
	drawLongText("现病史", data.PresentIllness)
	drawLongText("生命体征", data.VitalSigns)
	if data.ExamResult != "" {
		drawLongText("辅助检查及医技结论", data.ExamResult)
	}
	if data.InitialDiagnosis != "" {
		drawLongText("初步诊断及依据", fmt.Sprintf("%s (%s)", data.InitialDiagnosis, data.DiagnosticBasis))
	}
	drawLongText("最终确诊", data.Diagnosis)
	if data.Etiology != "" {
		drawLongText("病因分析与诱因", data.Etiology)
	}
	drawLongText("处置与治疗方案", data.TreatmentPlan)
	if strings.TrimSpace(data.SOAPContent) != "" {
		drawLongText("规范临床 SOAP 病历全文", strings.TrimSpace(data.SOAPContent))
	}
	curY -= 4
	drawHLine(curY)

	// 4. 区块链分布式账本与 IPFS 存证凭据
	drawSectionTitle("三、区块链分布式账本与密码学存证背书")
	if ensureSpace(24) {
		stream.WriteString("BT\n0.05 0.45 0.25 rg\n/F2 8.5 Tf\n")
		stream.WriteString(fmt.Sprintf("52 %d Td\n", curY-14))
		stream.WriteString(encodeUTF16BEHex("● 联盟链网络: Hyperledger Fabric 2.5 (通道: medicalchannel, 合约: medical_contract, 加密: AES-256-GCM AAD)"))
		stream.WriteString(" Tj\nET\n")
		curY -= 15
	}

	drawRow2("存证区块高度:", fmt.Sprintf("#%d", data.BlockHeight), "", "")
	drawLongText("存证交易 TxID", data.FabricTxID)
	drawLongText("IPFS 密文寻址 CID", data.IPFSCID)
	drawLongText("原始附件哈希 (FileHash)", data.FileHash)
	drawLongText("临床综合摘要哈希 (ClinicalHash)", data.ClinicalHash)
	curY -= 4
	drawHLine(curY)

	// 5. 防伪声明与电子防伪签章
	drawSectionTitle("四、电子防伪与安全验真声明")
	if ensureSpace(38) {
		stream.WriteString("BT\n0.4 0.4 0.4 rg\n/F2 7.5 Tf\n")
		stream.WriteString(fmt.Sprintf("52 %d Td\n", curY-12))
		stream.WriteString(encodeUTF16BEHex("1. 本凭证由 MedTrust 平台基于国密及国际密码学算法生成，具有不可篡改与防抵赖特性。"))
		stream.WriteString(" Tj\nET\n")
		stream.WriteString("BT\n0.4 0.4 0.4 rg\n/F2 7.5 Tf\n")
		stream.WriteString(fmt.Sprintf("52 %d Td\n", curY-24))
		stream.WriteString(encodeUTF16BEHex("2. 任何字段修改将导致链上 ClinicalHash 校验失败。真伪核验请登录平台安全验真中心。"))
		stream.WriteString(" Tj\nET\n")
		curY -= 26
	}

	// 签章栏（采用确定性 IssuedAt，保证重放生成与验真字节完全一致）
	if ensureSpace(42) {
		stream.WriteString("BT\n0.09 0.28 0.58 rg\n/F2 8.5 Tf\n")
		stream.WriteString(fmt.Sprintf("340 %d Td\n", curY-14))
		stream.WriteString(encodeUTF16BEHex(fmt.Sprintf("出具医生电子签章: %s", data.DoctorName)))
		stream.WriteString(" Tj\nET\n")

		stream.WriteString("BT\n0.4 0.4 0.4 rg\n/F2 7.5 Tf\n")
		stream.WriteString(fmt.Sprintf("340 %d Td\n", curY-26))
		stream.WriteString(encodeUTF16BEHex(fmt.Sprintf("签发时间: %s", data.IssuedAt.Format("2006-01-02 15:04:05"))))
		stream.WriteString(" Tj\nET\n")
	}

	totalPages := len(pages)
	for idx, p := range pages {
		p.WriteString("BT\n0.45 0.45 0.45 rg\n/F2 8 Tf\n")
		p.WriteString("265 32 Td\n")
		p.WriteString(encodeUTF16BEHex(fmt.Sprintf("第 %d / %d 页", idx+1, totalPages)))
		p.WriteString(" Tj\nET\n")
	}

	// 组装完整的多页标准 PDF 1.4 对象体系
	totalObjs := 6 + 2*totalPages
	var pdf bytes.Buffer
	offsets := make([]int, totalObjs+1) // 对象 1 到 totalObjs

	pdf.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")

	// 1 0 obj: Catalog
	offsets[1] = pdf.Len()
	pdf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")

	// 2 0 obj: Pages
	var kidsBuilder strings.Builder
	for i := 0; i < totalPages; i++ {
		if i > 0 {
			kidsBuilder.WriteByte(' ')
		}
		kidsBuilder.WriteString(fmt.Sprintf("%d 0 R", 7+2*i))
	}
	offsets[2] = pdf.Len()
	pdf.WriteString(fmt.Sprintf("2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", kidsBuilder.String(), totalPages))

	// 3 0 obj: Font F1 (Standard Helvetica)
	offsets[3] = pdf.Len()
	pdf.WriteString("3 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n")

	// 4 0 obj: Font F2 (STSong-Light Type0 CID Font with UniGB-UTF16-H)
	offsets[4] = pdf.Len()
	pdf.WriteString("4 0 obj\n<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UTF16-H /DescendantFonts [5 0 R] >>\nendobj\n")

	// 5 0 obj: Descendant CIDFont
	offsets[5] = pdf.Len()
	pdf.WriteString("5 0 obj\n<< /Type /Font /Subtype /CIDFontType2 /BaseFont /STSong-Light ")
	pdf.WriteString("/CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 4 >> ")
	pdf.WriteString("/FontDescriptor 6 0 R /DW 1000 >>\nendobj\n")

	// 6 0 obj: FontDescriptor
	offsets[6] = pdf.Len()
	pdf.WriteString("6 0 obj\n<< /Type /FontDescriptor /FontName /STSong-Light /Flags 32 /ItalicAngle 0 ")
	pdf.WriteString("/Ascent 880 /Descent -120 /CapHeight 880 /StemV 80 >>\nendobj\n")

	// 7..totalObjs: Page + Content stream pairs
	for i := 0; i < totalPages; i++ {
		pageObjID := 7 + 2*i
		contentObjID := pageObjID + 1
		contentBytes := pages[i].Bytes()

		offsets[pageObjID] = pdf.Len()
		pdf.WriteString(fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595.28 841.89] ", pageObjID))
		pdf.WriteString("/Resources << /Font << /F1 3 0 R /F2 4 0 R >> /ProcSet [/PDF /Text /ImageB /ImageC /ImageI] >> ")
		pdf.WriteString(fmt.Sprintf("/Contents %d 0 R >>\nendobj\n", contentObjID))

		offsets[contentObjID] = pdf.Len()
		pdf.WriteString(fmt.Sprintf("%d 0 obj\n<< /Length %d >>\nstream\n", contentObjID, len(contentBytes)))
		pdf.Write(contentBytes)
		pdf.WriteString("\nendstream\nendobj\n")
	}

	// xref table
	xrefOffset := pdf.Len()
	pdf.WriteString("xref\n")
	pdf.WriteString(fmt.Sprintf("0 %d\n", totalObjs+1))
	pdf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= totalObjs; i++ {
		pdf.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[i]))
	}

	// trailer
	pdf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n", totalObjs+1))
	pdf.WriteString(fmt.Sprintf("%d\n%%%%EOF\n", xrefOffset))

	return pdf.Bytes(), nil
}
