package security

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

var (
	// AllowedMedicalExtensions 允许的医疗影像与病历附件扩展名白名单
	AllowedMedicalExtensions = map[string]bool{
		".pdf":   true,
		".png":   true,
		".jpg":   true,
		".jpeg":  true,
		".txt":   true,
		".json":  true,
		".dcm":   true,
		".dicom": true,
	}

	// DangerousExtensions 明确禁止的危险可执行扩展名黑名单
	DangerousExtensions = map[string]bool{
		".exe": true, ".dll": true, ".so": true, ".bat": true,
		".cmd": true, ".sh": true, ".ps1": true, ".vbs": true,
		".php": true, ".jsp": true, ".asp": true, ".aspx": true,
		".jar": true, ".war": true, ".py": true, ".pl": true,
		".html": true, ".htm": true, ".svg": true, ".js": true,
	}

	dangerousPDFNames = map[string]bool{
		"javascript":   true,
		"js":           true,
		"openaction":   true,
		"aa":           true,
		"launch":       true,
		"submitform":   true,
		"importdata":   true,
		"richmedia":    true,
		"xfa":          true,
		"embeddedfile": true,
	}
)

func isPDFDelimiter(b byte) bool {
	switch b {
	case 0x00, '\t', '\n', '\f', '\r', ' ', '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	default:
		return false
	}
}

