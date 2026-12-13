package service

import (
	"fmt"
	"log"
	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/repository"
	"strings"
	"time"
)

// VerifyRecordDetail 承载单次区块链+IPFS 完整核验过程产出的细节，供上层 VerificationService 复用，消除重复网络与解密开销
type VerifyRecordDetail struct {
	ChainData           map[string]interface{}
	PrimaryCID          string
	ChainFileHash       string
	LocalFileHash       string
	ChainClinicalHash   string
	FileStagePassed     bool
	FileStageDetail     string
	ClinicalStagePassed bool
}

// VerifyRecord 对病历执行区块链分布式防篡改核验（含 IPFS 密文拉取 + AES-256-GCM 解密验签 + 结构化综合哈希比对）
func (s *MedicalService) VerifyRecord(r *model.MedicalRecord) {
	_ = s.VerifyRecordDetailed(r)
}

// VerifyRecordDetailed 执行单次去重核验并返回阶段细节（仅供单次 QueryAsset 与单次 IPFS 解密）
func (s *MedicalService) VerifyRecordDetailed(r *model.MedicalRecord) *VerifyRecordDetail {
	detail := &VerifyRecordDetail{
		FileStagePassed: true,
		FileStageDetail: "该病历无独立二进制附件",
	}
	if r == nil {
		return detail
	}
	if len(r.Files) == 0 && r.ID > 0 {
		if files, err := repository.DefaultMedicalRepository.FindFilesByRecordID(r.ID); err == nil {
			r.Files = files
		}
	}

	if primary := SelectPrimaryMedicalFile(r); primary != nil {
		detail.PrimaryCID = primary.IPFSCID
	}

	// 流转中的未归档就诊记录（如待医技检查、检查中、待最终确诊），尚未触发最终归档上链，不应误判为篡改
	if r.FabricTxID == "" && (r.Status == "WAITING_EXAM" || r.Status == "PROCESSING_EXAM" || r.Status == "EXAM_COMPLETED" || r.Status == "INITIAL_DIAGNOSIS") {
		r.CurrentHash = ComputeRecordHash(r)
		r.Verified = false
		r.IsTampered = false
		r.ChainHash = ""
		r.TamperReason = ""
		return detail
	}

	if blockchain.DefaultService == nil {
		currentHash := ComputeRecordHash(r)
		r.CurrentHash = currentHash
		r.Verified = false
		r.IsTampered = false
		r.ChainHash = ""
		r.TamperReason = "【区块链连接提示】区块链存证服务未就绪，暂未执行账本指纹比对"
		return detail
	}

	// 检查底层区块链服务在线状态：若处于离线/不可达状态，明确提示网络降级，严禁将网络离线误判为数据被恶意篡改
	status := blockchain.DefaultService.GetBlockchainStatus()
	if !status.Connected {
		currentHash := ComputeRecordHash(r)
		r.CurrentHash = currentHash
		r.Verified = false
		r.IsTampered = false
		r.ChainHash = ""
		r.TamperReason = fmt.Sprintf("【区块链连接提示】区块链存证网关当前未连通 (%s)，暂未完成链上指纹背书比对（底层数据完整性待网络恢复后复核）", status.Message)
		return detail
	}

	chainData, exists := blockchain.DefaultService.QueryAsset(r.RecordNo)
	if !exists || chainData == nil {
		currentHash := ComputeRecordHash(r)
		r.CurrentHash = currentHash
		r.Verified = false
		if r.FabricTxID == "" {
			r.IsTampered = false
			r.ChainHash = ""
			r.TamperReason = "【区块链存证提示】该病历尚未完成区块链分布式账本存证共识"
			return detail
		}
		// 若数据库明确登记已上链（FabricTxID 非空），但分布式账本中彻底缺失该资产，判定为存证缺失
		r.IsTampered = true
		r.ChainHash = ""
		detail.FileStagePassed = false
		detail.FileStageDetail = "区块链分布式账本缺失存证资产"
		r.TamperReason = "【区块链安全告警】该病历已登记存证交易，但在区块链分布式账本中数据缺失，未通过可信背书核验！"
		return detail
	}
	detail.ChainData = chainData
	chainCID := ""
	if c, ok := chainData["cid"].(string); ok && c != "" && c != "<nil>" {
		chainCID = c
		detail.PrimaryCID = c
	}

	chainHash := ""
	if h, ok := chainData["clinical_hash"]; ok && fmt.Sprintf("%v", h) != "" && fmt.Sprintf("%v", h) != "<nil>" {
		chainHash = fmt.Sprintf("%v", h)
	} else if h, ok := chainData["file_hash"]; ok && fmt.Sprintf("%v", h) != "" && fmt.Sprintf("%v", h) != "<nil>" {
		chainHash = fmt.Sprintf("%v", h)
	}
	r.ChainHash = chainHash
	detail.ChainClinicalHash = chainHash

	if chainHash == "" {
		currentHash := ComputeRecordHash(r)
		r.CurrentHash = currentHash
		r.Verified = false
		r.IsTampered = true
		detail.FileStagePassed = false
		detail.FileStageDetail = "链上存证指纹为空"
		r.TamperReason = "【区块链安全告警】链上存证数据关键指纹为空，未能通过可信背书校验！"
		return detail
	}

	// 阶段 0：若存在关联 IPFS 密文附件，真实拉取 IPFS 密文块并校验 AES-256-GCM AuthTag 与明文 SHA-256
	chainFileHash := ""
	if fh, ok := chainData["file_hash"]; ok && fmt.Sprintf("%v", fh) != "" && fmt.Sprintf("%v", fh) != "<nil>" {
		chainFileHash = fmt.Sprintf("%v", fh)
	}
	detail.ChainFileHash = chainFileHash

	if primaryFile := SelectPrimaryMedicalFile(r); primaryFile != nil {
		if detail.PrimaryCID == "" {
			detail.PrimaryCID = primaryFile.IPFSCID
		}
		if detail.ChainFileHash == "" {
			detail.ChainFileHash = primaryFile.FileHash
		}
		if primaryFile.IPFSCID != "" {
			_, decryptedFileHash, decErr := s.DecryptFileAndComputeHash(r, primaryFile)
			if decErr != nil {
				r.CurrentHash = ComputeRecordHash(r)
				r.IsTampered = true
				r.Verified = false
				detail.FileStagePassed = false
				detail.LocalFileHash = "AES_GCM_TAG_OR_IPFS_ERR"
				detail.FileStageDetail = fmt.Sprintf("【严重告警】从 IPFS 节点拉取加密块或 AES-256-GCM 认证标签校验失败 (%v)，密文可能已被篡改或破坏", decErr)
				r.TamperReason = fmt.Sprintf("【IPFS 密文安全告警】链下 IPFS 密文块拉取或 AES-256-GCM 认证标签校验失败 (%v)！密文可能已被篡改或替换！", decErr)
				return detail
			}
			// 若链上登记的主 CID 与本地主附件 CID 不一致，必须按链上 CID 找到对应附件并真实拉取解密验真，禁止通过新增伪造附件绕过
			if chainCID != "" && primaryFile.IPFSCID != chainCID {
				var chainSibling *model.MedicalFile
				for idx := range r.Files {
					if r.Files[idx].IPFSCID == chainCID {
						chainSibling = &r.Files[idx]
						break
					}
				}
				if chainSibling == nil {
					r.CurrentHash = ComputeRecordHash(r)
					r.IsTampered = true
					r.Verified = false
					detail.FileStagePassed = false
					detail.LocalFileHash = decryptedFileHash
					detail.FileStageDetail = "【严重告警】链上登记的主 IPFS CID 在病历附件中缺失，可能存在附件被恶意替换"
					r.TamperReason = "【IPFS 密文安全告警】链上登记的主 IPFS CID 在病历附件中缺失，未能通过完整性核验！"
					return detail
				}
				_, sibDecHash, sibErr := s.DecryptFileAndComputeHash(r, chainSibling)
				if sibErr != nil || (chainSibling.FileHash != "" && sibDecHash != chainSibling.FileHash) {
					r.CurrentHash = ComputeRecordHash(r)
					r.IsTampered = true
					r.Verified = false
					detail.FileStagePassed = false
					detail.LocalFileHash = "AES_GCM_TAG_OR_IPFS_ERR"
					detail.FileStageDetail = "【严重告警】链上锚定的原始 IPFS 密文解密或指纹校验失败，密文可能已被篡改或销毁"
					r.TamperReason = "【IPFS 密文安全告警】链上锚定的原始 IPFS 密文解密或指纹校验失败！"
					return detail
				}
			}
			matchedHash, fileMatched := MatchRecordChainFileHash(r.Files, primaryFile, decryptedFileHash, chainFileHash)
			// 多附件兜底匹配时，若主附件非链上主 CID 且链上 file_hash 指向其他有 CID 的附件，同样要求对目标附件执行真实 IPFS 解密验真
			if fileMatched && chainFileHash != "" && decryptedFileHash != chainFileHash && chainCID != "" && primaryFile.IPFSCID != chainCID {
				sibVerified := false
				for idx := range r.Files {
					f := &r.Files[idx]
					if f.FileHash == chainFileHash {
						if f.IPFSCID == "" {
							sibVerified = true
							break
						}
						if _, sibHash, sibErr := s.DecryptFileAndComputeHash(r, f); sibErr == nil && sibHash == chainFileHash {
							sibVerified = true
							break
						}
					}
				}
				if !sibVerified {
					fileMatched = false
				}
			}
			detail.LocalFileHash = matchedHash
			if !fileMatched || (primaryFile.EncryptedDEK != "" && chainFileHash == "") {
				expectedFH := chainFileHash
				if expectedFH == "" {
					expectedFH = primaryFile.FileHash
				}
				r.CurrentHash = ComputeRecordHash(r)
				r.IsTampered = true
				r.Verified = false
				detail.FileStagePassed = false
				detail.FileStageDetail = "【严重告警】IPFS 解密明文计算的 SHA-256 指纹与链上登记 FileHash 不匹配，附件可能遭篡改替换"
				r.TamperReason = fmt.Sprintf("【IPFS 密文安全告警】IPFS 解密明文 SHA-256 (%s...) 与链上登记文件指纹 (%s...) 不匹配！", ShortHashPrefix(decryptedFileHash), ShortHashPrefix(expectedFH))
				return detail
			}
			detail.FileStagePassed = true
			detail.FileStageDetail = "已从 IPFS 节点拉取密文块并通过 AES-256-GCM 认证标签与 AAD 校验，解密明文计算的 SHA-256 指纹与链上登记 FileHash 完全吻合"
		} else {
			detail.LocalFileHash = primaryFile.FileHash
			if primaryFile.FileHash != detail.ChainFileHash {
				r.CurrentHash = ComputeRecordHash(r)
				r.IsTampered = true
				r.Verified = false
				detail.FileStagePassed = false
				detail.FileStageDetail = "附件指纹不匹配，可能存在离线修改或篡改替换"
				r.TamperReason = fmt.Sprintf("【区块链安全告警】病历附件指纹 (%s...) 与链上登记文件指纹 (%s...) 不匹配！附件可能遭离线篡改！", ShortHashPrefix(primaryFile.FileHash), ShortHashPrefix(detail.ChainFileHash))
				return detail
			}
			detail.FileStagePassed = true
			detail.FileStageDetail = "附件与医学影像二进制明文计算的 SHA-256 指纹与链上登记 FileHash 完全吻合"
		}
	}

	// 动态智能比对：针对就诊流程中的临床多维结构化数据与附件进行严密防篡改核验
	matched := false
	matchedHash := ""

	// 1. 首先以当前病历所有临床字段+主附件指纹计算综合哈希
	defaultHash := ComputeRecordHash(r)
	if defaultHash == chainHash {
		matched = true
		matchedHash = defaultHash
	} else if len(r.Files) > 1 {
		// 2. 若存在多个流转阶段附件，检查是否与某一历史归档阶段关联哈希一致（统一使用全字段规范摘要）
		for _, f := range r.Files {
			calc := ComputeRecordHashWithFileHash(r, f.FileHash)
			if calc == chainHash {
				matched = true
				matchedHash = calc
				break
			}
		}
	}

	if matchedHash == "" {
		matchedHash = defaultHash
	}
	r.CurrentHash = matchedHash
	detail.ClinicalStagePassed = matched

	// 严密安全校验：凡是计算哈希与链上不可篡改指纹不相等的，绝对判定为篡改！
	if !matched {
		r.IsTampered = true
		r.Verified = false
		subMatched := matchedHash
		if len(subMatched) > 16 {
			subMatched = subMatched[:16]
		}
		subChain := chainHash
		if len(subChain) > 16 {
			subChain = subChain[:16]
		}
		r.TamperReason = fmt.Sprintf("【区块链安全告警】病历关键临床数据（主诉/现病史/体征/诊断/处置）或文件指纹已被恶意篡改！当前哈希: %s..., 链上不可篡改凭证: %s...", subMatched, subChain)
	} else {
		r.IsTampered = false
		r.Verified = true
	}
	return detail
}

