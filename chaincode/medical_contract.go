package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hyperledger/fabric-contract-api-go/contractapi"
)

// deterministicTimestamp 获取确定性账本交易时间戳：优先采用背书节点一致的 Fabric TxTimestamp，
// 防止客户端在载荷中伪造/倒签历史或未来时间；仅在测试桩无 TxTimestamp 时回退至合法 RFC3339 传入值。
func deterministicTimestamp(ctx contractapi.TransactionContextInterface, provided string) string {
	if stub := ctx.GetStub(); stub != nil {
		if ts, err := stub.GetTxTimestamp(); err == nil && ts != nil {
			return time.Unix(ts.Seconds, int64(ts.Nanos)).UTC().Format(time.RFC3339)
		}
	}
	cleaned := strings.TrimSpace(provided)
	if cleaned != "" && cleaned != "<nil>" {
		if parsed, err := time.Parse(time.RFC3339, cleaned); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	return "1970-01-01T00:00:00Z"
}

// mspIDPattern 联盟成员 MSP 标识格式约定 (如 Org1MSP / HospitalAMSP)
var mspIDPattern = regexp.MustCompile(`^[A-Za-z0-9]+MSP$`)

// stampIdentityFromContext (WP-11) 从交易上下文提取提交方 MSP 归属与客户端身份，
// 校验 MSP 非空且符合联盟注册格式后盖章到账本状态，客户端载荷无法 spoof 组织来源。
func stampIdentityFromContext(ctx contractapi.TransactionContextInterface, endorserMSPID, clientIdentityID *string) error {
	mspID, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return fmt.Errorf("提取提交方 MSP 身份失败: %v", err)
	}
	if mspID == "" {
		return fmt.Errorf("交易提交方 MSP ID 为空，拒绝确权存证")
	}
	if !mspIDPattern.MatchString(mspID) {
		return fmt.Errorf("提交方 MSP ID %q 不符合联盟注册 MSP 格式 (^[A-Za-z0-9]+MSP$)，拒绝确权存证", mspID)
	}
	*endorserMSPID = mspID

	if clientID, idErr := ctx.GetClientIdentity().GetID(); idErr == nil && clientID != "" {
		*clientIdentityID = clientID
	}
	return nil
}

const (
	maxAuditScanLimit    = 500
	auditRecordIndexName = "audit~record~log"
	auditKeyStart        = "AUDIT_"
	// '_' (0x5F) 的下一个 ASCII 字节为 '`' (0x60)，构成 AUDIT_ 前缀的严格字节序上界
	auditKeyEnd = "AUDIT`"
)

// isAuthorizedEmergencyAuditor 严格 Fail-Closed 校验调用方是否具备监管审计权限：
// 独立监管组织 (RegulatorMSP/SupervisorMSP/AdminMSP) 允许执行（若证书携带 role 属性仍须为 supervisor/admin）；
// 医院共享组织 (Org1MSP/Org2MSP) 强制要求证书携带 Fabric CA 签发的 role=supervisor/admin ecert 属性，
// 彻底杜绝普通医院证书（如无 role 属性的 Admin@org1 / User1@org1 / Admin@org2）越权自批破窗事件。
func isAuthorizedEmergencyAuditor(ctx contractapi.TransactionContextInterface) (string, string, error) {
	var mspID, clientID string
	if err := stampIdentityFromContext(ctx, &mspID, &clientID); err != nil {
		return "", "", err
	}
	role, found, attrErr := ctx.GetClientIdentity().GetAttributeValue("role")
	if attrErr != nil {
		return "", "", fmt.Errorf("提取客户端角色属性失败（Fail-Closed 拒绝）: %v", attrErr)
	}
	cleanRole := strings.ToLower(strings.TrimSpace(role))
	if found {
		if cleanRole != "supervisor" && cleanRole != "admin" {
			return "", "", fmt.Errorf("客户端角色 %q 无权执行破窗监管裁决（仅限 supervisor/admin）", role)
		}
	}
	switch mspID {
	case "RegulatorMSP", "SupervisorMSP", "AdminMSP":
		return mspID, clientID, nil
	case "Org1MSP", "Org2MSP":
		if !found || cleanRole == "" {
			return "", "", fmt.Errorf("医院组织 %s 调用方缺少必需的监管角色属性 (role=supervisor/admin)，拒绝越权自批破窗裁决", mspID)
		}
		return mspID, clientID, nil
	default:
		return "", "", fmt.Errorf("组织 MSP %q 无权修改紧急破窗监管裁决状态", mspID)
	}
}

// PaginatedAuditResult 分页审计日志查询结果
type PaginatedAuditResult struct {
	Records      []*AuditLog `json:"records"`
	Bookmark     string      `json:"bookmark"`
	FetchedCount int32       `json:"fetched_count"`
}

// MedicalContract 医疗数据存证与共享控制智能合约
type MedicalContract struct {
	contractapi.Contract
}

