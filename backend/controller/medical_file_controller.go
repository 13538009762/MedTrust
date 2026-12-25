package controller

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"medtrust-backend/model"
	"medtrust-backend/service"
)

// ViewMedicalFile 查阅病历附件或影像（从 IPFS 拉取并在内存中动态流式解密，零磁盘落地）
func (ctrl *MedicalController) ViewMedicalFile(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	res := service.RetrieveAndDecryptMedicalFile(
		id, c.GetUint64("user_id"), c.GetString("role"),
		"VIEW", c.GetHeader("X-Source"), c.ClientIP(), c.Request.UserAgent(),
	)
	if res.HTTPStatus != http.StatusOK {
		c.JSON(res.HTTPStatus, model.Response{Code: res.HTTPStatus, Message: res.Message, Data: res.Decision})
		return
	}

	if len(res.PlainData) > 0 {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Security-Policy", "sandbox")
		lowerCT := strings.ToLower(strings.TrimSpace(res.ContentType))
		if strings.Contains(lowerCT, "svg") || strings.Contains(lowerCT, "html") || strings.Contains(lowerCT, "javascript") {
			c.Header("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.QueryEscape(res.File.FileName)))
			c.Data(http.StatusOK, "application/octet-stream", res.PlainData)
			return
		}
		c.Header("Content-Disposition", fmt.Sprintf("inline; filename*=UTF-8''%s", url.QueryEscape(res.File.FileName)))
		c.Data(http.StatusOK, res.ContentType, res.PlainData)
		return
	}

	ctrl.serveMockMedicalImage(c, res.File)
}

// DownloadMedicalFile 下载病历附件 (内存动态解密流式传输)
func (ctrl *MedicalController) DownloadMedicalFile(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	res := service.RetrieveAndDecryptMedicalFile(
		id, c.GetUint64("user_id"), c.GetString("role"),
		"DOWNLOAD", c.GetHeader("X-Source"), c.ClientIP(), c.Request.UserAgent(),
	)
	if res.HTTPStatus != http.StatusOK {
		c.JSON(res.HTTPStatus, model.Response{Code: res.HTTPStatus, Message: res.Message, Data: res.Decision})
		return
	}

	if len(res.PlainData) > 0 {
		c.Header("Content-Disposition", service.EncodeAttachmentHeader("attachment", res.File.FileName))
		c.Header("Content-Type", "application/octet-stream")
		c.Data(http.StatusOK, "application/octet-stream", res.PlainData)
		return
	}

	if res.Record != nil && res.Record.ID > 0 {
		ctrl.serveRecordAttestationPDF(c, c.GetUint64("user_id"), c.GetString("role"), *res.Record, false)
		return
	}
	ctrl.serveMockMedicalImage(c, res.File)
}

func (ctrl *MedicalController) serveMockMedicalImage(c *gin.Context, file *model.MedicalFile) {
	var rec model.MedicalRecord
	if file.RecordID > 0 {
		if r, err := service.FindRecordByID(file.RecordID); err == nil && r != nil {
			rec = *r
		}
	}
	verifyColor, verifyBg, verifyBorder := "#b45309", "#fef3c7", "#fcd34d"
	verifyText := "未锚定或待核验（当前无链下原始影像附件实体，仅展示结构化元数据）"
	if rec.ID > 0 && service.DefaultMedicalService != nil {
		service.DefaultMedicalService.VerifyRecord(&rec)
		if rec.IsTampered {
			c.JSON(http.StatusConflict, model.Response{
				Code:    409,
				Message: fmt.Sprintf("安全拦截：关联病历未通过防篡改校验，禁止渲染存证预览卡片 (%s)", rec.TamperReason),
			})
			return
		}
		if rec.Verified {
			verifyColor, verifyBg, verifyBorder = "#047857", "#ecfdf5", "#6ee7b7"
			if rec.FabricTxID != "" {
				verifyText = fmt.Sprintf("已锚定 Fabric 链上交易 · 摘要校验通过 (区块 #%d)", rec.BlockHeight)
			} else {
				verifyText = "账本结构化摘要校验：通过（待同步链上交易号）"
			}
		}
	}

	recordNo := rec.RecordNo
	if recordNo == "" {
		recordNo = "未关联病历单号"
	}
	fileName := file.FileName
	if fileName == "" {
		fileName = "无原始附件"
	}
	fileType := strings.ToUpper(strings.TrimSpace(file.FileType))
	if fileType == "" {
		fileType = "STRUCTURED"
	}
	diag := strings.TrimSpace(rec.Diagnosis)
	if diag == "" {
		diag = "待确诊"
	}
	if diagRunes := []rune(diag); len(diagRunes) > 38 {
		diag = string(diagRunes[:38]) + "..."
	}
	vitals := strings.TrimSpace(rec.VitalSigns)
	if vitals == "" {
		vitals = "未录入"
	}
	if vRunes := []rune(vitals); len(vRunes) > 52 {
		vitals = string(vRunes[:52]) + "..."
	}
	cidText := strings.TrimSpace(file.IPFSCID)
	if cidText == "" {
		cidText = "无链下附件"
	}
	hashText := strings.TrimSpace(file.FileHash)
	if hashText == "" {
		hashText = "无附件哈希"
	}
	txText := strings.TrimSpace(rec.FabricTxID)
	if txText == "" {
		txText = "待上链同步"
	}

	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="900" height="540" viewBox="0 0 900 540">
  <rect width="900" height="540" fill="#f8fafc" />
  <rect x="24" y="24" width="852" height="492" rx="12" fill="#ffffff" stroke="#cbd5e1" stroke-width="1.5" />
  <rect x="24" y="24" width="852" height="84" rx="12" fill="#f1f5f9" />
  <rect x="24" y="92" width="852" height="16" fill="#f1f5f9" />
  <line x1="24" y1="108" x2="876" y2="108" stroke="#e2e8f0" stroke-width="1" />
  <text x="52" y="60" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="20" font-weight="bold" fill="#0f172a">结构化病历存证元数据预览</text>
  <text x="52" y="86" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#475569">当前档案无链下原始影像附件实体，以下展示真实数据库与链上存证元数据</text>
  <rect x="740" y="46" width="108" height="30" rx="6" fill="#e2e8f0" />
  <text x="794" y="66" text-anchor="middle" font-family="monospace" font-size="12" font-weight="bold" fill="#334155">%s</text>
  <text x="52" y="152" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">病历单号 (RecordNo)</text>
  <text x="230" y="152" font-family="monospace" font-size="14" font-weight="bold" fill="#0f172a">%s</text>
  <line x1="52" y1="168" x2="848" y2="168" stroke="#f1f5f9" stroke-width="1" />
  <text x="52" y="198" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">附件名称 (FileName)</text>
  <text x="230" y="198" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="14" fill="#1e293b">%s</text>
  <line x1="52" y1="214" x2="848" y2="214" stroke="#f1f5f9" stroke-width="1" />
  <text x="52" y="244" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">临床确诊 (Diagnosis)</text>
  <text x="230" y="244" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="14" font-weight="bold" fill="#0f172a">%s</text>
  <line x1="52" y1="260" x2="848" y2="260" stroke="#f1f5f9" stroke-width="1" />
  <text x="52" y="290" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">生命体征 (VitalSigns)</text>
  <text x="230" y="290" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#334155">%s</text>
  <line x1="52" y1="306" x2="848" y2="306" stroke="#f1f5f9" stroke-width="1" />
  <text x="52" y="336" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">IPFS 密文 CID</text>
  <text x="230" y="336" font-family="monospace" font-size="12" fill="#475569">%s</text>
  <line x1="52" y1="352" x2="848" y2="352" stroke="#f1f5f9" stroke-width="1" />
  <text x="52" y="382" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">文件 SHA-256</text>
  <text x="230" y="382" font-family="monospace" font-size="12" fill="#475569">%s</text>
  <line x1="52" y1="398" x2="848" y2="398" stroke="#f1f5f9" stroke-width="1" />
  <text x="52" y="428" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" fill="#64748b">Fabric 交易哈希</text>
  <text x="230" y="428" font-family="monospace" font-size="12" fill="#475569">%s</text>
  <rect x="52" y="452" width="796" height="44" rx="8" fill="%s" stroke="%s" stroke-width="1" />
  <text x="72" y="479" font-family="'Segoe UI', 'Microsoft YaHei', sans-serif" font-size="13" font-weight="bold" fill="%s">%s</text>
</svg>`,
		html.EscapeString(fileType),
		html.EscapeString(recordNo),
		html.EscapeString(fileName),
		html.EscapeString(diag),
		html.EscapeString(vitals),
		html.EscapeString(cidText),
		html.EscapeString(hashText),
		html.EscapeString(txText),
		verifyBg, verifyBorder, verifyColor, html.EscapeString(verifyText),
	)

	encodedSvgName := url.QueryEscape(file.FileName + ".svg")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox")
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Type", "image/svg+xml; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("inline; filename=\"%s\"; filename*=UTF-8''%s", encodedSvgName, encodedSvgName))
	c.Data(http.StatusOK, "image/svg+xml; charset=utf-8", []byte(svg))
}
