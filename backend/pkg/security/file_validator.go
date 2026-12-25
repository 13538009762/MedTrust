package security

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxObjStmDecompressedBytes      = 4 * 1024 * 1024
	maxTotalObjStmDecompressedBytes = 16 * 1024 * 1024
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
		"gotor":        true,
		"gotoe":        true,
		"rendition":    true,
	}
)

func isPDFWhitespace(b byte) bool {
	return b == 0x00 || b == '\t' || b == '\n' || b == '\f' || b == '\r' || b == ' '
}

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

func skipPDFWhitespaceAndComments(data []byte, idx int) int {
	n := len(data)
	for idx < n {
		if isPDFWhitespace(data[idx]) {
			idx++
			continue
		}
		if data[idx] == '%' {
			for idx < n && data[idx] != '\n' && data[idx] != '\r' {
				idx++
			}
			continue
		}
		break
	}
	return idx
}

// decodePDFName 解码 PDF Name 对象（支持 #XX 十六进制转义并统一转为小写）
func decodePDFName(raw []byte, start int) (string, int) {
	n := len(raw)
	if start >= n || raw[start] != '/' {
		return "", start
	}
	j := start + 1
	var buf []byte
	for j < n && !isPDFDelimiter(raw[j]) {
		ch := raw[j]
		if ch == '#' && j+2 < n {
			hi, ok1 := fromHexChar(raw[j+1])
			lo, ok2 := fromHexChar(raw[j+2])
			if ok1 && ok2 {
				ch = (hi << 4) | lo
				j += 2
			}
		}
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		if len(buf) < 128 {
			buf = append(buf, ch)
		}
		j++
	}
	return string(buf), j
}

// scanPDFNamesForDanger 扫描 PDF 语法区或解压后的 /ObjStm 文本中的 Name token（跳过注释）
func scanPDFNamesForDanger(data []byte) (string, bool) {
	n := len(data)
	for i := 0; i < n; i++ {
		if data[i] == '%' {
			for i < n && data[i] != '\n' && data[i] != '\r' {
				i++
			}
			continue
		}
		if data[i] != '/' {
			continue
		}
		name, next := decodePDFName(data, i)
		if name != "" && dangerousPDFNames[name] {
			return "/" + name, true
		}
		if next > i {
			i = next - 1
		}
	}
	return "", false
}

// parsePDFDictMeta 从紧邻 stream 的字典（<< ... >>）提取 /Type、/Filter 与直接整数 /Length
func parsePDFDictMeta(dict []byte) (objType string, filters []string, length int, hasLength bool) {
	n := len(dict)
	depth := 0
	for i := 0; i < n; i++ {
		b := dict[i]
		if b == '%' {
			for i < n && dict[i] != '\n' && dict[i] != '\r' {
				i++
			}
			continue
		}
		if b == '(' {
			i++
			pDepth := 1
			for i < n && pDepth > 0 {
				if dict[i] == '\\' {
					i += 2
					continue
				}
				if dict[i] == '(' {
					pDepth++
				} else if dict[i] == ')' {
					pDepth--
				}
				i++
			}
			i--
			continue
		}
		if b == '<' && i+1 < n && dict[i+1] == '<' {
			depth++
			i++
			continue
		}
		if b == '>' && i+1 < n && dict[i+1] == '>' {
			depth--
			i++
			continue
		}
		if depth != 1 || b != '/' {
			continue
		}
		key, next := decodePDFName(dict, i)
		valIdx := skipPDFWhitespaceAndComments(dict, next)
		switch key {
		case "type":
			if valIdx < n && dict[valIdx] == '/' {
				val, endIdx := decodePDFName(dict, valIdx)
				objType = val
				i = endIdx - 1
				continue
			}
		case "filter":
			if valIdx < n && dict[valIdx] == '/' {
				val, endIdx := decodePDFName(dict, valIdx)
				if val != "" {
					filters = []string{val}
				}
				i = endIdx - 1
				continue
			}
			if valIdx < n && dict[valIdx] == '[' {
				j := valIdx + 1
				parsedFilters := make([]string, 0, 2)
				for j < n {
					j = skipPDFWhitespaceAndComments(dict, j)
					if j >= n || dict[j] == ']' {
						if j < n && dict[j] == ']' {
							j++
						}
						break
					}
					if dict[j] == '/' {
						fn, endFn := decodePDFName(dict, j)
						if fn != "" {
							parsedFilters = append(parsedFilters, fn)
						}
						j = endFn
					} else {
						j++
					}
				}
				filters = parsedFilters
				i = j - 1
				continue
			}
		case "length":
			numStart := valIdx
			numEnd := numStart
			for numEnd < n && dict[numEnd] >= '0' && dict[numEnd] <= '9' {
				numEnd++
			}
			if numEnd > numStart && (numEnd == n || isPDFDelimiter(dict[numEnd])) {
				// 排除间接引用 (如 12 0 R)
				afterNum := skipPDFWhitespaceAndComments(dict, numEnd)
				genEnd := afterNum
				for genEnd < n && dict[genEnd] >= '0' && dict[genEnd] <= '9' {
					genEnd++
				}
				isIndirect := false
				if genEnd > afterNum && (genEnd == n || isPDFDelimiter(dict[genEnd])) {
					afterGen := skipPDFWhitespaceAndComments(dict, genEnd)
					if afterGen < n && dict[afterGen] == 'R' && (afterGen+1 == n || isPDFDelimiter(dict[afterGen+1])) {
						isIndirect = true
					}
				}
				if !isIndirect {
					if v, err := strconv.Atoi(string(dict[numStart:numEnd])); err == nil && v >= 0 {
						length = v
						hasLength = true
					}
				}
				i = numEnd - 1
				continue
			}
		}
		if next > i {
			i = next - 1
		}
	}
	return objType, filters, length, hasLength
}