// MedicalRecord 符合极简链上存证原则的病历记录 (密文存 IPFS)
type MedicalRecord struct {
	RecordID   string `json:"record_id"`
	CID        string `json:"cid"`
	FileHash   string `json:"file_hash"`
	HospitalID string `json:"hospital_id"`
	DataType   string `json:"data_type"`
	Timestamp  string `json:"timestamp"`
}

// Authorization 符合链上原则的患者授权存证
type Authorization struct {
	AuthorizationID    string `json:"authorization_id"`
	PatientID          string `json:"patient_id"`
	DoctorID           string `json:"doctor_id"`
	HospitalID         string `json:"hospital_id"`
	AuthorizationScope string `json:"authorization_scope"`
	ExpireTime         string `json:"expire_time"`
	Status             string `json:"status"`
}

// AuditLog 符合链上原则的审计日志存证（保留完整溯源与背书字段以对齐 AuditRecord）
type AuditLog struct {
	AuditID          string `json:"audit_id"`
	UserID           string `json:"user_id"`
	Action           string `json:"action"`
	RecordID         string `json:"record_id"`
	RiskLevel        string `json:"risk_level"`
	Timestamp        string `json:"timestamp"`
	TargetType       string `json:"target_type,omitempty" metadata:",optional"`
	HospitalID       string `json:"hospital_id,omitempty" metadata:",optional"`
	Result           string `json:"result,omitempty" metadata:",optional"`
	Reason           string `json:"reason,omitempty" metadata:",optional"`
	EndorserMSPID    string `json:"endorser_msp_id,omitempty" metadata:",optional"`
	ClientIdentityID string `json:"client_identity_id,omitempty" metadata:",optional"`
}

// MedicalAsset 医疗数据上链存证资产 (向前兼容)
type MedicalAsset struct {
	RecordID     string `json:"record_id"`     // 病历业务流水号 (如 ENC2026...)
	PatientID    string `json:"patient_id"`    // 患者编号
	CID          string `json:"cid"`           // IPFS 密文寻址哈希 (如 Qm...)
	FileHash     string `json:"file_hash"`     // 原始文件明文 SHA-256 指纹
	ClinicalHash string `json:"clinical_hash"` // 临床病历多维结构化 SHA-256 综合摘要
	HospitalID   string `json:"hospital_id"`   // 开具医院标识
	CreatorID    string `json:"creator_id"`    // 签署医生标识
	DataType     string `json:"data_type"`     // EMR, REPORT, IMAGE
	CreateTime   string `json:"create_time"`   // 上链时间戳

	// WP-11: 链上 MSP 背书身份确权——由链码从 ClientIdentity 提取并盖章，
	// 客户端载荷无法伪造组织来源归属
	EndorserMSPID    string `json:"endorser_msp_id,omitempty" metadata:",optional"`
	ClientIdentityID string `json:"client_identity_id,omitempty" metadata:",optional"`
}


// AuthorizationRecord 患者授权上链存证（统一授权账本结构）
type AuthorizationRecord struct {
	AuthNo     string `json:"auth_no"`
	PatientID  string `json:"patient_id"`
	TargetType string `json:"target_type"` // DOCTOR, HOSPITAL, ALL_DOCTORS, PRIVATE
	TargetID   string `json:"target_id"`
	Scope      string `json:"scope"` // ALL, SINGLE
	RecordID   string `json:"record_id"`
	Status     string `json:"status"` // ACTIVE, REVOKED
	Timestamp  string `json:"timestamp"`
	HospitalID string `json:"hospital_id,omitempty" metadata:",optional"`
	ExpireTime string `json:"expire_time,omitempty" metadata:",optional"`

	// WP-11: 链码侧调用者证书身份强绑定，客户端载荷无法伪造归属
	EndorserMSPID     string `json:"endorser_msp_id,omitempty" metadata:",optional"`
	ClientIdentityID  string `json:"client_identity_id,omitempty" metadata:",optional"`
	RevokedByMSPID    string `json:"revoked_by_msp_id,omitempty" metadata:",optional"`
	RevokedByIdentity string `json:"revoked_by_identity,omitempty" metadata:",optional"`
	RevokeTime        string `json:"revoke_time,omitempty" metadata:",optional"`
}

