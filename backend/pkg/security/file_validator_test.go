package security

import (
	"encoding/base64"
	"testing"
)

func TestValidateMedicalFile_AllowedTypes(t *testing.T) {
	// PDF magic bytes: %PDF-
	pdfBytes := append([]byte("%PDF-1.4\n"), make([]byte, 100)...)
	if err := ValidateMedicalFile("case_report.pdf", pdfBytes); err != nil {
		t.Fatalf("正常 PDF 文件应校验通过: %v", err)
	}

	// PNG magic bytes: \x89PNG\r\n\x1a\n
	pngBytes := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 100)...)
	if err := ValidateMedicalFile("ct_scan.png", pngBytes); err != nil {
		t.Fatalf("正常 PNG 影像应校验通过: %v", err)
	}

	// Plain text
	txtBytes := []byte("临床电子病历纯文本记录")
	if err := ValidateMedicalFile("record.txt", txtBytes); err != nil {
		t.Fatalf("正常 TXT 文件应校验通过: %v", err)
	}
}

func TestValidateMedicalFile_RejectsDangerousExtensions(t *testing.T) {
	fakeData := []byte("echo 'malicious payload'")
	badFiles := []string{"malware.exe", "trojan.sh", "backdoor.php", "script.vbs", "exploit.bat", "no_extension_payload"}

	for _, bf := range badFiles {
		if err := ValidateMedicalFile(bf, fakeData); err == nil {
			t.Fatalf("预期拒绝危险/无扩展名文件 %s，但未报错", bf)
		}
	}
}

func TestValidateMedicalFile_RejectsDisguisedExecutable(t *testing.T) {
	// DOS executable magic bytes: MZ...
	dosExeBytes := append([]byte("MZ\x90\x00\x03\x00\x00\x00"), make([]byte, 200)...)
	// 即使伪装成 .pdf 扩展名，头部 MIME 嗅探仍会被捕获
	if err := ValidateMedicalFile("disguised_trojan.pdf", dosExeBytes); err == nil {
		t.Fatalf("伪装成 PDF 的可执行文件应被检测拦截")
	}
}

func TestValidateImageFile(t *testing.T) {
	pngBytes := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 100)...)
	if err := ValidateImageFile("avatar.png", pngBytes); err != nil {
		t.Fatalf("合法 PNG 头像应通过: %v", err)
	}

	fakeText := []byte("this is plain text not an image")
	if err := ValidateImageFile("avatar.jpg", fakeText); err == nil {
		t.Fatalf("非图片伪造为 JPG 应被拦截")
	}
}