func isStreamKeywordAt(data []byte, idx int) (bodyStart int, ok bool) {
	const kw = "stream"
	if idx+len(kw) > len(data) || !bytes.Equal(data[idx:idx+len(kw)], []byte(kw)) {
		return 0, false
	}
	if idx > 0 && !isPDFWhitespace(data[idx-1]) && data[idx-1] != '>' {
		return 0, false
	}
	after := idx + len(kw)
	if after >= len(data) {
		return 0, false
	}
	if data[after] == '\r' && after+1 < len(data) && data[after+1] == '\n' {
		return after + 2, true
	}
	if data[after] == '\n' {
		return after + 1, true
	}
	return 0, false
}

func locateEndStream(data []byte, bodyStart, length int, hasLength bool) (bodyEnd int, afterEndStream int) {
	const endKw = "endstream"
	if hasLength && length >= 0 && bodyStart+length <= len(data) {
		cand := bodyStart + length
		pos := cand
		for pos < len(data) && (data[pos] == '\r' || data[pos] == '\n') {
			pos++
		}
		if pos+len(endKw) <= len(data) && bytes.Equal(data[pos:pos+len(endKw)], []byte(endKw)) {
			return cand, pos + len(endKw)
		}
	}
	rel := bytes.Index(data[bodyStart:], []byte(endKw))
	if rel < 0 {
		return len(data), len(data)
	}
	endPos := bodyStart + rel
	return endPos, endPos + len(endKw)
}

// skipPDFLiteralString 从 '(' 位置起跳过 balanced PDF 字面字符串；若遇到未闭合字符串（EOF 或跨 endobj 边界）则 Fail-Closed 拒绝。
func skipPDFLiteralString(data []byte, start int) (int, error) {
	n := len(data)
	i := start + 1
	pDepth := 1
	for i < n && pDepth > 0 {
		if data[i] == '\\' {
			i += 2
			continue
		}
		if data[i] == '(' {
			pDepth++
		} else if data[i] == ')' {
			pDepth--
		} else if data[i] == 'e' && i+6 <= n && string(data[i:i+6]) == "endobj" {
			return n, errors.New("检测到 PDF 字面字符串未闭合且跨越对象边界 (endobj)，疑似解析差异绕过攻击，已被拦截")
		}
		i++
	}
	if pDepth > 0 {
		return n, errors.New("检测到 PDF 包含未闭合的字面字符串 '('，结构异常，已被拦截")
	}
	return i, nil
}