// EmergencyAccessRecord 紧急破窗访问上链凭据
type EmergencyAccessRecord struct {
	EventNo      string `json:"event_no"`
	DoctorID     string `json:"doctor_id"`
	PatientID    string `json:"patient_id"`
	RecordID     string `json:"record_id"`
	HospitalID   string `json:"hospital_id"`
	Reason       string `json:"reason"`
	Description  string `json:"description"`
	Timestamp    string `json:"timestamp"`
	Status       string `json:"status"` // PENDING_AUDIT, UNDER_INVESTIGATION, CLOSED_APPROVED, CLOSED_VIOLATION
	SupervisorID string `json:"supervisor_id,omitempty" metadata:",optional"`
	AuditComment string `json:"audit_comment,omitempty" metadata:",optional"`
	Punishment   string `json:"punishment,omitempty" metadata:",optional"`
	AuditTime    string `json:"audit_time,omitempty" metadata:",optional"`

	// WP-11: 链码侧调用者证书身份强绑定
	EndorserMSPID     string `json:"endorser_msp_id,omitempty" metadata:",optional"`
	ClientIdentityID  string `json:"client_identity_id,omitempty" metadata:",optional"`
	AuditedByMSPID    string `json:"audited_by_msp_id,omitempty" metadata:",optional"`
	AuditedByIdentity string `json:"audited_by_identity,omitempty" metadata:",optional"`
}

// AuditRecord 全局不可篡改审计凭据
type AuditRecord struct {
	LogID      string `json:"log_id"`
	UserID     string `json:"user_id"`
	OpType     string `json:"op_type"`
	TargetType string `json:"target_type"`
	TargetID   string `json:"target_id"`
	HospitalID string `json:"hospital_id"`
	Result     string `json:"result"`
	RiskLevel  string `json:"risk_level"`
	Reason     string `json:"reason,omitempty" metadata:",optional"`
	Timestamp  string `json:"timestamp"`

	// WP-11: 链码侧调用者证书身份强绑定
	EndorserMSPID    string `json:"endorser_msp_id,omitempty" metadata:",optional"`
	ClientIdentityID string `json:"client_identity_id,omitempty" metadata:",optional"`
}

// CreateMedicalAsset 提交病历存证至分布式账本世界状态
func (c *MedicalContract) CreateMedicalAsset(ctx contractapi.TransactionContextInterface, assetJSON string) error {
	var asset MedicalAsset
	if err := json.Unmarshal([]byte(assetJSON), &asset); err != nil {
		return fmt.Errorf("反序列化病历资产失败: %v", err)
	}
	asset.RecordID = strings.TrimSpace(asset.RecordID)
	if asset.RecordID == "" {
		return fmt.Errorf("病历资产 record_id 不能为空")
	}
	asset.FileHash = strings.TrimSpace(asset.FileHash)
	asset.ClinicalHash = strings.TrimSpace(asset.ClinicalHash)
	if asset.ClinicalHash == "" && asset.FileHash == "" {
		return fmt.Errorf("病历资产 clinical_hash 与 file_hash 不能同时为空")
	}
	asset.DataType = strings.ToUpper(strings.TrimSpace(asset.DataType))
	if asset.DataType != "" {
		switch asset.DataType {
		case "EMR", "REPORT", "IMAGE", "LAB", "EXAM", "PRESCRIPTION", "SUMMARY", "OTHER":
		default:
			return fmt.Errorf("非法的病历资产类型 data_type: %q", asset.DataType)
		}
	}

	// WP-11: 拒绝客户端载荷自带的伪造 MSP 归属字段，身份以链码侧提取为准
	asset.EndorserMSPID = ""
	asset.ClientIdentityID = ""
	asset.CreateTime = deterministicTimestamp(ctx, asset.CreateTime)

	exists, err := ctx.GetStub().GetState("RECORD_" + asset.RecordID)
	if err != nil {
		return fmt.Errorf("读取账本状态失败: %v", err)
	}
	if exists != nil {
		return fmt.Errorf("病历资产 %s 已存在于账本中，不可重复创建", asset.RecordID)
	}

	// WP-11: 从交易提交方 ClientIdentity 提取并盖章 MSP 归属，客户端无法伪造
	if err := stampIdentityFromContext(ctx, &asset.EndorserMSPID, &asset.ClientIdentityID); err != nil {
		return err
	}

	assetBytes, err := json.Marshal(asset)
	if err != nil {
		return fmt.Errorf("序列化病历资产失败: %v", err)
	}
	return ctx.GetStub().PutState("RECORD_"+asset.RecordID, assetBytes)
}

// QueryMedicalAsset 查询病历链上存证摘要
func (c *MedicalContract) QueryMedicalAsset(ctx contractapi.TransactionContextInterface, recordID string) (*MedicalAsset, error) {
	recordID = strings.TrimSpace(recordID)
	if recordID == "" {
		return nil, fmt.Errorf("record_id 不能为空")
	}
	assetBytes, err := ctx.GetStub().GetState("RECORD_" + recordID)
	if err != nil {
		return nil, fmt.Errorf("读取账本失败: %v", err)
	}
	if assetBytes == nil {
		return nil, fmt.Errorf("病历资产 %s 不存在于账本中", recordID)
	}

	var asset MedicalAsset
	if err := json.Unmarshal(assetBytes, &asset); err != nil {
		return nil, err
	}
	return &asset, nil
}

