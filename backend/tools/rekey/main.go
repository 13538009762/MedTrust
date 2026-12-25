package main

import (
	"bytes"
	"encoding/base64"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"medtrust-backend/config"
	"medtrust-backend/model"
	"medtrust-backend/pkg/crypto"
)

func parseKey(raw string) ([]byte, error) {
	k := strings.TrimSpace(raw)
	if strings.HasPrefix(k, "base64:") {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(k, "base64:"))
		if err != nil {
			return nil, fmt.Errorf("base64 解码失败: %w", err)
		}
		if len(decoded) != 32 {
			return nil, fmt.Errorf("base64 解码后密钥长度为 %d 字节，必须为 32 字节", len(decoded))
		}
		return decoded, nil
	}
	if len(k) == 32 {
		return []byte(k), nil
	}
	return nil, fmt.Errorf("密钥长度为 %d 字符，必须为 32 字符明文或 'base64:...' 格式", len(k))
}

// RekeyReport 记录事务分页密钥轮转与自检汇总结果
type RekeyReport struct {
	Scanned               int
	Rotated               int
	SkippedAlreadyRotated int
	Failed                int
}

func resolveOldKeysForRekey(oldKeyEnv string, cfg *config.Config, newKey []byte) (primaryOld []byte, fallbackOld []byte, err error) {
	if strings.TrimSpace(oldKeyEnv) != "" {
		k, parseErr := parseKey(oldKeyEnv)
		if parseErr != nil {
			return nil, nil, fmt.Errorf("解析环境变量 REKEY_OLD_KEY 失败: %w", parseErr)
		}
		return k, nil, nil
	}
	if cfg == nil {
		return nil, nil, fmt.Errorf("config is nil")
	}
	master := cfg.GetAESMasterKey()
	prev := cfg.GetAESPreviousMasterKey()
	if len(master) == 32 && !bytes.Equal(master, newKey) {
		primaryOld = master
		if len(prev) == 32 && !bytes.Equal(prev, master) && !bytes.Equal(prev, newKey) {
			fallbackOld = prev
		}
		return primaryOld, fallbackOld, nil
	}
	if len(prev) == 32 && !bytes.Equal(prev, newKey) {
		return prev, nil, nil
	}
	return nil, nil, fmt.Errorf("无法解析有效的 32 字节旧主密钥，请设置 REKEY_OLD_KEY 环境变量")
}

// rekeyDatabase 按主键游标分页、按批次事务原子重包装 DEK（绑定 BuildAAD(patientID, recordNo)）并立即执行解密校验。
// scopeFileIDs 为空时全库扫描，非空时仅处理指定 file IDs（便于集成测试与精准补跑）。
func rekeyDatabase(db *gorm.DB, oldKey, newKey []byte, batchSize int, dryRun bool, scopeFileIDs []uint64) (RekeyReport, error) {
	return rekeyDatabaseWithFallback(db, oldKey, nil, newKey, batchSize, dryRun, scopeFileIDs)
}

