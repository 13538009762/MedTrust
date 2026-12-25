package service

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"medtrust-backend/config"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/repository"
)

// ErrRecordNotAnchoredForTamper 拒绝针对未归档/未上链病历执行模拟篡改演练
var ErrRecordNotAnchoredForTamper = errors.New("未完成终诊归档或尚未锚定上链的病历禁止执行模拟篡改演练")

type VerificationStageItem struct {
	StageName string `json:"stage_name"`
	Passed    bool   `json:"passed"`
	LocalVal  string `json:"local_val"`
	ChainVal  string `json:"chain_val"`
	Detail    string `json:"detail"`
}

type VerificationResult struct {
	RecordID       uint64                  `json:"record_id"`
	RecordNo       string                  `json:"record_no"`
	CalculatedHash string                  `json:"calculated_hash"`
	ChainHash      string                  `json:"chain_hash"`
	Verified       bool                    `json:"verified"`
	IsTampered     bool                    `json:"is_tampered"`
	TamperReason   string                  `json:"tamper_reason,omitempty"`
	SyncStatus     string                  `json:"sync_status,omitempty"`
	CID            string                  `json:"cid"`
	FabricTxID     string                  `json:"fabric_tx_id"`
	BlockHeight    uint64                  `json:"block_height"`
	RawAsset       map[string]interface{}  `json:"raw_asset,omitempty"`
	Stages         []VerificationStageItem `json:"stages"`
	Message        string                  `json:"message"`
}

type RecordBackup struct {
	Diagnosis     string
	TreatmentPlan string
	Symptoms      string
}

type VerificationService struct {
	backups map[uint64]RecordBackup
	mu      sync.Mutex
}

var DefaultVerificationService = &VerificationService{
	backups: make(map[uint64]RecordBackup),
}

// Verify 执行动态闭环验真：从 IPFS 拉取密文解密，重算临床与明文哈希，自动比对 Fabric 账本原始指纹
func (s *VerificationService) Verify(recordID uint64, clientIP ...string) (*VerificationResult, error) {
	return s.VerifyByActor(recordID, 0, clientIP...)
}