// CreateAuthorizationRecord 记录患者知情授权策略
func (c *MedicalContract) CreateAuthorizationRecord(ctx contractapi.TransactionContextInterface, authJSON string) error {
	var auth AuthorizationRecord
	if err := json.Unmarshal([]byte(authJSON), &auth); err != nil {
		return fmt.Errorf("反序列化授权记录失败: %v", err)
	}
	auth.AuthNo = strings.TrimSpace(auth.AuthNo)
	if auth.AuthNo == "" {
		return fmt.Errorf("授权流水号 auth_no 不能为空")
	}

	existing, err := ctx.GetStub().GetState("AUTH_" + auth.AuthNo)
	if err != nil {
		return fmt.Errorf("读取授权状态失败: %v", err)
	}
	if existing != nil {
		return fmt.Errorf("授权记录 %s 已存在于账本中，不可重复创建", auth.AuthNo)
	}

	auth.PatientID = strings.TrimSpace(auth.PatientID)
	if auth.PatientID == "" {
		return fmt.Errorf("授权记录 patient_id 不能为空")
	}
	auth.TargetType = strings.ToUpper(strings.TrimSpace(auth.TargetType))
	switch auth.TargetType {
	case "DOCTOR", "HOSPITAL", "ALL_DOCTORS", "PRIVATE":
	default:
		return fmt.Errorf("非法的授权目标类型 target_type: %q", auth.TargetType)
	}
	auth.Scope = strings.ToUpper(strings.TrimSpace(auth.Scope))
	switch auth.Scope {
	case "ALL", "SINGLE":
	default:
		return fmt.Errorf("非法的授权范围 scope: %q", auth.Scope)
	}
	auth.Status = strings.ToUpper(strings.TrimSpace(auth.Status))
	if auth.Status != "" && auth.Status != "ACTIVE" {
		return fmt.Errorf("新建授权记录状态必须为 ACTIVE，当前值: %q", auth.Status)
	}
	auth.Status = "ACTIVE"
	auth.Timestamp = deterministicTimestamp(ctx, auth.Timestamp)

	// WP-11: 拒绝客户端伪造，链码侧盖章调用者身份
	auth.EndorserMSPID = ""
	auth.ClientIdentityID = ""
	if err := stampIdentityFromContext(ctx, &auth.EndorserMSPID, &auth.ClientIdentityID); err != nil {
		return err
	}

	authBytes, err := json.Marshal(auth)
	if err != nil {
		return fmt.Errorf("序列化授权记录失败: %v", err)
	}
	return ctx.GetStub().PutState("AUTH_"+auth.AuthNo, authBytes)
}

// RevokeAuthorizationRecord 撤销患者授权策略
func (c *MedicalContract) RevokeAuthorizationRecord(ctx contractapi.TransactionContextInterface, authNo string) error {
	authNo = strings.TrimSpace(authNo)
	if authNo == "" {
		return fmt.Errorf("授权流水号不能为空")
	}
	authBytes, err := ctx.GetStub().GetState("AUTH_" + authNo)
	if err != nil {
		return fmt.Errorf("读取授权条目失败: %v", err)
	}
	if authBytes == nil {
		return fmt.Errorf("授权条目 %s 不存在", authNo)
	}

	var auth AuthorizationRecord
	unmarshalErr := json.Unmarshal(authBytes, &auth)
	if unmarshalErr != nil || strings.TrimSpace(auth.AuthNo) == "" {
		// 兼容早期 Authorization JSON 结构迁移（避免 Go json.Unmarshal 静默清空 auth_no/target_id）
		var legacy Authorization
		if legErr := json.Unmarshal(authBytes, &legacy); legErr != nil {
			if unmarshalErr != nil {
				return fmt.Errorf("反序列化授权条目 %s 失败: %v", authNo, unmarshalErr)
			}
			return fmt.Errorf("反序列化旧版授权条目 %s 失败: %v", authNo, legErr)
		}
		if strings.TrimSpace(legacy.AuthorizationID) != "" || strings.TrimSpace(legacy.DoctorID) != "" {
			auth = AuthorizationRecord{
				AuthNo:           legacy.AuthorizationID,
				PatientID:        legacy.PatientID,
				TargetType:       "DOCTOR",
				TargetID:         legacy.DoctorID,
				HospitalID:       legacy.HospitalID,
				Scope:            legacy.AuthorizationScope,
				ExpireTime:       legacy.ExpireTime,
				Status:           legacy.Status,
				EndorserMSPID:    auth.EndorserMSPID,
				ClientIdentityID: auth.ClientIdentityID,
			}
		}
		if strings.TrimSpace(auth.AuthNo) == "" {
			auth.AuthNo = authNo
		}
	}
	// 保留原始创建者 EndorserMSPID/ClientIdentityID 溯源，先做组织归属与监管权校验再处理终态
	var revokerMSP, revokerID string
	if err := stampIdentityFromContext(ctx, &revokerMSP, &revokerID); err != nil {
		return err
	}
	ownerMSP := strings.TrimSpace(auth.EndorserMSPID)
	isOwnerMSP := ownerMSP != "" && revokerMSP == ownerMSP
	if !isOwnerMSP {
		if _, _, auditErr := isAuthorizedEmergencyAuditor(ctx); auditErr != nil {
			return fmt.Errorf("组织 MSP %q 无权撤销归属 %q 的授权记录 %s（仅原归属组织或具备监管角色身份可撤销）", revokerMSP, ownerMSP, authNo)
		}
	}
	// 终态幂等保护：已处于 REVOKED 时不再写状态，严禁覆写原始撤销人及撤销时间溯源
	if strings.EqualFold(strings.TrimSpace(auth.Status), "REVOKED") {
		return nil
	}

	auth.Status = "REVOKED"
	auth.RevokeTime = deterministicTimestamp(ctx, "")
	auth.RevokedByMSPID = revokerMSP
	auth.RevokedByIdentity = revokerID

	updatedBytes, err := json.Marshal(auth)
	if err != nil {
		return fmt.Errorf("序列化撤销后授权记录失败: %v", err)
	}
	return ctx.GetStub().PutState("AUTH_"+authNo, updatedBytes)
}

