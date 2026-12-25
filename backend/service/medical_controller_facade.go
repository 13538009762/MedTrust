package service

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/pkg/ipfs"
	"medtrust-backend/pkg/pdf"
	"medtrust-backend/repository"
)

// IsCallerHospitalDisabled 判断调用者账号或所属医疗机构是否已停用。
func IsCallerHospitalDisabled(userID, ctxHospID uint64) bool {
	hospID := ctxHospID
	if userID > 0 {
		u, err := repository.DefaultUserRepository.FindByID(userID)
		if err != nil || u == nil || u.Status == "DISABLED" {
			return true
		}
		hospID = u.HospitalID
	}
	if hospID == 0 {
		return false
	}
	hosp, err := repository.DefaultHospitalRepository.FindByID(hospID)
	return err != nil || hosp == nil || hosp.Status == 0
}

// ResolveLiveCaller 查询并核验调用者的实时数据库身份（返回禁用错误时 Fail-Closed）。
func ResolveLiveCaller(userID uint64) (*model.User, error) {
	if userID == 0 {
		return nil, nil
	}
	u, err := repository.DefaultUserRepository.FindByID(userID)
	if err != nil || u == nil {
		return nil, newServiceError(403, "无法核验调用者实时身份，拒绝访问")
	}
	if u.Status == "DISABLED" {
		return nil, newServiceError(403, "账号已被停用，禁止访问")
	}
	return u, nil
}

// FindRecordSimpleByID 读取轻量病历元数据（供先鉴权后验真流程使用）。
func FindRecordSimpleByID(id uint64) (*model.MedicalRecord, error) {
	return repository.DefaultMedicalRepository.FindRecordSimpleByID(id)
}

// FindRecordByID 读取完整病历记录（含附件）。
func FindRecordByID(id uint64) (*model.MedicalRecord, error) {
	return repository.DefaultMedicalRepository.FindRecordByID(id)
}

// FindFileByID 读取医疗附件元数据。
func FindFileByID(id uint64) (*model.MedicalFile, error) {
	return repository.DefaultMedicalRepository.FindFileByID(id)
}

// FindExamOrderByID 读取医技检查单。
func FindExamOrderByID(id uint64) (*model.MedicalExamOrder, error) {
	return repository.DefaultMedicalRepository.FindExamOrderByID(id)
}

// IsHospitalDisabledByID 判断指定机构是否停用或不存在。
func IsHospitalDisabledByID(hospitalID uint64) bool {
	if hospitalID == 0 {
		return true
	}
	hosp, err := repository.DefaultHospitalRepository.FindByID(hospitalID)
	return err != nil || hosp == nil || hosp.Status == 0
}

// HasTechnicianOwnedFile 校验医技人员是否拥有指定附件的最小只读访问权。
func HasTechnicianOwnedFile(techUserID, hospitalID, recordID uint64, ipfsCID string) (bool, error) {
	return repository.DefaultExamOrderRepository.HasTechnicianOwnedFile(techUserID, hospitalID, recordID, ipfsCID)
}

// UpdateRecordIntegrityStatus 更新病历完整性状态。
func UpdateRecordIntegrityStatus(recordID uint64, status string) error {
	return repository.DefaultMedicalRepository.UpdateIntegrityStatus(recordID, status)
}

// AttestationPDFResult 规范红头 PDF 凭据导出结果
type AttestationPDFResult struct {
	HTTPStatus int
	Message    string
	Data       interface{}
	FileName   string
	PDFBytes   []byte
}