func rekeyDatabaseWithFallback(db *gorm.DB, oldKey, fallbackOldKey, newKey []byte, batchSize int, dryRun bool, scopeFileIDs []uint64) (RekeyReport, error) {
	var report RekeyReport
	if db == nil {
		return report, fmt.Errorf("database connection is nil")
	}
	if len(oldKey) != 32 || len(newKey) != 32 {
		return report, fmt.Errorf("oldKey and newKey must be 32 bytes")
	}
	if bytes.Equal(oldKey, newKey) {
		return report, fmt.Errorf("oldKey and newKey must be different")
	}
	if batchSize <= 0 {
		batchSize = 100
	}

	newKEKID := crypto.ComputeKEKID(newKey)
	var lastID uint64

	for {
		var files []model.MedicalFile
		q := db.Where("id > ? AND encrypted_dek != ''", lastID)
		if len(scopeFileIDs) > 0 {
			q = q.Where("id IN ?", scopeFileIDs)
		}
		if err := q.Order("id ASC").Limit(batchSize).Find(&files).Error; err != nil {
			return report, fmt.Errorf("分页查询 medical_files 失败 (after id=%d): %w", lastID, err)
		}
		if len(files) == 0 {
			break
		}
		lastID = files[len(files)-1].ID

		// 批量加载关联病历以获取权威 AAD 元数据 (patient_id, record_no)
		recIDSet := make(map[uint64]struct{}, len(files))
		recIDs := make([]uint64, 0, len(files))
		for _, f := range files {
			if f.RecordID > 0 {
				if _, ok := recIDSet[f.RecordID]; !ok {
					recIDSet[f.RecordID] = struct{}{}
					recIDs = append(recIDs, f.RecordID)
				}
			}
		}
		recMap := make(map[uint64]model.MedicalRecord, len(recIDs))
		if len(recIDs) > 0 {
			var recs []model.MedicalRecord
			if err := db.Select("id, patient_id, record_no").Where("id IN ?", recIDs).Find(&recs).Error; err != nil {
				return report, fmt.Errorf("查询关联病历元数据失败: %w", err)
			}
			for _, r := range recs {
				recMap[r.ID] = r
			}
		}

		var batchScanned, batchRotated, batchSkipped, batchFailed int
		processBatch := func(tx *gorm.DB) error {
			batchScanned, batchRotated, batchSkipped, batchFailed = 0, 0, 0, 0
			for _, f := range files {
				batchScanned++
				rec, ok := recMap[f.RecordID]
				if !ok || rec.RecordNo == "" {
					batchFailed++
					return fmt.Errorf("FileID=%d 缺失有效关联病历 (RecordID=%d)，无法构造 DEK AAD", f.ID, f.RecordID)
				}

				// 幂等支持：若已是目标新 KEK 封装，校验可解封后跳过
				if curID, isV2 := crypto.ExtractDEKKeyID(f.EncryptedDEK); isV2 && curID == newKEKID {
					if err := crypto.VerifyDEKWithAAD(f.EncryptedDEK, rec.PatientID, rec.RecordNo, newKey); err != nil {
						batchFailed++
						return fmt.Errorf("FileID=%d 标注已使用新 KEK(%s) 但自检失败: %w", f.ID, newKEKID, err)
					}
					batchSkipped++
					continue
				}

				newDEK, err := crypto.RewrapDEKWithAAD(f.EncryptedDEK, rec.PatientID, rec.RecordNo, oldKey, newKey)
				if err != nil && len(fallbackOldKey) == 32 && !bytes.Equal(fallbackOldKey, oldKey) && !bytes.Equal(fallbackOldKey, newKey) {
					newDEK, err = crypto.RewrapDEKWithAAD(f.EncryptedDEK, rec.PatientID, rec.RecordNo, fallbackOldKey, newKey)
				}
				if err != nil {
					batchFailed++
					return fmt.Errorf("FileID=%d RecordID=%d Name=%s DEK 重包装失败: %w", f.ID, f.RecordID, f.FileName, err)
				}

				// 落库前立即使用新主密钥与同源 AAD 回验，杜绝坏数据写入
				if err := crypto.VerifyDEKWithAAD(newDEK, rec.PatientID, rec.RecordNo, newKey); err != nil {
					batchFailed++
					return fmt.Errorf("FileID=%d 新封装 DEK 自检未通过: %w", f.ID, err)
				}

				if !dryRun {
					res := tx.Model(&model.MedicalFile{}).
						Where("id = ? AND encrypted_dek = ?", f.ID, f.EncryptedDEK).
						Update("encrypted_dek", newDEK)
					if res.Error != nil {
						batchFailed++
						return fmt.Errorf("FileID=%d 更新数据库失败: %w", f.ID, res.Error)
					}
					if res.RowsAffected != 1 {
						batchFailed++
						return fmt.Errorf("FileID=%d 发生并发修改，拒绝覆盖写入", f.ID)
					}
				}
				batchRotated++
			}
			return nil
		}

		var batchErr error
		if dryRun {
			batchErr = processBatch(db)
		} else {
			batchErr = db.Transaction(processBatch)
		}
		if batchErr != nil {
			report.Scanned += batchScanned
			report.Failed += batchFailed
			return report, batchErr
		}
		report.Scanned += batchScanned
		report.Rotated += batchRotated
		report.SkippedAlreadyRotated += batchSkipped
		report.Failed += batchFailed
	}

	return report, nil
}