// CreateEmergencyRecord 记录 Break-Glass 紧急访问事件单
func (c *MedicalContract) CreateEmergencyRecord(ctx contractapi.TransactionContextInterface, eventJSON string) error {
	var record EmergencyAccessRecord
	if err := json.Unmarshal([]byte(eventJSON), &record); err != nil {
		return fmt.Errorf("反序列化紧急访问记录失败: %v", err)
	}
	record.EventNo = strings.TrimSpace(record.EventNo)
	if record.EventNo == "" {
		return fmt.Errorf("紧急事件编号 event_no 不能为空")
	}
	record.DoctorID = strings.TrimSpace(record.DoctorID)
	record.PatientID = strings.TrimSpace(record.PatientID)
	record.RecordID = strings.TrimSpace(record.RecordID)
	if record.DoctorID == "" || record.PatientID == "" || record.RecordID == "" {
		return fmt.Errorf("紧急事件记录 doctor_id、patient_id、record_id 均不能为空")
	}

	existing, err := ctx.GetStub().GetState("EMERGENCY_" + record.EventNo)
	if err != nil {
		return fmt.Errorf("读取紧急事件状态失败: %v", err)
	}
	if existing != nil {
		return fmt.Errorf("紧急事件单 %s 已存在于账本中，不可重复创建", record.EventNo)
	}

	// 安全强约束：创建时强制初始状态为 PENDING_AUDIT，清空任何调用方伪造的审核结论字段
	record.Timestamp = deterministicTimestamp(ctx, record.Timestamp)
	record.Status = "PENDING_AUDIT"
	record.SupervisorID = ""
	record.AuditComment = ""
	record.Punishment = ""
	record.AuditTime = ""
	record.AuditedByMSPID = ""
	record.AuditedByIdentity = ""

	// WP-11: 链码侧盖章调用者身份
	record.EndorserMSPID = ""
	record.ClientIdentityID = ""
	if err := stampIdentityFromContext(ctx, &record.EndorserMSPID, &record.ClientIdentityID); err != nil {
		return err
	}

	recordBytes, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("序列化紧急访问记录失败: %v", err)
	}
	return ctx.GetStub().PutState("EMERGENCY_"+record.EventNo, recordBytes)
}