// BuildAttestationPDF 执行防篡改核验并生成带联盟链背书印章的规范电子病历 PDF 凭据。
func BuildAttestationPDF(currentUserID uint64, role string, rec model.MedicalRecord, recordAccess bool, clientIP string) AttestationPDFResult {
	if DefaultMedicalService != nil {
		detail := DefaultMedicalService.VerifyRecordDetailed(&rec)
		if rec.IsTampered {
			_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(rec.ID, "TAMPERED")
			DefaultAuditService.Log(currentUserID, "TAMPER_BLOCKED_EXPORT", "RECORD", rec.RecordNo, rec.HospitalID, "INTERCEPTED", "HIGH", clientIP)
			return AttestationPDFResult{
				HTTPStatus: 409,
				Message:    fmt.Sprintf("安全拦截：该病历未通过区块链防篡改完整性核验，禁止导出可信凭据 (%s)", rec.TamperReason),
				Data:       rec,
			}
		}
		if !rec.Verified {
			bcOffline := blockchain.DefaultService == nil || !blockchain.DefaultService.GetBlockchainStatus().Connected
			stage1Deferred := detail != nil && (detail.LocalFileHash == "KEK_MISMATCH" || detail.LocalFileHash == "IPFS_NODE_UNAVAILABLE")
			if bcOffline || stage1Deferred {
				DefaultAuditService.Log(currentUserID, "EXPORT_BLOCKED_UNAVAILABLE", "RECORD", rec.RecordNo, rec.HospitalID, "FAILED", "MEDIUM", clientIP)
				return AttestationPDFResult{
					HTTPStatus: 503,
					Message:    "链上存证网关/IPFS 存储暂不可用或主密钥处于轮转过渡期，暂无法签发带联盟链防伪背书印章的电子病历凭据（该病历未被判定为篡改）",
					Data:       rec,
				}
			}
			DefaultAuditService.Log(currentUserID, "EXPORT_BLOCKED_UNVERIFIED", "RECORD", rec.RecordNo, rec.HospitalID, "INTERCEPTED", "MEDIUM", clientIP)
			return AttestationPDFResult{
				HTTPStatus: 409,
				Message:    "该病历尚未完成区块链分布式账本存证核验，禁止签发带联盟链防伪背书印章的电子病历凭据",
				Data:       rec,
			}
		}
	}

	if recordAccess && role == "doctor" {
		DefaultAccessEngine.RecordSuccessfulAccess(currentUserID, rec.PatientID)
	}

	if pat, err := repository.DefaultUserRepository.FindByID(rec.PatientID); err == nil {
		rec.PatientName = pat.RealName
		rec.PatientIDCard = pat.IDCard
		rec.PatientPhone = pat.Phone
	}
	if doc, err := repository.DefaultUserRepository.FindByID(rec.DoctorID); err == nil {
		rec.DoctorName = doc.RealName
	}
	if hosp, err := repository.DefaultHospitalRepository.FindByID(rec.HospitalID); err == nil {
		rec.HospitalName = hosp.Name
	}

	fileName := fmt.Sprintf("临床规范电子病历凭据_%s.pdf", rec.RecordNo)
	cid := ""
	fileHash := ""
	if primary := SelectPrimaryMedicalFile(&rec); primary != nil {
		cid = primary.IPFSCID
		fileHash = primary.FileHash
		if candidate := strings.TrimSpace(primary.FileName); candidate != "" {
			if !strings.HasSuffix(strings.ToLower(candidate), ".pdf") {
				ext := filepath.Ext(candidate)
				base := strings.TrimSpace(strings.TrimSuffix(candidate, ext))
				if base != "" {
					candidate = base + ".pdf"
				} else {
					candidate = fileName
				}
			}
			fileName = candidate
		}
	}

	clinicalHash := rec.CurrentHash
	if clinicalHash == "" {
		clinicalHash = ComputeRecordHashV2(&rec)
	}

	pdfBytes, err := pdf.GenerateAttestationPDF(pdf.AttestationData{
		RecordNo:         rec.RecordNo,
		HospitalName:     rec.HospitalName,
		EncounterType:    rec.EncounterType,
		DepartmentName:   rec.DepartmentName,
		PatientName:      rec.PatientName,
		PatientIDCard:    rec.PatientIDCard,
		PatientPhone:     rec.PatientPhone,
		DoctorName:       rec.DoctorName,
		CreatedAt:        rec.CreatedAt,
		IssuedAt:         rec.CreatedAt,
		ChiefComplaint:   rec.ChiefComplaint,
		PresentIllness:   rec.PresentIllness,
		OnsetTime:        rec.OnsetTime,
		Duration:         rec.Duration,
		VitalSigns:       rec.VitalSigns,
		ExamResult:       rec.ExamResult,
		InitialDiagnosis: rec.InitialDiagnosis,
		DiagnosticBasis:  rec.DiagnosticBasis,
		Diagnosis:        rec.Diagnosis,
		Etiology:         rec.Etiology,
		TreatmentPlan:    rec.TreatmentPlan,
		FabricTxID:       rec.FabricTxID,
		BlockHeight:      rec.BlockHeight,
		IPFSCID:          cid,
		FileHash:         fileHash,
		ClinicalHash:     clinicalHash,
	})
	if err != nil {
		return AttestationPDFResult{HTTPStatus: 500, Message: "生成规范 PDF 凭据失败: " + err.Error()}
	}
	return AttestationPDFResult{HTTPStatus: 200, FileName: fileName, PDFBytes: pdfBytes}
}