func TestValidateMedicalFile_PositiveMagicAndActivePDFBlocking(t *testing.T) {
	// 1. 合法 JPEG / JSON / DICOM 应通过
	jpgBytes := append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'}, make([]byte, 32)...)
	if err := ValidateMedicalFile("xray.jpg", jpgBytes); err != nil {
		t.Fatalf("合法 JPEG 应通过: %v", err)
	}
	jsonBytes := []byte(`{"lab":"WBC","value":6.5}`)
	if err := ValidateMedicalFile("lab.json", jsonBytes); err != nil {
		t.Fatalf("合法 JSON 应通过: %v", err)
	}
	dcmBytes := append(make([]byte, 128), []byte("DICM\x02\x00\x00\x00")...)
	if err := ValidateMedicalFile("ct.dcm", dcmBytes); err != nil {
		t.Fatalf("合法 Part-10 DICOM 应通过: %v", err)
	}

	// 2. 扩展名与实际魔数不符（正向校验）必须拒绝
	if err := ValidateMedicalFile("fake.png", []byte("plain text pretending to be png")); err == nil {
		t.Fatalf("非 PNG 魔数伪装为 .png 应被拦截")
	}
	if err := ValidateMedicalFile("fake.jpg", []byte("%PDF-1.4\nnot a jpeg")); err == nil {
		t.Fatalf("PDF 内容伪装为 .jpg 应被拦截")
	}
	if err := ValidateMedicalFile("fake.pdf", []byte("plain text pretending to be pdf")); err == nil {
		t.Fatalf("非 PDF 魔数伪装为 .pdf 应被拦截")
	}
	if err := ValidateMedicalFile("broken.json", []byte("<html><script>alert(1)</script></html>")); err == nil {
		t.Fatalf("非法 JSON / HTML 内容伪装为 .json 应被拦截")
	}

	// 3. 含活动脚本/动作的危险 PDF 必须拦截
	activePDFs := map[string][]byte{
		"javascript":     []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Names << /JavaScript 2 0 R >> >>\nendobj\n%%EOF"),
		"js_short":       []byte("%PDF-1.4\n1 0 obj\n<< /S /JS /JS (app.alert(1)) >>\nendobj\n%%EOF"),
		"openaction":     []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog /OpenAction 2 0 R >>\nendobj\n%%EOF"),
		"hex_obfuscated": []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog /J#61vaScript 2 0 R >>\nendobj\n%%EOF"),
		"launch":         []byte("%PDF-1.4\n1 0 obj\n<< /S /Launch /F (cmd.exe) >>\nendobj\n%%EOF"),
		"aa_trigger":     []byte("%PDF-1.4\n1 0 obj\n<< /Type /Page /AA << /O 2 0 R >> >>\nendobj\n%%EOF"),
	}
	for name, payload := range activePDFs {
		if err := ValidateMedicalFile(name+".pdf", payload); err == nil {
			t.Fatalf("含危险活动载荷(%s)的 PDF 必须被拒绝，但校验通过", name)
		}
	}
}

func TestValidateAvatarDataURI_AcceptsRasterPNG_RejectsSVGAndOversize(t *testing.T) {
	pngBytes := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 128)...)
	validPNG := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	if err := ValidateAvatarDataURI(validPNG); err != nil {
		t.Fatalf("合法栅格 PNG Data URI 应校验通过，实际错误: %v", err)
	}

	svgPayload := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	svgURI := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(svgPayload)
	if err := ValidateAvatarDataURI(svgURI); err == nil {
		t.Fatalf("SVG Data URI 必须被拒绝")
	}

	// 完整 1.5MB PNG 二进制编码后的 Data URI 必须刚好被允许
	exactLimitBytes := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 1536*1024-8)...)
	exactLimitURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(exactLimitBytes)
	if err := ValidateAvatarDataURI(exactLimitURI); err != nil {
		t.Fatalf("完整 1.5MB PNG Data URI 应校验通过，实际错误: %v", err)
	}

	oversizeBytes := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 1536*1024+1024)...)
	oversizeURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(oversizeBytes)
	if err := ValidateAvatarDataURI(oversizeURI); err == nil {
		t.Fatalf("超过 MaxAvatarDataURILength 的头像 Data URI 必须被拒绝")
	}
}

func TestValidatePDF_UnclosedLiteralStringRejected(t *testing.T) {
	// 恶意 PDF：在 /JavaScript 之前插入未闭合 '(' 企图绕过词法扫描
	malicious := []byte("%PDF-1.4\n1 0 obj\n(unclosed string\nendobj\n2 0 obj\n<< /S /JavaScript /JS (alert(1)) >>\nendobj\n%%EOF")
	if err := ValidateMedicalFile("evil.pdf", malicious); err == nil {
		t.Fatalf("包含未闭合字面字符串 '(' 的恶意 PDF 必须被 Fail-Closed 拦截")
	}
	unclosedEOF := []byte("%PDF-1.4\n1 0 obj\n(unclosed until EOF\n")
	if err := ValidateMedicalFile("eof.pdf", unclosedEOF); err == nil {
		t.Fatalf("扫到 EOF 仍未闭合 '(' 的异常 PDF 必须被 Fail-Closed 拦截")
	}
}