// UpdateEmergencyStatus 监管人员更新紧急访问审核裁决状态（校验监管 MSP、状态枚举及终态不可篡改）
func (c *MedicalContract) UpdateEmergencyStatus(ctx contractapi.TransactionContextInterface, eventNo, status, supervisorID, comment, punishment, auditTime string) error {
	auditorMSP, auditorID, err := isAuthorizedEmergencyAuditor(ctx)
	if err != nil {
		return err
	}

	eventNo = strings.TrimSpace(eventNo)
	if eventNo == "" {
		return fmt.Errorf("紧急事件编号不能为空")
	}
	status = strings.TrimSpace(status)
	switch status {
	case "UNDER_INVESTIGATION", "CLOSED_APPROVED", "CLOSED_VIOLATION":
	default:
		return fmt.Errorf("非法的紧急访问裁决目标状态 %q", status)
	}
	supervisorID = strings.TrimSpace(supervisorID)
	if supervisorID == "" {
		return fmt.Errorf("审核裁决必须指定监管人员 ID (supervisor_id)")
	}

	recordBytes, err := ctx.GetStub().GetState("EMERGENCY_" + eventNo)
	if err != nil {
		return fmt.Errorf("读取紧急事件单失败: %v", err)
	}
	if recordBytes == nil {
		return fmt.Errorf("紧急事件单 %s 不存在", eventNo)
	}

	var record EmergencyAccessRecord
	if err := json.Unmarshal(recordBytes, &record); err != nil {
		return fmt.Errorf("反序列化紧急事件单 %s 失败: %v", eventNo, err)
	}
	if record.Status == "CLOSED_VIOLATION" {
		return fmt.Errorf("紧急事件单 %s 已处于终态 CLOSED_VIOLATION，禁止重复审核或篡改裁决结果", eventNo)
	}
	if record.Status == "CLOSED_APPROVED" {
		trimmedPunish := strings.TrimSpace(punishment)
		isPatientReopen := status == "UNDER_INVESTIGATION" &&
			(trimmedPunish == "" || trimmedPunish == "NONE") &&
			strings.HasPrefix(comment, "[PATIENT_OBJECTED_REOPEN]")
		if !isPatientReopen {
			return fmt.Errorf("紧急事件单 %s 已处于终态 %s，仅允许患者异议触发重开为 UNDER_INVESTIGATION", eventNo, record.Status)
		}
	}

	record.Status = status
	record.SupervisorID = supervisorID
	record.AuditComment = comment
	record.Punishment = punishment
	record.AuditTime = deterministicTimestamp(ctx, auditTime)
	// 保留原始提交者 EndorserMSPID/ClientIdentityID，审计裁决方单独盖章
	record.AuditedByMSPID = auditorMSP
	record.AuditedByIdentity = auditorID

	updatedBytes, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("序列化更新后紧急事件单失败: %v", err)
	}
	return ctx.GetStub().PutState("EMERGENCY_"+eventNo, updatedBytes)
}

// CreateMedicalRecord 提交符合链上原则的轻量病历存证 (统一映射至 CreateMedicalAsset 校验链与判重逻辑)
func (c *MedicalContract) CreateMedicalRecord(ctx contractapi.TransactionContextInterface, recordID, cid, fileHash, hospitalID, dataType, timestamp string) error {
	asset := MedicalAsset{
		RecordID:     recordID,
		CID:          cid,
		FileHash:     fileHash,
		ClinicalHash: fileHash,
		HospitalID:   hospitalID,
		DataType:     dataType,
		CreateTime:   timestamp,
	}
	raw, err := json.Marshal(asset)
	if err != nil {
		return fmt.Errorf("序列化病历资产失败: %v", err)
	}
	return c.CreateMedicalAsset(ctx, string(raw))
}

// QueryMedicalRecord 查询病历链上存证摘要 (统一返回 MedicalAsset 结构)
func (c *MedicalContract) QueryMedicalRecord(ctx contractapi.TransactionContextInterface, recordID string) (*MedicalAsset, error) {
	return c.QueryMedicalAsset(ctx, recordID)
}

// CreateAuthorization 记录患者知情授权策略 (统一收口至带 MSP 盖章与判重校验的 CreateAuthorizationRecord)
func (c *MedicalContract) CreateAuthorization(ctx contractapi.TransactionContextInterface, authorizationID, patientID, doctorID, hospitalID, authorizationScope, expireTime, status string) error {
	auth := AuthorizationRecord{
		AuthNo:     authorizationID,
		PatientID:  patientID,
		TargetType: "DOCTOR",
		TargetID:   doctorID,
		HospitalID: hospitalID,
		Scope:      authorizationScope,
		ExpireTime: expireTime,
		Status:     status,
	}
	raw, err := json.Marshal(auth)
	if err != nil {
		return fmt.Errorf("序列化授权记录失败: %v", err)
	}
	return c.CreateAuthorizationRecord(ctx, string(raw))
}

// RevokeAuthorization 撤销患者授权策略 (统一收口至带 MSP 盖章的 RevokeAuthorizationRecord)
func (c *MedicalContract) RevokeAuthorization(ctx contractapi.TransactionContextInterface, authorizationID string) error {
	return c.RevokeAuthorizationRecord(ctx, authorizationID)
}

// CreateAuditLog 记录系统敏感操作全量审计存证 (统一收口至带 MSP 盖章的 CreateAuditRecord)
func (c *MedicalContract) CreateAuditLog(ctx contractapi.TransactionContextInterface, auditID, userID, action, recordID, riskLevel, timestamp string) error {
	audit := AuditRecord{
		LogID:      auditID,
		UserID:     userID,
		OpType:     action,
		TargetType: "RECORD",
		TargetID:   recordID,
		RiskLevel:  riskLevel,
		Timestamp:  timestamp,
	}
	raw, err := json.Marshal(audit)
	if err != nil {
		return fmt.Errorf("序列化审计记录失败: %v", err)
	}
	return c.CreateAuditRecord(ctx, string(raw))
}

