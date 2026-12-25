package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/blockchain"
	"medtrust-backend/pkg/crypto"
	"medtrust-backend/pkg/ipfs"
	"medtrust-backend/repository"
	"strconv"
	"strings"
	"time"
)

func chainUint64Field(m map[string]interface{}, keys ...string) (uint64, bool) {
	if m == nil {
		return 0, false
	}
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case uint64:
			return v, true
		case uint:
			return uint64(v), true
		case int:
			if v >= 0 {
				return uint64(v), true
			}
		case int64:
			if v >= 0 {
				return uint64(v), true
			}
		case float64:
			if v >= 0 && v == math.Trunc(v) {
				return uint64(v), true
			}
		case json.Number:
			if parsed, err := strconv.ParseUint(strings.TrimSpace(v.String()), 10, 64); err == nil {
				return parsed, true
			}
		case string:
			trimmed := strings.TrimSpace(v)
			if trimmed != "" && trimmed != "<nil>" {
				if parsed, err := strconv.ParseUint(trimmed, 10, 64); err == nil {
					return parsed, true
				}
			}
		}
	}
	return 0, false
}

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
		currentHash := ComputeRecordHashV2(r)
		r.CurrentHash = currentHash
		r.Verified = false
		r.IsTampered = true
		detail.FileStagePassed = false
		detail.FileStageDetail = "链上存证指纹为空"
		r.TamperReason = "【区块链安全告警】链上存证数据关键指纹为空，未能通过可信背书校验！"
		return detail
	}

	// 归属元数据强校验：比对链上登记的 record_id / patient_id / hospital_id / creator_id(doctor_id)，阻断归属篡改
	if chainRecNo := chainStringField(chainData, "record_id", "record_no"); chainRecNo != "" && chainRecNo != r.RecordNo {
		r.CurrentHash = ComputeRecordHashV2(r)
		r.IsTampered = true
		r.Verified = false
		detail.ClinicalStagePassed = false
		r.TamperReason = fmt.Sprintf("【区块链安全告警】病历编号与链上资产编号不符 (本地:%s, 链上:%s)！", r.RecordNo, chainRecNo)
		return detail
	}
	if chainPatientID, ok := chainUint64Field(chainData, "patient_id"); ok && chainPatientID > 0 && chainPatientID != r.PatientID {
		r.CurrentHash = ComputeRecordHashV2(r)
		r.IsTampered = true
		r.Verified = false
		detail.ClinicalStagePassed = false
		r.TamperReason = fmt.Sprintf("【区块链安全告警】病历归属患者ID与链上背书不符 (本地:%d, 链上:%d)，疑似遭恶意篡改！", r.PatientID, chainPatientID)
		return detail
	}
	if chainHospitalID, ok := chainUint64Field(chainData, "hospital_id"); ok && chainHospitalID > 0 && chainHospitalID != r.HospitalID {
		r.CurrentHash = ComputeRecordHashV2(r)
		r.IsTampered = true
		r.Verified = false
		detail.ClinicalStagePassed = false
		r.TamperReason = fmt.Sprintf("【区块链安全告警】病历所属机构ID与链上背书不符 (本地:%d, 链上:%d)，疑似遭恶意篡改！", r.HospitalID, chainHospitalID)
		return detail
	}
	if chainCreatorID, ok := chainUint64Field(chainData, "creator_id", "doctor_id"); ok && chainCreatorID > 0 && chainCreatorID != r.DoctorID {
		r.CurrentHash = ComputeRecordHashV2(r)
		r.IsTampered = true
		r.Verified = false
		detail.ClinicalStagePassed = false
		r.TamperReason = fmt.Sprintf("【区块链安全告警】病历经治医生ID与链上背书不符 (本地:%d, 链上:%d)，疑似遭恶意篡改！", r.DoctorID, chainCreatorID)
		return detail
	}

	// 阶段 0/1：校验 medical_files 存在性、主 CID 一致性，并对全部附件直连 Kubo 执行 AES-256-GCM 解密与明文 SHA-256 核验
	chainFileHash := ""
	if fh, ok := chainData["file_hash"]; ok && fmt.Sprintf("%v", fh) != "" && fmt.Sprintf("%v", fh) != "<nil>" {
		chainFileHash = fmt.Sprintf("%v", fh)
	}
	detail.ChainFileHash = chainFileHash

	primaryFile := SelectPrimaryMedicalFile(r)
	if primaryFile == nil {
		if chainCID != "" || chainFileHash != "" {
			r.CurrentHash = ComputeRecordHashV2(r)
			r.IsTampered = true
			r.Verified = false
			detail.FileStagePassed = false
			detail.LocalFileHash = "MISSING_MEDICAL_FILES"
			detail.FileStageDetail = "【严重告警】数据库缺失链上已锚定的病历附件记录 (medical_files)，附件疑似已被恶意删除"
			r.TamperReason = "【区块链安全告警】数据库缺失链上已登记的病历密文附件记录，未能通过完整性核验！"
			return detail
		}
	} else {
		if detail.PrimaryCID == "" {
			detail.PrimaryCID = primaryFile.IPFSCID
		}
		if detail.ChainFileHash == "" {
			detail.ChainFileHash = primaryFile.FileHash
		}
		// 主归档附件的 IPFS CID 必须严格匹配链上登记的主 CID，阻断通过追加伪造“归档凭据”文件劫持 SelectPrimaryMedicalFile
		if chainCID != "" && primaryFile.IPFSCID != chainCID {
			r.CurrentHash = ComputeRecordHashV2(r)
			r.IsTampered = true
			r.Verified = false
			detail.FileStagePassed = false
			detail.LocalFileHash = primaryFile.FileHash
			detail.FileStageDetail = "【严重告警】主归档附件 CID 与链上锚定主 CID 不一致，疑似遭追加伪造附件劫持或替换"
			r.TamperReason = fmt.Sprintf("【IPFS 密文安全告警】主归档附件 CID (%s) 与链上登记 CID (%s) 不一致，未能通过完整性核验！", primaryFile.IPFSCID, chainCID)
			return detail
		}

		// 全附件遍历直连验真：每一份含 CID 的附件都必须通过 Kubo 远端拉取 + AES-256-GCM 认证标签校验 + 明文哈希一致性校验
		// 注意：遇 ErrKEKMismatch 或 ErrIPFSNodeUnavailable 时严禁提前 return，必须继续执行阶段二临床综合哈希比对！
		var stage1DeferredKind string
		decryptedHashes := make(map[int]string, len(r.Files))
		primaryIdx := -1
		for idx := range r.Files {
			f := &r.Files[idx]
			if f == primaryFile {
				primaryIdx = idx
			}
			if f.IPFSCID != "" {
				_, decHash, decErr := s.DecryptFileAndComputeHashVerified(r, f, true)
				if decErr != nil {
					if errors.Is(decErr, crypto.ErrKEKMismatch) {
						stage1DeferredKind = "KEK_MISMATCH"
						detail.FileStagePassed = false
						detail.LocalFileHash = "KEK_MISMATCH"
						detail.FileStageDetail = fmt.Sprintf("【密钥轮转提示】附件 %s 的信封 KEK 标识与当前配置主密钥不匹配，请配置 AES_PREVIOUS_MASTER_KEY 或执行 rekey 轮转（非数据篡改）", f.FileName)
						break
					}
					if errors.Is(decErr, ipfs.ErrIPFSNodeUnavailable) {
						stage1DeferredKind = "IPFS_NODE_UNAVAILABLE"
						detail.FileStagePassed = false
						detail.LocalFileHash = "IPFS_NODE_UNAVAILABLE"
						detail.FileStageDetail = fmt.Sprintf("【IPFS 连接提示】IPFS 分布式存储节点当前不可达，暂未完成附件 %s 密文解封验真（非数据篡改，待节点恢复后复核）", f.FileName)
						break
					}
					r.CurrentHash = ComputeRecordHashV2(r)
					r.IsTampered = true
					r.Verified = false
					detail.FileStagePassed = false
					detail.LocalFileHash = "AES_GCM_TAG_OR_IPFS_ERR"
					detail.FileStageDetail = fmt.Sprintf("【严重告警】附件 %s 从 IPFS 拉取加密块或 AES-256-GCM 认证标签校验失败 (%v)，密文可能已被篡改或破坏", f.FileName, decErr)
					r.TamperReason = fmt.Sprintf("【IPFS 密文安全告警】附件 %s 拉取或 AES-256-GCM 认证标签校验失败 (%v)！密文可能已被篡改或替换！", f.FileName, decErr)
					return detail
				}
				if f.FileHash != "" && decHash != f.FileHash {
					r.CurrentHash = ComputeRecordHashV2(r)
					r.IsTampered = true
					r.Verified = false
					detail.FileStagePassed = false
					detail.LocalFileHash = decHash
					detail.FileStageDetail = fmt.Sprintf("【严重告警】附件 %s 解密明文 SHA-256 与登记指纹不匹配，附件可能遭篡改替换", f.FileName)
					r.TamperReason = fmt.Sprintf("【IPFS 密文安全告警】附件 %s 解密明文 SHA-256 (%s...) 与登记指纹 (%s...) 不匹配！", f.FileName, ShortHashPrefix(decHash), ShortHashPrefix(f.FileHash))
					return detail
				}
				decryptedHashes[idx] = decHash
			} else if f == primaryFile {
				if chainCID != "" {
					r.CurrentHash = ComputeRecordHashV2(r)
					r.IsTampered = true
					r.Verified = false
					detail.FileStagePassed = false
					detail.LocalFileHash = "MISSING_PRIMARY_CID"
					detail.FileStageDetail = "【严重告警】主归档附件缺失链上登记的 IPFS CID"
					r.TamperReason = "【IPFS 密文安全告警】主归档附件缺失 IPFS CID，与链上存证不符！"
					return detail
				}
				if detail.ChainFileHash != "" && f.FileHash != detail.ChainFileHash {
					r.CurrentHash = ComputeRecordHashV2(r)
					r.IsTampered = true
					r.Verified = false
					detail.FileStagePassed = false
					detail.LocalFileHash = f.FileHash
					detail.FileStageDetail = "附件指纹不匹配，可能存在离线修改或篡改替换"
					r.TamperReason = fmt.Sprintf("【区块链安全告警】病历附件指纹 (%s...) 与链上登记文件指纹 (%s...) 不匹配！附件可能遭离线篡改！", ShortHashPrefix(f.FileHash), ShortHashPrefix(detail.ChainFileHash))
					return detail
				}
			}
		}

		if stage1DeferredKind == "" {
			if primaryFile.IPFSCID != "" {
				primaryDecHash := decryptedHashes[primaryIdx]
				matchedHash, fileMatched := MatchRecordChainFileHash(r.Files, primaryFile, primaryDecHash, chainFileHash)
				// 若匹配到同病历历史附件，确认该附件亦已通过上述真实 IPFS 解密验真
				if fileMatched && chainFileHash != "" && primaryDecHash != chainFileHash {
					verifiedSibling := false
					for idx := range r.Files {
						if dh, ok := decryptedHashes[idx]; ok && dh == chainFileHash {
							verifiedSibling = true
							break
						}
					}
					if !verifiedSibling {
						fileMatched = false
					}
				}
				detail.LocalFileHash = matchedHash
				if !fileMatched || (primaryFile.EncryptedDEK != "" && chainFileHash == "") {
					expectedFH := chainFileHash
					if expectedFH == "" {
						expectedFH = primaryFile.FileHash
					}
					r.CurrentHash = ComputeRecordHashV2(r)
					r.IsTampered = true
					r.Verified = false
					detail.FileStagePassed = false
					detail.FileStageDetail = "【严重告警】IPFS 解密明文计算的 SHA-256 指纹与链上登记 FileHash 不匹配，附件可能遭篡改替换"
					r.TamperReason = fmt.Sprintf("【IPFS 密文安全告警】IPFS 解密明文 SHA-256 (%s...) 与链上登记文件指纹 (%s...) 不匹配！", ShortHashPrefix(primaryDecHash), ShortHashPrefix(expectedFH))
					return detail
				}
				detail.FileStagePassed = true
				detail.FileStageDetail = fmt.Sprintf("已直连 IPFS 完成全部 %d 份附件拉取与 AES-256-GCM 认证标签/AAD 校验，解密明文 SHA-256 指纹与链上登记 FileHash 完全吻合", len(r.Files))
			} else {
				detail.LocalFileHash = primaryFile.FileHash
				detail.FileStagePassed = true
				detail.FileStageDetail = "附件与医学影像二进制明文计算的 SHA-256 指纹与链上登记 FileHash 完全吻合"
			}
		}

		// 阶段 2 之前若阶段一被暂缓（KEK_MISMATCH / IPFS_NODE_UNAVAILABLE），继续执行阶段二临床综合哈希比对
		_ = stage1DeferredKind
	}

	// 阶段 2：优先执行 v2（全归属字段 + 全附件排序指纹）精确比对；向下兼容存量 v1 种子/历史链上资产
	matched := false
	matchedHash := ""

	v2Hash := ComputeRecordHashV2(r)
	if v2Hash == chainHash {
		matched = true
		matchedHash = v2Hash
	} else {
		// 兼容既有已锚定 v1 资产（如 REC20250501001~003 存量种子病历），仅匹配主附件 v1 摘要，严禁任意历史附件回退绕过
		v1Hash := ComputeRecordHashV1(r)
		if v1Hash == chainHash {
			matched = true
			matchedHash = v1Hash
		}
	}

	if matchedHash == "" {
		matchedHash = v2Hash
	}
	r.CurrentHash = matchedHash
	detail.ClinicalStagePassed = matched

	// 严密安全校验：凡是计算哈希与链上不可篡改指纹不相等的，绝对判定为篡改！（即使阶段一处于 KEK_MISMATCH / IPFS_NODE_UNAVAILABLE）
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
	} else if detail.LocalFileHash == "KEK_MISMATCH" || detail.LocalFileHash == "IPFS_NODE_UNAVAILABLE" {
		// 阶段二临床字段完整未篡改，仅阶段一因密钥轮转或 IPFS 离线暂未解封 -> 非篡改但尚未 Verified
		r.IsTampered = false
		r.Verified = false
		r.TamperReason = ""
	} else {
		r.IsTampered = false
		r.Verified = true
	}
	return detail
}