// VerifyByActor SUP-05 / SUP-07: 带真实操作人 ID 的三阶段动态核验，返回完整 is_tampered / sync_status 状态
func (s *VerificationService) VerifyByActor(recordID, actorUserID uint64, clientIP ...string) (*VerificationResult, error) {
	ip := "SYSTEM_INTERNAL"
	if len(clientIP) > 0 && clientIP[0] != "" {
		ip = clientIP[0]
	}

	record, err := repository.DefaultMedicalRepository.FindRecordByID(recordID)
	if err != nil {
		return nil, fmt.Errorf("病历不存在: %w", err)
	}

	detail := DefaultMedicalService.VerifyRecordDetailed(record)

	chainData := detail.ChainData
	cid := detail.PrimaryCID
	chainFileHash := detail.ChainFileHash
	chainClinicalHash := record.ChainHash
	if detail.ChainClinicalHash != "" {
		chainClinicalHash = detail.ChainClinicalHash
	}

	// 阶段 1: 附件与影像 SHA-256 物理指纹验真 (复用 VerifyRecordDetailed 单次 IPFS 密文拉取 + AES-256-GCM 解密验签结果)
	stage1 := VerificationStageItem{
		StageName: "阶段一：IPFS 密文拉取与 AES-256-GCM 原始文件完整性校验",
		Passed:    detail.FileStagePassed,
		LocalVal:  detail.LocalFileHash,
		ChainVal:  chainFileHash,
		Detail:    detail.FileStageDetail,
	}

	// 阶段 2: 结构化病历 SHA-256 规范综合摘要验真
	stage2Pass := chainData != nil && detail.ClinicalStagePassed && !record.IsTampered
	stage2 := VerificationStageItem{
		StageName: "阶段二：结构化临床数据 SHA-256 规范综合摘要验真",
		Passed:    stage2Pass,
		LocalVal:  record.CurrentHash,
		ChainVal:  chainClinicalHash,
		Detail: func() string {
			if stage2Pass {
				if detail.LocalFileHash == "KEK_MISMATCH" || detail.LocalFileHash == "IPFS_NODE_UNAVAILABLE" {
					return "数据库临床核心结构化字段与区块链账本 ClinicalHash 一致（阶段一附件待主密钥/IPFS 恢复后复验）"
				}
				return "数据库18项临床核心结构化字段与主附件哈希构成的综合摘要与 Fabric 账本 ClinicalHash 100% 一致"
			}
			if chainData == nil {
				return "区块链分布式账本中尚未检索到该病历存证资产，无法完成 ClinicalHash 比对"
			}
			return "【严重告警】数据库中临床文字内容已被黑客直接篡改，与区块链原始背书指纹严重失配"
		}(),
	}

	// 阶段 3: 联盟链分布式账本与节点背书凭证核验（拒绝伪造占位符 RECONCILED_ON_CHAIN，并如实区分 Live Fabric 与 MockLedger）
	channelID := strings.TrimSpace(config.AppConfig.Blockchain.ChannelID)
	if channelID == "" {
		channelID = "medicalchannel"
	}
	isLiveFabric := blockchain.DefaultService != nil && blockchain.DefaultService.IsLiveFabric()
	endorserMSP := chainStringField(chainData, "endorser_msp_id")
	hasRealTxID := record.FabricTxID != "" && record.FabricTxID != "RECONCILED_ON_CHAIN"
	syncReady := record.SyncStatus == "" || record.SyncStatus == SyncStatusCompleted
	stage3Pass := chainData != nil && hasRealTxID && syncReady && (!isLiveFabric || endorserMSP != "")
	stage3ChainVal := fmt.Sprintf("Block #%d | Channel: %s | 模式: 本地仿真账本 (MockLedger)", record.BlockHeight, channelID)
	if isLiveFabric {
		mspLabel := endorserMSP
		if mspLabel == "" {
			mspLabel = "缺失背书MSP"
		}
		stage3ChainVal = fmt.Sprintf("Block #%d | Channel: %s | Endorser: %s", record.BlockHeight, channelID, mspLabel)
	}
	stage3 := VerificationStageItem{
		StageName: "阶段三：联盟链分布式背书与出块凭据核验",
		Passed:    stage3Pass,
		LocalVal:  record.FabricTxID,
		ChainVal:  stage3ChainVal,
		Detail: func() string {
			if stage3Pass {
				if isLiveFabric {
					return fmt.Sprintf("Hyperledger Fabric 2.5 联盟链节点 (%s) 背书有效，区块真实固化存证", endorserMSP)
				}
				return "本地仿真账本模式存证有效（非多组织生产联盟链背书），数据指纹固化一致"
			}
			if record.FabricTxID == "RECONCILED_ON_CHAIN" {
				return "存证交易 ID 为对账占位符 (RECONCILED_ON_CHAIN)，缺失真实链上交易哈希"
			}
			if !syncReady {
				return fmt.Sprintf("该病历链上存证同步状态为 %s（非 COMPLETED 终态），尚未完成最终对账确认", record.SyncStatus)
			}
			if isLiveFabric && chainData != nil && endorserMSP == "" {
				return "联盟链资产缺失背书组织 MSP 标识 (endorser_msp_id)，未通过可信背书核验"
			}
			return "尚未在联盟链网络形成完整交易背书"
		}(),
	}

	stages := []VerificationStageItem{stage1, stage2, stage3}

	verified := stage1.Passed && stage2.Passed && stage3.Passed && !record.IsTampered && record.Verified
	msg := "动态核验成功：数据库临床内容与 Fabric 链上固化凭证完全一致，数据真实完整，未遭篡改"
	if !isLiveFabric && verified {
		msg = "动态核验成功（本地仿真账本模式）：数据库临床内容与本地账本固化凭证完全一致，未遭篡改"
	}
	if record.IsTampered {
		msg = "【高危安全警报】检测到数据完整性哈希不匹配！数据库中的病历数据已被非法篡改！"
	} else if detail.LocalFileHash == "KEK_MISMATCH" || detail.LocalFileHash == "IPFS_NODE_UNAVAILABLE" {
		msg = detail.FileStageDetail
	} else if !stage3Pass {
		msg = "【区块链同步告警】" + stage3.Detail
	} else if !record.Verified {
		msg = record.TamperReason
		if msg == "" {
			msg = "【区块链存证提示】该病历尚未完成区块链分布式账本存证共识"
		}
	}

	DefaultAuditService.Log(actorUserID, "VERIFY", "RECORD", record.RecordNo, record.HospitalID, func() string {
		if verified {
			return "SUCCESS"
		}
		return "FAILED"
	}(), func() string {
		if !record.IsTampered {
			return "LOW"
		}
		return "HIGH"
	}(), ip)

	// WP-12: 单记录端点执行完整三阶段核验后，将结论持久化到 IntegrityStatus，
	// 供列表/总览端点 O(1) 读取，避免每个列表请求触发 O(N) Fabric+IPFS 同步核验
	if record.IsTampered {
		_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(record.ID, "TAMPERED")
	} else if verified {
		_ = repository.DefaultMedicalRepository.UpdateIntegrityStatus(record.ID, "VERIFIED")
	}

	return &VerificationResult{
		RecordID:       record.ID,
		RecordNo:       record.RecordNo,
		CalculatedHash: record.CurrentHash,
		ChainHash:      record.ChainHash,
		Verified:       verified,
		IsTampered:     record.IsTampered,
		TamperReason:   record.TamperReason,
		SyncStatus:     record.SyncStatus,
		CID:            cid,
		FabricTxID:     record.FabricTxID,
		BlockHeight:    record.BlockHeight,
		RawAsset:       chainData,
		Stages:         stages,
		Message:        msg,
	}, nil
}

const (
	tamperDiagnosisSuffix     = " [恶意篡改：伪造头孢曲松钠严重过敏史与青霉素休克体征]"
	tamperTreatmentPlanSuffix = " [非法篡改医嘱：立即停用原方案，改用大剂量高糖输注 (篡改指纹)]"
	legacyTamperTreatmentPlan = "【非法篡改医嘱】立即停用原方案，改用大剂量高糖输注 (篡改指纹)"
)