func unmarshalAuditLogItem(value []byte) (*AuditLog, bool) {
	var combined struct {
		AuditID          string `json:"audit_id"`
		LogID            string `json:"log_id"`
		UserID           string `json:"user_id"`
		Action           string `json:"action"`
		OpType           string `json:"op_type"`
		RecordID         string `json:"record_id"`
		TargetID         string `json:"target_id"`
		TargetType       string `json:"target_type"`
		HospitalID       string `json:"hospital_id"`
		Result           string `json:"result"`
		RiskLevel        string `json:"risk_level"`
		Reason           string `json:"reason"`
		Timestamp        string `json:"timestamp"`
		EndorserMSPID    string `json:"endorser_msp_id"`
		ClientIdentityID string `json:"client_identity_id"`
	}
	if err := json.Unmarshal(value, &combined); err != nil {
		return nil, false
	}
	entry := AuditLog{
		AuditID:          combined.AuditID,
		UserID:           combined.UserID,
		Action:           combined.Action,
		RecordID:         combined.RecordID,
		RiskLevel:        combined.RiskLevel,
		Timestamp:        combined.Timestamp,
		TargetType:       combined.TargetType,
		HospitalID:       combined.HospitalID,
		Result:           combined.Result,
		Reason:           combined.Reason,
		EndorserMSPID:    combined.EndorserMSPID,
		ClientIdentityID: combined.ClientIdentityID,
	}
	if entry.AuditID == "" {
		entry.AuditID = combined.LogID
	}
	if entry.Action == "" {
		entry.Action = combined.OpType
	}
	if entry.RecordID == "" {
		entry.RecordID = combined.TargetID
	}
	return &entry, true
}

// QueryAuditLogs 查询链上审计日志（指定 recordID 严格使用 TargetID 复合键索引，空结果直接返回不退化全扫）
func (c *MedicalContract) QueryAuditLogs(ctx contractapi.TransactionContextInterface, recordID string) ([]*AuditLog, error) {
	var qMSP, qID string
	if err := stampIdentityFromContext(ctx, &qMSP, &qID); err != nil {
		return nil, err
	}
	logs := make([]*AuditLog, 0)
	recordID = strings.TrimSpace(recordID)

	if recordID != "" && recordID != "ALL" {
		idxIter, idxErr := ctx.GetStub().GetStateByPartialCompositeKey(auditRecordIndexName, []string{recordID})
		if idxErr != nil {
			return nil, fmt.Errorf("按病历索引查询审计日志失败: %v", idxErr)
		}
		defer idxIter.Close()
		for idxIter.HasNext() && len(logs) < maxAuditScanLimit {
			kv, nextErr := idxIter.Next()
			if nextErr != nil {
				return nil, fmt.Errorf("遍历审计索引失败: %v", nextErr)
			}
			_, parts, splitErr := ctx.GetStub().SplitCompositeKey(kv.Key)
			if splitErr != nil || len(parts) < 2 {
				continue
			}
			rawAudit, getErr := ctx.GetStub().GetState(auditKeyStart + parts[1])
			if getErr != nil || rawAudit == nil {
				continue
			}
			if entry, ok := unmarshalAuditLogItem(rawAudit); ok {
				logs = append(logs, entry)
			}
		}
		return logs, nil
	}

	iterator, err := ctx.GetStub().GetStateByRange(auditKeyStart, auditKeyEnd)
	if err != nil {
		return nil, fmt.Errorf("查询审计日志失败: %v", err)
	}
	defer iterator.Close()

	scanned := 0
	for iterator.HasNext() && scanned < maxAuditScanLimit {
		item, iterErr := iterator.Next()
		if iterErr != nil {
			return nil, fmt.Errorf("遍历审计账本失败: %v", iterErr)
		}
		scanned++
		entry, ok := unmarshalAuditLogItem(item.Value)
		if !ok {
			continue
		}
		logs = append(logs, entry)
	}
	return logs, nil
}