// EnsureBaselineLedgerAnchored 初始化或补充链上初始资产存证，确保种子病历在数据库被攻击篡改前已将基准哈希固化在 Fabric 账本中
func EnsureBaselineLedgerAnchored() {
	if blockchain.DefaultService == nil {
		return
	}

	// 1. 仅在非生产模式下自动注入与更新 3 份标准种子病历 (REC20250501001, REC20250502002, REC20250503003)
	if !config.AppConfig.IsProduction() {
		seedRecordDefinitions := []struct {
			RecordNo       string
			PatientUserNo  string
			DoctorUserNo   string
			HospitalID     uint64
			DepartmentName string
			DataType       string
			EncounterType  string
			OnsetTime      string
			Duration       string
			Symptoms       string
			ChiefComplaint string
			Etiology       string
			Diagnosis      string
			TreatmentPlan  string
			FileContent    string
		}{
			{
				RecordNo:       "REC20250501001",
				PatientUserNo:  "pat_zhang",
				DoctorUserNo:   "doc_li",
				HospitalID:     1,
				DepartmentName: "心内科",
				DataType:       "EMR",
				EncounterType:  "OUTPATIENT",
				OnsetTime:      "2025-04-10",
				Duration:       "2周",
				Symptoms:       "反复心前区闷痛伴胸闷",
				ChiefComplaint: "活动后胸痛胸闷6月，加重1周",
				Etiology:       "劳累及情绪激动诱发",
				Diagnosis:      "冠状动脉粥样硬化性心脏病 劳力性心绞痛",
				TreatmentPlan:  "单硝酸异山梨酯缓释片 30mg qd, 阿托伐他汀 20mg qn",
				FileContent:    "广州第一附属医院 门诊电子病历 [REC20250501001]\n患者: 张三\n经治医生: 李建国 (主任医师)\n诊断: 冠状动脉粥样硬化性心脏病 劳力性心绞痛\n医嘱: 规范抗心肌缺血与降脂稳定斑块治疗。",
			},
			{
				RecordNo:       "REC20250502002",
				PatientUserNo:  "pat_zhang",
				DoctorUserNo:   "doc_wang",
				HospitalID:     2,
				DepartmentName: "心内科",
				DataType:       "EMR",
				EncounterType:  "OUTPATIENT",
				OnsetTime:      "2025-04-15",
				Duration:       "1个月",
				Symptoms:       "间歇性头晕、颈项发胀伴睡眠不佳",
				ChiefComplaint: "血压升高伴头胀2周，最高达 180/110 mmHg",
				Etiology:       "高盐饮食及工作熬夜",
				Diagnosis:      "原发性高血压 3级 (很高危组)",
				TreatmentPlan:  "苯磺酸氨氯地平片 5mg qd, 替米沙坦片 40mg qd",
				FileContent:    "深圳中心医院 门诊电子病历 [REC20250502002]\n患者: 张三\n经治医生: 王明德 (主治医师)\n诊断: 原发性高血压 3级 (很高危组)\n医嘱: 规律服用降压药，严格监测晨起与晚间血压。",
			},
			{
				RecordNo:       "REC20250503003",
				PatientUserNo:  "pat_zhang",
				DoctorUserNo:   "doc_chen",
				HospitalID:     2,
				DepartmentName: "急诊科",
				DataType:       "EMR",
				EncounterType:  "EMERGENCY",
				OnsetTime:      "2025-05-03 08:30",
				Duration:       "2小时",
				Symptoms:       "突发剧烈胸骨后压榨样疼痛，向左肩放射，面色苍白大汗",
				ChiefComplaint: "突发持续剧烈胸痛2小时伴大汗",
				Etiology:       "急性心肌缺血坏死",
				Diagnosis:      "急性广泛前壁心肌梗死 (AMI) Killip II级",
				TreatmentPlan:  "急诊冠脉造影(CAG)及经皮冠状动脉介入治疗(PCI)，植入DES支架1枚",
				FileContent:    "深圳中心医院 急诊抢救记录 [REC20250503003]\n患者: 张三\n经治医生: 陈建明 (主治医师)\n诊断: 急性广泛前壁心肌梗死 (AMI) Killip II级\n抢救处置: 紧急开通绿色通道行急诊PCI开通闭塞前降支。",
			},
		}

		masterKey := config.AppConfig.GetAESMasterKey()
		ipfsSvc := DefaultMedicalService.GetIPFSService()

		for _, seed := range seedRecordDefinitions {
			pat, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(seed.PatientUserNo)
			if err != nil {
				continue
			}
			doc, err := repository.DefaultUserRepository.FindUserByIDOrNoOrUsername(seed.DoctorUserNo)
			if err != nil {
				continue
			}

			var existing *model.MedicalRecord
			recFound := false
			if candidate, recErr := repository.DefaultMedicalRepository.RecordByNoSimple(seed.RecordNo); recErr == nil {
				existing = candidate
				recFound = true
			}

			fileData := []byte(seed.FileContent)
			expectedFileHash := crypto.ComputeSHA256(fileData)
			seedModel := model.MedicalRecord{
				RecordNo:       seed.RecordNo,
				DataType:       seed.DataType,
				EncounterType:  seed.EncounterType,
				DepartmentName: seed.DepartmentName,
				OnsetTime:      seed.OnsetTime,
				Duration:       seed.Duration,
				Symptoms:       seed.Symptoms,
				ChiefComplaint: seed.ChiefComplaint,
				Etiology:       seed.Etiology,
				TreatmentPlan:  seed.TreatmentPlan,
				Diagnosis:      seed.Diagnosis,
			}
			expectedClinicalHash := ComputeRecordHashWithFileHash(&seedModel, expectedFileHash)

			// 幂等检查：若数据库记录、IPFS 密文块以及链上存证均已完整且一致，避免每次重启重新生成随机 CID 覆盖链上存证
			if recFound && existing.FabricTxID != "" {
				if ef, efErr := repository.DefaultMedicalRepository.FindFilesByRecordID(existing.ID); efErr == nil && len(ef) > 0 && ef[0].IPFSCID != "" {
					if _, decFH, decErr := DefaultMedicalService.DecryptFileAndComputeHash(existing, &ef[0]); decErr == nil && decFH == expectedFileHash {
						if chainData, ok := blockchain.DefaultService.QueryAsset(seed.RecordNo); ok && chainData != nil {
							if fmt.Sprintf("%v", chainData["clinical_hash"]) == expectedClinicalHash && ComputeRecordHash(existing) == expectedClinicalHash {
								log.Printf("[EnsureBaselineLedgerAnchored] ✅ 种子病历 %s 已处于完整一致状态 (CID=%s, TxID=%s)，跳过重复加密上链", seed.RecordNo, ef[0].IPFSCID, existing.FabricTxID)
								continue
							}
						}
					}
				}
			}

			cipherData, encDEK, ivNonce, fileHash, err := crypto.EncryptMedicalFile(fileData, pat.ID, seed.RecordNo, masterKey)
			if err != nil {
				log.Printf("[EnsureBaselineLedgerAnchored] 加密种子病历失败 %s: %v", seed.RecordNo, err)
				continue
			}

			cid, err := ipfsSvc.Add(cipherData)
			if err != nil {
				log.Printf("[EnsureBaselineLedgerAnchored] 存储种子病历至IPFS失败 %s: %v", seed.RecordNo, err)
				continue
			}

			clinicalHash := ComputeRecordHashWithFileHash(&seedModel, fileHash)

			txID, height, commitErr := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", seed.RecordNo, map[string]interface{}{
				"record_no":      seed.RecordNo,
				"patient_id":     pat.ID,
				"doctor_id":      doc.ID,
				"hospital_id":    seed.HospitalID,
				"cid":            cid,
				"file_hash":      fileHash,
				"clinical_hash":  clinicalHash,
				"data_type":      seed.DataType,
				"encounter_type": seed.EncounterType,
				"create_time":    time.Now().Format(time.RFC3339),
			})
			// 若真实 Fabric 链上资产已存在导致 CommitAsset 报错，保留既有 TxID 与区块高度，防止抹空
			if (commitErr != nil || txID == "") && recFound && existing.FabricTxID != "" {
				txID = existing.FabricTxID
				height = existing.BlockHeight
			}

			if !recFound {
				record := model.MedicalRecord{
					RecordNo:       seed.RecordNo,
					PatientID:      pat.ID,
					DoctorID:       doc.ID,
					HospitalID:     seed.HospitalID,
					DataType:       seed.DataType,
					EncounterType:  seed.EncounterType,
					DepartmentName: seed.DepartmentName,
					OnsetTime:      seed.OnsetTime,
					Duration:       seed.Duration,
					Symptoms:       seed.Symptoms,
					ChiefComplaint: seed.ChiefComplaint,
					Etiology:       seed.Etiology,
					Diagnosis:      seed.Diagnosis,
					TreatmentPlan:  seed.TreatmentPlan,
					FabricTxID:     txID,
					BlockHeight:    height,
					Status:         "COMPLETED",
					SyncStatus:     SyncStatusCompleted,
					CreatedAt:      time.Now(),
				}
				_ = repository.DefaultMedicalRepository.CreateRecord(&record)
				fileRec := model.MedicalFile{
					RecordID:     record.ID,
					FileName:     fmt.Sprintf("规范诊疗记录_%s.pdf", seed.RecordNo),
					FileType:     "pdf",
					FileSize:     uint64(len(fileData)),
					IPFSCID:      cid,
					EncryptedDEK: encDEK,
					IVNonce:      ivNonce,
					FileHash:     fileHash,
					CreatedAt:    time.Now(),
				}
				_ = repository.DefaultMedicalRepository.CreateFile(&fileRec)
			} else {
				_ = repository.DefaultMedicalRepository.UpdateMedicalRecordFields(existing.ID, map[string]interface{}{
					"fabric_tx_id":    txID,
					"block_height":    height,
					"diagnosis":       seed.Diagnosis,
					"symptoms":        seed.Symptoms,
					"chief_complaint": seed.ChiefComplaint,
					"etiology":        seed.Etiology,
					"treatment_plan":  seed.TreatmentPlan,
					"onset_time":      seed.OnsetTime,
					"duration":        seed.Duration,
					"encounter_type":  seed.EncounterType,
					"department_name": seed.DepartmentName,
				})
				_ = repository.DefaultMedicalRepository.UpsertRecordFile(existing.ID, fmt.Sprintf("规范诊疗记录_%s.pdf", seed.RecordNo), "pdf", uint64(len(fileData)), cid, encDEK, ivNonce, fileHash)
			}
			log.Printf("[EnsureBaselineLedgerAnchored] ✅ 种子病历 %s 已真实加密注入 IPFS 并锚定账本: TxID=%s, Height=%d", seed.RecordNo, txID, height)
		}
	}

	// 2. 检查其余动态上传的已完结病历并确保上链锚定（跳过尚未完成医技检查/终诊的在途就诊单）
	list, err := repository.DefaultMedicalRepository.ListAllRecordsPreloaded()
	if err != nil {
		return
	}

	for _, rec := range list {
		if strings.HasPrefix(rec.RecordNo, "REC202505") {
			continue // 已在上方处理
		}
		if rec.Status == "INITIAL_DIAGNOSIS" || rec.Status == "WAITING_EXAM" || rec.Status == "PROCESSING_EXAM" || rec.Status == "EXAM_COMPLETED" {
			continue
		}
		fileHash := ""
		cid := ""
		if primary := SelectPrimaryMedicalFile(&rec); primary != nil {
			fileHash = primary.FileHash
			cid = primary.IPFSCID
		}
		clinicalHash := ComputeRecordHash(&rec)

		chainData, exists := blockchain.DefaultService.QueryAsset(rec.RecordNo)
		needCommit := !exists
		if exists && chainData != nil {
			currClinicalHash := strings.TrimSpace(fmt.Sprintf("%v", chainData["clinical_hash"]))
			currFileHash := strings.TrimSpace(fmt.Sprintf("%v", chainData["file_hash"]))
			// 绝不覆写已存在链上 clinical_hash 的非种子病历（防止篡改后的 DB 在重启时反向洗白链上账本）；
			// 仅在历史遗留记录链上缺失 clinical_hash 且文件指纹仍一致时执行一次回填。
			if (currClinicalHash == "" || currClinicalHash == "<nil>") && fileHash != "" && currFileHash == fileHash {
				needCommit = true
			}
		}

		if needCommit {
			txID, height, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", rec.RecordNo, map[string]interface{}{
				"record_no":     rec.RecordNo,
				"patient_id":    rec.PatientID,
				"doctor_id":     rec.DoctorID,
				"hospital_id":   rec.HospitalID,
				"cid":           cid,
				"file_hash":     fileHash,
				"clinical_hash": clinicalHash,
				"data_type":     rec.DataType,
				"create_time":   rec.CreatedAt.Format(time.RFC3339),
			})
			if err == nil {
				_ = repository.DefaultMedicalRepository.UpdateMedicalRecordFields(rec.ID, map[string]interface{}{
					"fabric_tx_id": txID,
					"block_height": height,
				})
			}
		}
	}
}