// FileDecryptResult 附件授权与解密结果
type FileDecryptResult struct {
	HTTPStatus  int
	Message     string
	Decision    *AccessDecision
	File        *model.MedicalFile
	Record      *model.MedicalRecord
	PlainData   []byte
	ContentType string
}

// RetrieveAndDecryptMedicalFile 执行附件统一鉴权、IPFS 寻址、AES-GCM 流式解密与哈希比对。
func RetrieveAndDecryptMedicalFile(fileID, currentUserID uint64, role, action, source, clientIP, userAgent string) FileDecryptResult {
	filePtr, err := repository.DefaultMedicalRepository.FindFileByID(fileID)
	if err != nil || filePtr == nil {
		return FileDecryptResult{HTTPStatus: 404, Message: "附件文件不存在"}
	}
	file := *filePtr

	var rec model.MedicalRecord
	if file.RecordID > 0 {
		if r, err := repository.DefaultMedicalRepository.FindRecordByID(file.RecordID); err == nil && r != nil {
			rec = *r
		}
	}
	if rec.ID == 0 {
		return FileDecryptResult{HTTPStatus: 404, Message: "无法关联所属病历记录"}
	}

	purpose := "FILE_PREVIEW"
	if action == "DOWNLOAD" {
		purpose = "FILE_DOWNLOAD"
	}

	if role == "technician" {
		techUser, uErr := repository.DefaultUserRepository.FindByID(currentUserID)
		if uErr != nil || techUser == nil || techUser.Role != "technician" || techUser.Status == "DISABLED" || techUser.HospitalID == 0 {
			DefaultAuditService.Log(currentUserID, "TECHNICIAN_FILE_DENIED", "MEDICAL_FILE", fmt.Sprintf("%d", file.ID), rec.HospitalID, "INTERCEPTED", "HIGH", clientIP)
			return FileDecryptResult{HTTPStatus: 403, Message: "医疗附件调阅拦截 (403 Forbidden): 医技账号身份或所属机构状态异常，拒绝访问"}
		}
		if IsHospitalDisabledByID(techUser.HospitalID) {
			DefaultAuditService.Log(currentUserID, "TECHNICIAN_FILE_DENIED", "MEDICAL_FILE", fmt.Sprintf("%d", file.ID), techUser.HospitalID, "INTERCEPTED", "HIGH", clientIP)
			return FileDecryptResult{HTTPStatus: 403, Message: "所属医疗机构已停用，暂停医技附件查阅"}
		}
		owned, ownErr := repository.DefaultExamOrderRepository.HasTechnicianOwnedFile(currentUserID, techUser.HospitalID, rec.ID, file.IPFSCID)
		if ownErr != nil || !owned {
			DefaultAuditService.Log(currentUserID, "TECHNICIAN_FILE_DENIED", "MEDICAL_FILE", fmt.Sprintf("%d", file.ID), techUser.HospitalID, "INTERCEPTED", "HIGH", clientIP)
			return FileDecryptResult{HTTPStatus: 403, Message: "医疗附件调阅拦截 (403 Forbidden): 医技角色仅限查阅本院且由本人承接/回传的检查申请单关联附件"}
		}
		auditAction := "TECHNICIAN_FILE_VIEW"
		if action == "DOWNLOAD" {
			auditAction = "TECHNICIAN_FILE_DOWNLOAD"
		}
		DefaultAuditService.Log(currentUserID, auditAction, "MEDICAL_FILE", fmt.Sprintf("%d", file.ID), techUser.HospitalID, "SUCCESS", "LOW", clientIP)
	} else {
		decision, err := DefaultAccessEngine.Evaluate(AccessRequest{
			UserID:      currentUserID,
			Role:        role,
			PatientID:   rec.PatientID,
			RecordID:    rec.ID,
			Action:      action,
			Purpose:     purpose,
			Source:      source,
			IPAddress:   clientIP,
			UserAgent:   userAgent,
			IsEmergency: false,
		})
		if err != nil || decision == nil || !decision.Allowed {
			reason := "访问权限核验未通过"
			if decision != nil && decision.Reason != "" {
				reason = decision.Reason
			} else if err != nil {
				reason = err.Error()
			}
			return FileDecryptResult{
				HTTPStatus: 403,
				Message:    fmt.Sprintf("医疗附件调阅拦截 (403 Forbidden): %s", reason),
				Decision:   decision,
			}
		}
		if role == "doctor" {
			DefaultAccessEngine.RecordSuccessfulAccess(currentUserID, rec.PatientID)
		}
	}

	var plainData []byte
	if file.IPFSCID != "" {
		data, decryptedHash, decErr := DefaultMedicalService.DecryptFileAndComputeHash(&rec, &file)
		if decErr != nil {
			if errors.Is(decErr, crypto.ErrKEKMismatch) {
				DefaultAuditService.Log(currentUserID, "FILE_KEK_MISMATCH", "RECORD", rec.RecordNo, rec.HospitalID, "FAILED", "MEDIUM", clientIP)
				return FileDecryptResult{HTTPStatus: 503, Message: "系统信封主密钥版本不匹配（可能处于密钥轮转过渡期），请联系管理员配置 AES_PREVIOUS_MASTER_KEY 或完成 DEK 重包装；该病历未被判定为篡改"}
			}
			if errors.Is(decErr, ipfs.ErrIPFSNodeUnavailable) {
				DefaultAuditService.Log(currentUserID, "FILE_STORAGE_UNAVAILABLE", "RECORD", rec.RecordNo, rec.HospitalID, "FAILED", "MEDIUM", clientIP)
				return FileDecryptResult{HTTPStatus: 503, Message: "IPFS 分布式存储节点暂时不可达，附件暂不可访问，请稍后重试；该病历未被判定为篡改"}
			}
			_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(rec.ID, "TAMPERED")
			DefaultAuditService.Log(currentUserID, "FILE_INTEGRITY_FAILED", "RECORD", rec.RecordNo, rec.HospitalID, "INTERCEPTED", "HIGH", clientIP)
			return FileDecryptResult{HTTPStatus: 409, Message: fmt.Sprintf("安全拦截：附件密文块拉取或 AES-256-GCM 认证标签校验失败，文件可能已遭篡改或损坏 (%v)", decErr)}
		}
		if file.FileHash != "" && decryptedHash != file.FileHash {
			_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(rec.ID, "TAMPERED")
			DefaultAuditService.Log(currentUserID, "FILE_HASH_MISMATCH", "RECORD", rec.RecordNo, rec.HospitalID, "INTERCEPTED", "HIGH", clientIP)
			return FileDecryptResult{HTTPStatus: 409, Message: "安全拦截：附件解密明文 SHA-256 指纹与登记指纹不匹配，附件可能已遭替换"}
		}
		plainData = data
	}

	ext := strings.ToLower(file.FileType)
	contentType := "application/octet-stream"
	switch ext {
	case "png":
		contentType = "image/png"
	case "jpg", "jpeg":
		contentType = "image/jpeg"
	case "gif":
		contentType = "image/gif"
	case "webp":
		contentType = "image/webp"
	case "svg":
		contentType = "image/svg+xml"
	case "pdf":
		contentType = "application/pdf"
	}

	return FileDecryptResult{
		HTTPStatus:  200,
		File:        &file,
		Record:      &rec,
		PlainData:   plainData,
		ContentType: contentType,
	}
}

// EncodeAttachmentHeader 编码安全下载文件名 Header 值。
func EncodeAttachmentHeader(disposition, fileName string) string {
	encoded := url.QueryEscape(fileName)
	return fmt.Sprintf(`%s; filename="%s"; filename*=UTF-8''%s`, disposition, encoded, encoded)
}