// QueryAuditLogsPaginated 基于 Fabric 原生游标分页查询审计日志（指定 recordID 走复合键索引分页，杜绝后置过滤空页）
func (c *MedicalContract) QueryAuditLogsPaginated(ctx contractapi.TransactionContextInterface, recordID string, pageSize int32, bookmark string) (*PaginatedAuditResult, error) {
	var qMSP, qID string
	if err := stampIdentityFromContext(ctx, &qMSP, &qID); err != nil {
		return nil, err
	}
	if pageSize <= 0 {
		pageSize = 50
	} else if pageSize > 100 {
		pageSize = 100
	}
	recordID = strings.TrimSpace(recordID)
	logs := make([]*AuditLog, 0)

	if recordID != "" && recordID != "ALL" {
		idxIter, meta, err := ctx.GetStub().GetStateByPartialCompositeKeyWithPagination(auditRecordIndexName, []string{recordID}, pageSize, bookmark)
		if err != nil {
			return nil, fmt.Errorf("按病历索引分页查询审计日志失败: %v", err)
		}
		defer idxIter.Close()
		for idxIter.HasNext() {
			kv, iterErr := idxIter.Next()
			if iterErr != nil {
				return nil, fmt.Errorf("遍历分页审计索引失败: %v", iterErr)
			}
			_, parts, splitErr := ctx.GetStub().SplitCompositeKey(kv.Key)
			if splitErr != nil || len(parts) < 2 {
				continue
			}
			rawAudit, getErr := ctx.GetStub().GetState(auditKeyStart + parts[1])
			if getErr != nil || rawAudit == nil {
				continue
			}
			if entry, ok := unmarshalAuditLogItem(rawAudit); ok {
				logs = append(logs, entry)
			}
		}
		nextBookmark := ""
		var fetched int32
		if meta != nil {
			nextBookmark = meta.Bookmark
			fetched = meta.FetchedRecordsCount
		}
		return &PaginatedAuditResult{
			Records:      logs,
			Bookmark:     nextBookmark,
			FetchedCount: fetched,
		}, nil
	}

	iterator, meta, err := ctx.GetStub().GetStateByRangeWithPagination(auditKeyStart, auditKeyEnd, pageSize, bookmark)
	if err != nil {
		return nil, fmt.Errorf("分页查询审计日志失败: %v", err)
	}
	defer iterator.Close()

	for iterator.HasNext() {
		item, iterErr := iterator.Next()
		if iterErr != nil {
			return nil, fmt.Errorf("遍历分页审计账本失败: %v", iterErr)
		}
		entry, ok := unmarshalAuditLogItem(item.Value)
		if !ok {
			continue
		}
		logs = append(logs, entry)
	}

	nextBookmark := ""
	var fetched int32
	if meta != nil {
		nextBookmark = meta.Bookmark
		fetched = meta.FetchedRecordsCount
	}
	return &PaginatedAuditResult{
		Records:      logs,
		Bookmark:     nextBookmark,
		FetchedCount: fetched,
	}, nil
}

// CreateAuditRecord 记录系统敏感操作全量审计存证（同步写入 TargetID 复合键加速单病历溯源查询）
func (c *MedicalContract) CreateAuditRecord(ctx contractapi.TransactionContextInterface, auditJSON string) error {
	var audit AuditRecord
	if err := json.Unmarshal([]byte(auditJSON), &audit); err != nil {
		return fmt.Errorf("反序列化审计日志记录失败: %v", err)
	}
	audit.LogID = strings.TrimSpace(audit.LogID)
	if audit.LogID == "" {
		return fmt.Errorf("审计日志编号 log_id 不能为空")
	}
	audit.UserID = strings.TrimSpace(audit.UserID)
	audit.OpType = strings.TrimSpace(audit.OpType)
	if audit.UserID == "" || audit.OpType == "" {
		return fmt.Errorf("审计日志 user_id 与 op_type 均不能为空")
	}
	audit.RiskLevel = strings.ToUpper(strings.TrimSpace(audit.RiskLevel))
	if audit.RiskLevel != "" {
		switch audit.RiskLevel {
		case "LOW", "MEDIUM", "HIGH", "CRITICAL", "INFO":
		default:
			return fmt.Errorf("非法的审计风险等级 risk_level: %q", audit.RiskLevel)
		}
	}

	existing, err := ctx.GetStub().GetState("AUDIT_" + audit.LogID)
	if err != nil {
		return fmt.Errorf("读取审计状态失败: %v", err)
	}
	if existing != nil {
		return fmt.Errorf("审计日志 %s 已存在于账本中，禁止覆写", audit.LogID)
	}

	audit.Timestamp = deterministicTimestamp(ctx, audit.Timestamp)

	// WP-11: 链码侧盖章调用者身份
	audit.EndorserMSPID = ""
	audit.ClientIdentityID = ""
	if err := stampIdentityFromContext(ctx, &audit.EndorserMSPID, &audit.ClientIdentityID); err != nil {
		return err
	}

	targetID := strings.TrimSpace(audit.TargetID)
	var indexKey string
	if targetID != "" {
		var idxErr error
		indexKey, idxErr = ctx.GetStub().CreateCompositeKey(auditRecordIndexName, []string{targetID, audit.LogID})
		if idxErr != nil {
			return fmt.Errorf("构建审计复合索引键失败: %v", idxErr)
		}
	}

	auditBytes, err := json.Marshal(audit)
	if err != nil {
		return fmt.Errorf("序列化审计日志记录失败: %v", err)
	}
	if err := ctx.GetStub().PutState("AUDIT_"+audit.LogID, auditBytes); err != nil {
		return err
	}
	if indexKey != "" {
		if idxPutErr := ctx.GetStub().PutState(indexKey, []byte{0x00}); idxPutErr != nil {
			return fmt.Errorf("写入审计复合索引失败: %v", idxPutErr)
		}
	}
	return nil
}