func main() {
	// 安全红线：严禁通过命令行参数传递明文主密钥（防 ps aux / Shell 历史泄露）
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(arg, "--old-key") || strings.HasPrefix(arg, "-old-key") ||
			strings.HasPrefix(arg, "--new-key") || strings.HasPrefix(arg, "-new-key") {
			log.Fatalf("安全拦截: 禁止通过命令行参数传入主密钥，请改用环境变量 REKEY_OLD_KEY 与 REKEY_NEW_KEY")
		}
	}

	configPath := flag.String("config", "./config/config.yaml", "配置文件路径")
	batchSize := flag.Int("batch-size", 100, "事务分页批大小")
	dryRun := flag.Bool("dry-run", false, "演练模式（仅验证解封、重封装与新密钥回验，不写入数据库）")
	flag.Parse()

	newKeyEnv := strings.TrimSpace(os.Getenv("REKEY_NEW_KEY"))
	if newKeyEnv == "" {
		fmt.Println("安全使用示例 (仅允许通过环境变量传入密钥):")
		fmt.Println("  REKEY_OLD_KEY=\"...\" REKEY_NEW_KEY=\"base64:...\" go run ./tools/rekey/main.go --dry-run")
		fmt.Println("  REKEY_NEW_KEY=\"base64:...\" go run ./tools/rekey/main.go --batch-size 100")
		log.Fatalf("错误: 必须通过环境变量 REKEY_NEW_KEY 指定新 32 字节 AES 主密钥")
	}

	cfg, err := config.LoadConfig(*configPath)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	newKeyBytes, err := parseKey(newKeyEnv)
	if err != nil {
		log.Fatalf("解析环境变量 REKEY_NEW_KEY 失败: %v", err)
	}
	defer clear(newKeyBytes)

	oldKeyBytes, fallbackOldKeyBytes, err := resolveOldKeysForRekey(os.Getenv("REKEY_OLD_KEY"), cfg, newKeyBytes)
	if err != nil {
		log.Fatalf("%v", err)
	}
	defer clear(oldKeyBytes)
	defer clear(fallbackOldKeyBytes)

	if bytes.Equal(oldKeyBytes, newKeyBytes) {
		log.Fatalf("错误: 旧主密钥与 REKEY_NEW_KEY 相同，无需轮转")
	}

	db, err := gorm.Open(mysql.Open(cfg.Database.DSN), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		log.Fatalf("连接数据库失败: %v", err)
	}

	fmt.Printf("====================================================\n")
	fmt.Printf("MedTrust 信封加密主密钥事务分页轮转工具 (Rekey Tool v2)\n")
	fmt.Printf("模式: %s | BatchSize: %d\n", map[bool]string{true: "【DRY-RUN 演练模式 - 不写库】", false: "【LIVE 事务生产更新模式】"}[*dryRun], *batchSize)
	fmt.Printf("旧 KEK ID: %s -> 新 KEK ID: %s\n", crypto.ComputeKEKID(oldKeyBytes), crypto.ComputeKEKID(newKeyBytes))
	fmt.Printf("====================================================\n")

	report, err := rekeyDatabaseWithFallback(db, oldKeyBytes, fallbackOldKeyBytes, newKeyBytes, *batchSize, *dryRun, nil)
	fmt.Printf("\n处理结果: 扫描=%d, 轮转成功=%d, 幂等跳过=%d, 失败=%d\n",
		report.Scanned, report.Rotated, report.SkippedAlreadyRotated, report.Failed)
	if err != nil {
		log.Fatalf("轮转中止（当前批次已回滚）: %v", err)
	}
	if *dryRun {
		fmt.Println("提示: 当前为 dry-run 演练模式，数据库未发生任何变更。确认无误后去掉 --dry-run 执行实际写入。")
	} else {
		fmt.Println("恭喜: 所有 DEK 均已按 v2 AAD 规范重封装并自检通过！请更新 AES_MASTER_KEY 并按需保留 AES_PREVIOUS_MASTER_KEY。")
	}
}
