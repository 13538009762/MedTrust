package security

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strings"
	"testing"
)

func zlibCompress(t *testing.T, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatalf("zlib write failed: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zlib close failed: %v", err)
	}
	return buf.Bytes()
}

func TestWave5_PDFValidator_ImageStreamsPass(t *testing.T) {
	// 1. 扫描件 JPEG (/DCTDecode) 内偶然出现 /JS 字节序列 -> 必须放行
	fakeJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	fakeJPEG = append(fakeJPEG, []byte("random image bytes /JS /JavaScript /OpenAction end")...)
	fakeJPEG = append(fakeJPEG, 0xFF, 0xD9)

	pdfDCT := fmt.Sprintf("%%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n3 0 obj\n<< /Type /XObject /Subtype /Image /Filter /DCTDecode /Length %d >>\nstream\n%s\nendstream\nendobj\n%%%%EOF", len(fakeJPEG), string(fakeJPEG))
	if err := ValidateMedicalFile("scan_dct.pdf", []byte(pdfDCT)); err != nil {
		t.Fatalf("expected valid /DCTDecode image-bearing PDF to pass, got: %v", err)
	}

	// 2. /JPXDecode 和 /CCITTFaxDecode 扫描件 -> 必须放行
	for _, filter := range []string{"/JPXDecode", "/CCITTFaxDecode", "[ /FlateDecode /DCTDecode ]"} {
		body := []byte("binary scan bytes /Launch /JS")
		pdf := fmt.Sprintf("%%PDF-1.4\n1 0 obj\n<< /Subtype /Image /Filter %s /Length %d >>\nstream\n%s\nendstream\nendobj\n%%%%EOF", filter, len(body), string(body))
		if err := ValidateMedicalFile("scan.pdf", []byte(pdf)); err != nil {
			t.Fatalf("expected image PDF with filter %s to pass, got: %v", filter, err)
		}
	}

	// 3. 合法干净的 /Type /ObjStm /Filter /FlateDecode -> 必须放行
	cleanObjStm := zlibCompress(t, []byte("4 0 << /Type /Font /BaseFont /Helvetica >>"))
	pdfCleanObjStm := fmt.Sprintf("%%PDF-1.4\n5 0 obj\n<< /Type /ObjStm /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream\nendobj\n%%%%EOF", len(cleanObjStm), string(cleanObjStm))
	if err := ValidateMedicalFile("clean_objstm.pdf", []byte(pdfCleanObjStm)); err != nil {
		t.Fatalf("expected clean /ObjStm PDF to pass, got: %v", err)
	}
}

func TestWave5_PDFValidator_ObjStmAttacksAndEdgeCases(t *testing.T) {
	// 1. /ObjStm FlateDecode 隐藏 /JavaScript 与 /J#61vaScript -> 拦截
	for name, payload := range map[string]string{
		"hidden_js":      "4 0 << /S /JavaScript /JS (alert(1)) >>",
		"hidden_hex_js":  "4 0 << /J#61vaScript 5 0 R >>",
		"hidden_gotor":   "4 0 << /S /GoToR /F (evil.pdf) >>",
		"hidden_gotoe":   "4 0 << /S /GoToE >>",
		"hidden_rend":    "4 0 << /S /Rendition >>",
	} {
		comp := zlibCompress(t, []byte(payload))
		pdf := fmt.Sprintf("%%PDF-1.4\n5 0 obj\n<< /Type /ObjStm /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream\nendobj\n%%%%EOF", len(comp), string(comp))
		if err := ValidateMedicalFile(name+".pdf", []byte(pdf)); err == nil {
			t.Fatalf("expected malicious /ObjStm (%s) rejected, but passed", name)
		}
	}

	// 2. /ObjStm 未知过滤器 (/ASCII85Decode) -> Fail-Closed 拦截
	raw := []byte("4 0 << /Type /Page >>")
	pdfUnknown := fmt.Sprintf("%%PDF-1.4\n5 0 obj\n<< /Type /ObjStm /Filter /ASCII85Decode /Length %d >>\nstream\n%s\nendstream\nendobj\n%%%%EOF", len(raw), string(raw))
	if err := ValidateMedicalFile("unknown_objstm.pdf", []byte(pdfUnknown)); err == nil {
		t.Fatalf("expected /ObjStm with unknown filter /ASCII85Decode rejected (Fail-Closed)")
	}

	// 3. /ObjStm 解压炸弹 (>4 MiB) -> 拦截
	bomb := bytes.Repeat([]byte("A"), maxObjStmDecompressedBytes+1024)
	compBomb := zlibCompress(t, bomb)
	pdfBomb := fmt.Sprintf("%%PDF-1.4\n5 0 obj\n<< /Type /ObjStm /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream\nendobj\n%%%%EOF", len(compBomb), string(compBomb))
	if err := ValidateMedicalFile("bomb.pdf", []byte(pdfBomb)); err == nil {
		t.Fatalf("expected /ObjStm decompression bomb rejected")
	}

	// 4. .txt 在 1024 字节偏移处隐藏 <script> -> 全量扫描拦截
	txt := strings.Repeat("正常病历内容 ", 120) + "<script>alert(1)</script>"
	if err := ValidateMedicalFile("note.txt", []byte(txt)); err == nil {
		t.Fatalf("expected .txt with <script> beyond 512 bytes rejected")
	}

	// 5. 空文件拒绝 + ValidateImageFile 扩展名与 MIME 一致性
	if err := ValidateMedicalFile("empty.pdf", nil); err == nil {
		t.Fatalf("expected empty.pdf rejected")
	}
	jpegBytes := append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'}, make([]byte, 32)...)
	if err := ValidateImageFile("fake.png", jpegBytes); err == nil {
		t.Fatalf("expected JPEG bytes disguised as .png rejected by ValidateImageFile")
	}
}