func fromHexChar(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

// containsDangerousPDFAction 扫描 PDF Name 对象（自动解码 #XX 十六进制转义混淆）以拦截活动脚本/自动执行动作
func containsDangerousPDFAction(data []byte) (string, bool) {
	n := len(data)
	for i := 0; i < n; i++ {
		if data[i] != '/' {
			continue
		}
		j := i + 1
		var nameBuf [64]byte
		nameLen := 0
		overflow := false
		for j < n && !isPDFDelimiter(data[j]) {
			ch := data[j]
			if ch == '#' && j+2 < n {
				hi, ok1 := fromHexChar(data[j+1])
				lo, ok2 := fromHexChar(data[j+2])
				if ok1 && ok2 {
					ch = (hi << 4) | lo
					j += 2
				}
			}
			if ch >= 'A' && ch <= 'Z' {
				ch += 'a' - 'A'
			}
			if nameLen < len(nameBuf) {
				nameBuf[nameLen] = ch
				nameLen++
			} else {
				overflow = true
			}
			j++
		}
		if !overflow && nameLen > 0 {
			name := string(nameBuf[:nameLen])
			if dangerousPDFNames[name] {
				return "/" + name, true
			}
		}
		i = j - 1
	}
	return "", false
}

// ValidateMedicalFile 综合验证文件名、扩展名、正向 Magic Bytes 校验与活动 PDF/可执行危险载荷拦截
func ValidateMedicalFile(fileName string, data []byte) error {
	if len(data) == 0 {
		return nil
	}

	ext := strings.ToLower(filepath.Ext(fileName))
	if DangerousExtensions[ext] {
		return errors.New("禁止上传可执行或脚本类危险文件")
	}

	// 扩展名白名单强校验（拒绝无扩展名或不在白名单内的附件）
	if ext == "" || !AllowedMedicalExtensions[ext] {
		return errors.New("不支持的文件扩展名，仅允许 PDF, PNG, JPG, JPEG, TXT, JSON, DICOM")
	}

	// 头部探测危险可执行签名
	if len(data) >= 2 && data[0] == 'M' && data[1] == 'Z' {
		return errors.New("检测到可执行文件 (MZ header) 签名，已被系统安全机制拦截")
	}
	if len(data) >= 4 && string(data[:4]) == "\x7fELF" {
		return errors.New("检测到 Linux ELF 可执行文件签名，已被系统安全机制拦截")
	}
	if len(data) >= 2 && string(data[:2]) == "#!" {
		return errors.New("检测到可执行脚本 (Shebang) 签名，已被系统安全机制拦截")
	}

	sniffLen := 512
	if len(data) < sniffLen {
		sniffLen = len(data)
	}
	mime := http.DetectContentType(data[:sniffLen])

	// 严禁可执行文件、DOS可执行、Shell脚本、HTML等危险类型
	dangerousMIMEs := []string{
		"application/x-dosexec",
		"application/x-executable",
		"application/x-sharedlib",
		"text/html",
		"text/javascript",
		"application/javascript",
		"application/x-php",
		"image/svg+xml",
	}
	for _, dm := range dangerousMIMEs {
		if strings.HasPrefix(mime, dm) {
			return errors.New("检测到文件内容属于危险或可执行二进制格式，已被系统安全机制拦截")
		}
	}

	// 按扩展名执行正向魔数与内容安全校验（严禁异构伪装文件绕过）
	switch ext {
	case ".pdf":
		if !bytes.HasPrefix(data, []byte("%PDF-")) {
			return errors.New("PDF 文件魔数校验失败（缺失 %PDF- 文件头），疑似伪装文件")
		}
		if token, dangerous := containsDangerousPDFAction(data); dangerous {
			return fmt.Errorf("检测到 PDF 包含高危活动脚本或自动触发动作 (%s)，已被系统安全机制拦截", token)
		}
	case ".png":
		pngMagic := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
		if len(data) < len(pngMagic) || !bytes.Equal(data[:len(pngMagic)], pngMagic) || mime != "image/png" {
			return errors.New("PNG 影像文件魔数校验失败，文件实际内容并非合法 PNG 图像")
		}
	case ".jpg", ".jpeg":
		if len(data) < 3 || data[0] != 0xFF || data[1] != 0xD8 || data[2] != 0xFF || mime != "image/jpeg" {
			return errors.New("JPEG 影像文件魔数校验失败，文件实际内容并非合法 JPEG 图像")
		}
	case ".json":
		if !utf8.Valid(data) || !json.Valid(data) {
			return errors.New("JSON 文件格式或编码校验失败")
		}
	case ".txt":
		if !utf8.Valid(data) || bytes.Contains(data, []byte{0}) {
			return errors.New("纯文本文件包含非法二进制字节或无效 UTF-8 编码")
		}
		lowerHead := strings.ToLower(string(data[:sniffLen]))
		if strings.Contains(lowerHead, "<script") || strings.Contains(lowerHead, "<svg") || strings.Contains(lowerHead, "<?php") {
			return errors.New("文本内容包含高危脚本标签，已被系统安全机制拦截")
		}
	case ".dcm", ".dicom":
		if len(data) < 132 || !bytes.Equal(data[128:132], []byte("DICM")) {
			return errors.New("DICOM 医学影像文件魔数校验失败（偏移 128 处缺失 DICM 标识）")
		}
	}

	return nil
}

// isSafeRasterImageMIME 仅放行安全栅格图片格式，严禁 image/svg+xml、text/html 等可嵌脚本类型
func isSafeRasterImageMIME(mime string) bool {
	return mime == "image/png" || mime == "image/jpeg" || mime == "image/gif" || mime == "image/webp"
}

// ValidateImageFile 头像图片专属校验
func ValidateImageFile(fileName string, data []byte) error {
	if len(data) == 0 {
		return errors.New("头像文件不能为空")
	}

	ext := strings.ToLower(filepath.Ext(fileName))
	allowedExts := map[string]bool{
		".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true,
	}
	if !allowedExts[ext] {
		return errors.New("头像仅支持 JPG, PNG, GIF, WEBP 图片格式")
	}

	sniffLen := 512
	if len(data) < sniffLen {
		sniffLen = len(data)
	}
	mime := http.DetectContentType(data[:sniffLen])
	if !isSafeRasterImageMIME(mime) {
		return errors.New("文件实际内容并非安全的 PNG/JPEG/GIF/WEBP 图片数据")
	}

	return nil
}

// MaxAvatarDataURILength 限制头像 Data URI 字符串最大长度（允许完整 1.5MB 二进制 Base64 + Data URI 前缀），防数据库膨胀与 DoS
const MaxAvatarDataURILength = 2*1024*1024 + 64

// ValidateAvatarDataURI 校验自定义头像 Data URI 长度、头部白名单与解码后的 Magic Bytes（防 SVG XSS / javascript: URI）
func ValidateAvatarDataURI(avatar string) error {
	trimmed := strings.TrimSpace(avatar)
	if trimmed == "" {
		return nil // 允许清空头像
	}
	if len(trimmed) > MaxAvatarDataURILength {
		return errors.New("头像数据过大，请上传不超过 1.5MB 的图片")
	}
	lower := strings.ToLower(trimmed)
	allowedPrefixes := []string{
		"data:image/png;base64,",
		"data:image/jpeg;base64,",
		"data:image/jpg;base64,",
		"data:image/gif;base64,",
		"data:image/webp;base64,",
	}
	matchedPrefix := ""
	for _, p := range allowedPrefixes {
		if strings.HasPrefix(lower, p) {
			matchedPrefix = p
			break
		}
	}
	if matchedPrefix == "" {
		return errors.New("头像仅支持安全 base64 Data URI（PNG/JPEG/GIF/WEBP），禁止 SVG 或脚本链接")
	}
	b64Part := strings.TrimSpace(trimmed[len(matchedPrefix):])
	decoded, err := base64.StdEncoding.DecodeString(b64Part)
	if err != nil || len(decoded) == 0 {
		return errors.New("头像 base64 编码无效")
	}
	sniffLen := 512
	if len(decoded) < sniffLen {
		sniffLen = len(decoded)
	}
	mime := http.DetectContentType(decoded[:sniffLen])
	if !isSafeRasterImageMIME(mime) {
		return errors.New("头像解码内容并非有效的 PNG/JPEG/GIF/WEBP 图片")
	}
	return nil
}