// EnsureBaselineLedgerAnchored 初始化或补充链上初始资产存证，确保种子病历在数据库被攻击篡改前已将基准哈希固化在 Fabric 账本中
func EnsureBaselineLedgerAnchored() {
	if config.AppConfig.IsProduction() {
		return
	}
	if blockchain.DefaultService == nil {
		return
	}

	// 1. 仅在非生产模式下自动注入与更新 3 份标准种子病历 (REC20250501001, REC20250502002, REC20250503003)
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
			seedNow := time.Now().UTC().Truncate(time.Second)
			if recFound && !existing.CreatedAt.IsZero() {
				seedNow = existing.CreatedAt.UTC().Truncate(time.Second)
			}
			seedModel := model.MedicalRecord{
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
				TreatmentPlan:  seed.TreatmentPlan,
				Diagnosis:      seed.Diagnosis,
				Status:         "COMPLETED",
				CreatedAt:      seedNow,
			}
			expectedClinicalHashV1 := ComputeRecordHashWithFileHash(&seedModel, expectedFileHash)

			// 幂等检查：若数据库记录、IPFS 密文块以及链上存证均已完整且一致（兼容存量 v1 与新版 v2），跳过重复加密上链
			if recFound && existing.FabricTxID != "" {
				if ef, efErr := repository.DefaultMedicalRepository.FindFilesByRecordID(existing.ID); efErr == nil && len(ef) > 0 && ef[0].IPFSCID != "" {
					existing.Files = ef
					if _, decFH, decErr := DefaultMedicalService.DecryptFileAndComputeHashVerified(existing, &ef[0], true); decErr == nil && decFH == expectedFileHash {
						if chainData, ok := blockchain.DefaultService.QueryAsset(seed.RecordNo); ok && chainData != nil {
							chainCH := chainStringField(chainData, "clinical_hash")
							existingV2 := ComputeRecordHashV2(existing)
							existingV1 := ComputeRecordHashV1(existing)
							if (chainCH == existingV2) || (chainCH == expectedClinicalHashV1 && existingV1 == expectedClinicalHashV1) {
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

			seedFileName := fmt.Sprintf("规范诊疗记录_%s.pdf", seed.RecordNo)
			seedFilePreview := model.MedicalFile{
				FileName: seedFileName,
				FileType: "pdf",
				IPFSCID:  cid,
				FileHash: fileHash,
			}
			clinicalHash := ComputeRecordHashV2WithFiles(&seedModel, fileHash, []model.MedicalFile{seedFilePreview})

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
				"create_time":    seedNow.Format(time.RFC3339),
			})
			// 若真实 Fabric 或 MockLedger 上链失败（含“已存在”或任意瞬态网络抖动），绝不用未上链的新随机 CID 覆盖 MySQL 附件，防止链上链下 CID 脑裂
			if commitErr != nil || txID == "" {
				_ = ipfsSvc.Delete(cid)
				if recFound {
					log.Printf("[EnsureBaselineLedgerAnchored] ⚠️ 种子病历 %s 上链跳过/失败，保留既有链上锚点与附件绑定 (TxID=%s, err=%v)", seed.RecordNo, existing.FabricTxID, commitErr)
				} else {
					log.Printf("[EnsureBaselineLedgerAnchored] ⚠️ 种子病历 %s 初始上链失败，已清理临时密文 (err=%v)", seed.RecordNo, commitErr)
				}
				continue
			}

			if !recFound {
				seedSyncStatus := SyncStatusCompleted
				if txID == "" {
					seedSyncStatus = SyncStatusPending
				}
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
					SyncStatus:     seedSyncStatus,
					CreatedAt:      seedNow,
				}
				if txErr := repository.Transaction(func(tx *repository.TxRunner) error {
					if err := tx.Create(&record); err != nil {
						return fmt.Errorf("创建种子病历失败: %w", err)
					}
					fileRec := model.MedicalFile{
						RecordID:     record.ID,
						FileName:     seedFileName,
						FileType:     "pdf",
						FileSize:     uint64(len(fileData)),
						IPFSCID:      cid,
						EncryptedDEK: encDEK,
						IVNonce:      ivNonce,
						FileHash:     fileHash,
						CreatedAt:    seedNow,
					}
					if err := tx.Create(&fileRec); err != nil {
						return fmt.Errorf("创建种子病历附件失败: %w", err)
					}
					return nil
				}); txErr != nil {
					log.Printf("[EnsureBaselineLedgerAnchored] ⚠️ 种子病历 %s 事务落库失败: %v", seed.RecordNo, txErr)
					continue
				}
			} else {
				if uErr := repository.DefaultMedicalRepository.UpdateMedicalRecordFields(existing.ID, map[string]interface{}{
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
				}); uErr != nil {
					log.Printf("[EnsureBaselineLedgerAnchored] ⚠️ 更新种子病历 %s 失败: %v", seed.RecordNo, uErr)
					continue
				}
				if fErr := repository.DefaultMedicalRepository.UpsertRecordFile(existing.ID, seedFileName, "pdf", uint64(len(fileData)), cid, encDEK, ivNonce, fileHash); fErr != nil {
					log.Printf("[EnsureBaselineLedgerAnchored] ⚠️ 更新种子病历附件 %s 失败: %v", seed.RecordNo, fErr)
					continue
				}
			}
			log.Printf("[EnsureBaselineLedgerAnchored] ✅ 种子病历 %s 已真实加密注入 IPFS 并锚定账本: TxID=%s, Height=%d", seed.RecordNo, txID, height)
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
		if rec.IntegrityStatus == "TAMPERED" {
			continue
		}
		// 严禁对数据库已记录 FabricTxID（但链上缺失——属篡改/丢账本证据）的非种子病历自动重锚洗白
		if rec.FabricTxID != "" {
			continue
		}
		fileHash := ""
		cid := ""
		if primary := SelectPrimaryMedicalFile(&rec); primary != nil {
			fileHash = primary.FileHash
			cid = primary.IPFSCID
		}
		// SUP-08: 无论 SyncStatus 为何值，禁止启动兜底将无附件/空 CID 记录永久上链锁死
		if cid == "" || len(rec.Files) == 0 {
			continue
		}
		clinicalHash := ComputeRecordHash(&rec)

		_, exists := blockchain.DefaultService.QueryAsset(rec.RecordNo)
		if !exists {
			txID, height, err := blockchain.DefaultService.CommitAsset("MEDICAL_RECORD", rec.RecordNo, map[string]interface{}{
				"record_no":      rec.RecordNo,
				"patient_id":     rec.PatientID,
				"doctor_id":      rec.DoctorID,
				"hospital_id":    rec.HospitalID,
				"encounter_type": rec.EncounterType,
				"cid":            cid,
				"file_hash":      fileHash,
				"clinical_hash":  clinicalHash,
				"data_type":      rec.DataType,
				"create_time":    rec.CreatedAt.UTC().Truncate(time.Second).Format(time.RFC3339),
			})
			if err == nil {
				_ = repository.DefaultMedicalRepository.UpdateMedicalRecordFields(rec.ID, map[string]interface{}{
					"fabric_tx_id": txID,
					"block_height": height,
					"sync_status":  SyncStatusCompleted,
					"sync_error":   "",
				})
			}
		}
	}
}