// SimulateTamper 模拟真实数据库恶意篡改演练 (可逆后缀标记，服务重启后亦可 100% 无损恢复原文)
func (s *VerificationService) SimulateTamper(recordID uint64, clientIP ...string) (*VerificationResult, error) {
	return s.SimulateTamperByActor(recordID, 0, clientIP...)
}

// SimulateTamperByActor SUP-05 / SUP-07: 记录真实操作人 ID 并拒绝未归档/未上链病历篡改演练
func (s *VerificationService) SimulateTamperByActor(recordID, actorUserID uint64, clientIP ...string) (*VerificationResult, error) {
	ip := "SYSTEM_INTERNAL"
	if len(clientIP) > 0 && clientIP[0] != "" {
		ip = clientIP[0]
	}

	record, err := repository.DefaultMedicalRepository.FindRecordSimpleByID(recordID)
	if err != nil {
		return nil, fmt.Errorf("病历不存在: %w", err)
	}
	if record.FabricTxID == "" || record.Status != "COMPLETED" {
		return nil, ErrRecordNotAnchoredForTamper
	}

	s.mu.Lock()
	if s.backups == nil {
		s.backups = make(map[uint64]RecordBackup)
	}
	if _, exists := s.backups[recordID]; !exists {
		s.backups[recordID] = RecordBackup{
			Diagnosis:     record.Diagnosis,
			TreatmentPlan: record.TreatmentPlan,
			Symptoms:      record.Symptoms,
		}
	}
	s.mu.Unlock()

	// 模拟黑客绕过应用层直接篡改底层数据库内容（采用幂等可逆后缀，不破坏原始医嘱文本）
	if !strings.Contains(record.Diagnosis, tamperDiagnosisSuffix) {
		record.Diagnosis = record.Diagnosis + tamperDiagnosisSuffix
	}
	if !strings.Contains(record.TreatmentPlan, tamperTreatmentPlanSuffix) {
		record.TreatmentPlan = record.TreatmentPlan + tamperTreatmentPlanSuffix
	}
	if err := repository.DefaultMedicalRepository.UpdateMedicalRecord(record); err != nil {
		return nil, fmt.Errorf("模拟篡改保存失败: %w", err)
	}

	DefaultAuditService.Log(actorUserID, "TAMPER_ATTACK", "RECORD", record.RecordNo, record.HospitalID, "INTERCEPTED", "HIGH", ip)

	// 触发即时比对核验，立即产生红标高危警报
	return s.VerifyByActor(recordID, actorUserID, ip)
}

// RestoreTamperedRecord 一键恢复病历真实数据并重新核验通过
func (s *VerificationService) RestoreTamperedRecord(recordID uint64, clientIP ...string) (*VerificationResult, error) {
	return s.RestoreTamperedRecordByActor(recordID, 0, clientIP...)
}

// RestoreTamperedRecordByActor SUP-05 / SUP-07: 记录真实操作人 ID 并在复验后按真实结果落库审计状态
func (s *VerificationService) RestoreTamperedRecordByActor(recordID, actorUserID uint64, clientIP ...string) (*VerificationResult, error) {
	ip := "SYSTEM_INTERNAL"
	if len(clientIP) > 0 && clientIP[0] != "" {
		ip = clientIP[0]
	}

	record, err := repository.DefaultMedicalRepository.FindRecordSimpleByID(recordID)
	if err != nil {
		return nil, fmt.Errorf("病历不存在: %w", err)
	}

	s.mu.Lock()
	var backup RecordBackup
	var exists bool
	if s.backups != nil {
		backup, exists = s.backups[recordID]
	}
	if exists {
		record.Diagnosis = backup.Diagnosis
		record.TreatmentPlan = backup.TreatmentPlan
		record.Symptoms = backup.Symptoms
		delete(s.backups, recordID)
	} else {
		record.Diagnosis = strings.ReplaceAll(record.Diagnosis, tamperDiagnosisSuffix, "")
		record.TreatmentPlan = strings.ReplaceAll(record.TreatmentPlan, tamperTreatmentPlanSuffix, "")
		record.TreatmentPlan = strings.ReplaceAll(record.TreatmentPlan, legacyTamperTreatmentPlan, "")
	}
	s.mu.Unlock()

	if err := repository.DefaultMedicalRepository.UpdateMedicalRecord(record); err != nil {
		return nil, fmt.Errorf("恢复病历保存失败: %w", err)
	}

	res, vErr := s.VerifyByActor(recordID, actorUserID, ip)
	auditRes := "PARTIAL"
	riskLvl := "MEDIUM"
	if vErr == nil && res != nil && res.Verified {
		auditRes = "SUCCESS"
		riskLvl = "LOW"
	} else if vErr != nil {
		auditRes = "FAILED"
		riskLvl = "HIGH"
	}
	DefaultAuditService.Log(actorUserID, "TAMPER_RESTORE", "RECORD", record.RecordNo, record.HospitalID, auditRes, riskLvl, ip)

	return res, vErr
}