// validatePDFContent 零外部依赖的词法感知 PDF 安全校验器（决策 5）：
// 1. 普通图像/字体/页面流（如 /DCTDecode、/JPXDecode、/CCITTFaxDecode）直接跳过二进制流体，不误杀扫描件；
// 2. 仅对 /Type /ObjStm 对象流做有界 zlib 解压与危险 Name 扫描，未知过滤器一律 Fail-Closed 拒绝。
func validatePDFContent(data []byte) error {
	n := len(data)
	var lastDict []byte
	totalDecompressed := 0

	for i := 0; i < n; i++ {
		b := data[i]
		if b == '%' {
			for i < n && data[i] != '\n' && data[i] != '\r' {
				i++
			}
			continue
		}
		if b == '(' {
			nextIdx, skipErr := skipPDFLiteralString(data, i)
			if skipErr != nil {
				return skipErr
			}
			i = nextIdx - 1
			continue
		}
		if b == '<' && i+1 < n && data[i+1] == '<' {
			dictStart := i
			depth := 1
			j := i + 2
			for j < n && depth > 0 {
				if data[j] == '%' {
					for j < n && data[j] != '\n' && data[j] != '\r' {
						j++
					}
					continue
				}
				if data[j] == '(' {
					nextJ, skipErr := skipPDFLiteralString(data, j)
					if skipErr != nil {
						return skipErr
					}
					j = nextJ
					continue
				}
				if data[j] == '<' && j+1 < n && data[j+1] == '<' {
					depth++
					j += 2
					continue
				}
				if data[j] == '>' && j+1 < n && data[j+1] == '>' {
					depth--
					j += 2
					continue
				}
				j++
			}
			dictBytes := data[dictStart:j]
			lastDict = dictBytes
			if tok, dangerous := scanPDFNamesForDanger(dictBytes); dangerous {
				return fmt.Errorf("检测到 PDF 包含高危活动脚本或自动触发动作 (%s)，已被系统安全机制拦截", tok)
			}
			i = j - 1
			continue
		}
		if b == '/' {
			name, next := decodePDFName(data, i)
			if name != "" && dangerousPDFNames[name] {
				return fmt.Errorf("检测到 PDF 包含高危活动脚本或自动触发动作 (/%s)，已被系统安全机制拦截", name)
			}
			if next > i {
				i = next - 1
			}
			continue
		}
		if b == 's' {
			if bodyStart, ok := isStreamKeywordAt(data, i); ok {
				objType, filters, length, hasLength := parsePDFDictMeta(lastDict)
				bodyEnd, afterEnd := locateEndStream(data, bodyStart, length, hasLength)
				streamBody := data[bodyStart:bodyEnd]
				lastDict = nil

				if objType == "objstm" {
					if len(filters) == 0 {
						if tok, dangerous := scanPDFNamesForDanger(streamBody); dangerous {
							return fmt.Errorf("检测到 PDF 对象流 (/ObjStm) 隐藏高危活动载荷 (%s)，已被系统安全机制拦截", tok)
						}
					} else if len(filters) == 1 && filters[0] == "flatedecode" {
						trimmed := bytes.TrimRight(streamBody, "\r\n")
						zr, err := zlib.NewReader(bytes.NewReader(trimmed))
						if err != nil {
							return errors.New("检测到 PDF 对象流 (/ObjStm) FlateDecode 解压失败，已被系统安全机制拦截")
						}
						decomp, readErr := io.ReadAll(io.LimitReader(zr, maxObjStmDecompressedBytes+1))
						_ = zr.Close()
						if readErr != nil {
							return errors.New("检测到 PDF 对象流 (/ObjStm) 读取异常，已被系统安全机制拦截")
						}
						if len(decomp) > maxObjStmDecompressedBytes {
							return errors.New("检测到 PDF 对象流 (/ObjStm) 解压体积超限，疑似压缩炸弹攻击，已被拦截")
						}
						totalDecompressed += len(decomp)
						if totalDecompressed > maxTotalObjStmDecompressedBytes {
							return errors.New("检测到 PDF 对象流 (/ObjStm) 总解压体积超限，疑似压缩炸弹攻击，已被拦截")
						}
						if tok, dangerous := scanPDFNamesForDanger(decomp); dangerous {
							return fmt.Errorf("检测到 PDF 对象流 (/ObjStm) 解压后隐藏高危活动载荷 (%s)，已被系统安全机制拦截", tok)
						}
					} else {
						return errors.New("检测到 PDF 对象流 (/ObjStm) 使用不受支持的过滤器，已被系统安全机制拦截")
					}
				}
				// 普通图像/字体/页面流（如 /DCTDecode, /JPXDecode 等）跳过不误杀
				i = afterEnd - 1
				continue
			}
		}
	}
	return nil
}

// ValidateMedicalFile 综合验证文件名、扩展名、正向 Magic Bytes 校验与活动 PDF/可执行危险载荷拦截
func ValidateMedicalFile(fileName string, data []byte) error {
	ext := strings.ToLower(filepath.Ext(fileName))
	if DangerousExtensions[ext] {
		return errors.New("禁止上传可执行或脚本类危险文件")
	}

	// 扩展名白名单强校验（拒绝无扩展名或不在白名单内的附件）
	if ext == "" || !AllowedMedicalExtensions[ext] {
		return errors.New("不支持的文件扩展名，仅允许 PDF, PNG, JPG, JPEG, TXT, JSON, DICOM")
	}

	if len(data) == 0 {
		return errors.New("上传文件内容不能为空")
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
		if len(data) < 8 || !bytes.HasPrefix(data, []byte("%PDF-")) {
			return errors.New("PDF 文件魔数校验失败（缺失 %PDF- 文件头），疑似伪装文件")
		}
		if err := validatePDFContent(data); err != nil {
			return err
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
		lowerFull := strings.ToLower(string(data))
		if strings.Contains(lowerFull, "<script") || strings.Contains(lowerFull, "<svg") || strings.Contains(lowerFull, "<?php") {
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

// ValidateImageFile 头像图片专属校验（强制扩展名与真实栅格 MIME 一致）
func ValidateImageFile(fileName string, data []byte) error {
	if len(data) == 0 {
		return errors.New("头像文件不能为空")
	}

	ext := strings.ToLower(filepath.Ext(fileName))
	allowedExts := map[string]string{
		".jpg":  "image/jpeg",
		".jpeg": "image/jpeg",
		".png":  "image/png",
		".gif":  "image/gif",
		".webp": "image/webp",
	}
	expectedMIME, ok := allowedExts[ext]
	if !ok {
		return errors.New("头像仅支持 JPG, PNG, GIF, WEBP 图片格式")
	}

	sniffLen := 512
	if len(data) < sniffLen {
		sniffLen = len(data)
	}
	mime := http.DetectContentType(data[:sniffLen])
	if !isSafeRasterImageMIME(mime) || mime != expectedMIME {
		return errors.New("文件实际内容与扩展名不符，并非合法的 PNG/JPEG/GIF/WEBP 图片数据")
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
