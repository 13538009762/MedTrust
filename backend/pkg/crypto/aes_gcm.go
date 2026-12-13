package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

// DefaultMasterSecret 仅作为最后兜底：优先读取 MEDTRUST_CRYPTO_MASTER_KEY / AES_MASTER_KEY 环境变量。
// 生产与 Fabric 模式下 ValidateCryptoConfig 已保证主密钥已显式配置，此常量不会生效。
const DefaultMasterSecret = "MedTrust_System_Master_Key_AES256_GCM_2026"

// ValidateCryptoConfig 启动期加密配置校验 (WP-09)：
// - production 或 fabric 模式下未配置 MEDTRUST_CRYPTO_MASTER_KEY / AESMasterKey 时 fail-fast；
// - dev/test 模式下仅通过 sync.Once 输出一次显著 [SECURITY WARNING] 日志。
// 返回 error 供调用方在 boot 阶段 log.Fatal。
func ValidateCryptoConfig(envMode string, fabricMode bool, aesMasterKeyConfigured bool) error {
	dangerous := !aesMasterKeyConfigured
	if envMode == "production" || fabricMode {
		if dangerous {
			return errors.New("[CRYPTO BOOT VALIDATION] 生产/Fabric 联盟链模式下必须配置 MEDTRUST_CRYPTO_MASTER_KEY (32 字节或 base64: 前缀 32 字节编码)，禁止回退到内置默认主密钥")
		}
		return nil
	}
	if dangerous {
		warnCryptoOnce.Do(func() {
			fmt.Println("[SECURITY WARNING] 未配置 AES 主密钥 (MEDTRUST_CRYPTO_MASTER_KEY)，当前 dev/test 模式回退到默认主密钥，严禁用于生产环境！")
		})
	}
	return nil
}

var warnCryptoOnce sync.Once

// ComputeSHA256 计算输入字节流的 SHA-256 十六进制摘要
func ComputeSHA256(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// CalculateSHA256 向后兼容别名函数
func CalculateSHA256(data []byte) string {
	return ComputeSHA256(data)
}

var warnDeriveOnce sync.Once

// resolveMasterSecret 解析旧派生加密使用的 masterSecret：
// 显式入参 > MEDTRUST_CRYPTO_MASTER_KEY / AES_MASTER_KEY 环境变量 > 内置兜底常量。
func resolveMasterSecret(masterSecret string) string {
	if s := strings.TrimSpace(masterSecret); s != "" {
		return s
	}
	for _, env := range []string{"MEDTRUST_CRYPTO_MASTER_KEY", "AES_MASTER_KEY"} {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			return v
		}
	}
	warnDeriveOnce.Do(func() {
		fmt.Println("[SECURITY WARNING] 未配置主密钥 (MEDTRUST_CRYPTO_MASTER_KEY/AES_MASTER_KEY)，旧版 DeriveRecordKey 回退到内置常量，严禁用于生产环境！")
	})
	return DefaultMasterSecret
}

// DeriveRecordKey 基于主密钥与病历唯一编号派生 256 位对称加密密钥 (HKDF/HMAC-SHA256 机制)
func DeriveRecordKey(masterSecret, recordNo string) []byte {
	mac := hmac.New(sha256.New, []byte(resolveMasterSecret(masterSecret)))
	mac.Write([]byte("MedTrust:RecordKey:" + recordNo))
	return mac.Sum(nil)
}

func GenerateRandomKey() ([]byte, error) {
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	return key, nil
}

func GenerateRandomIV() ([]byte, error) {
	iv := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return nil, err
	}
	return iv, nil
}

// EncryptAES256GCM 执行底层 AES-256-GCM 对称加密计算并生成 16 字节认证标签
func EncryptAES256GCM(key, iv, plainData, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(iv) != aesGCM.NonceSize() {
		return nil, fmt.Errorf("invalid GCM nonce length: got %d, want %d", len(iv), aesGCM.NonceSize())
	}
	ciphertext := aesGCM.Seal(nil, iv, plainData, aad)
	return ciphertext, nil
}

// DecryptAES256GCM 执行底层 AES-256-GCM 解密并在内存中强制校验 AAD 与认证标签 Tag
func DecryptAES256GCM(key, iv, ciphertext, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(iv) != aesGCM.NonceSize() {
		return nil, fmt.Errorf("invalid GCM nonce length: got %d, want %d", len(iv), aesGCM.NonceSize())
	}
	plaintext, err := aesGCM.Open(nil, iv, ciphertext, aad)
	if err != nil {
		return nil, fmt.Errorf("AES-GCM decryption failed / tag mismatch: %w", err)
	}
	return plaintext, nil
}

// EncryptRecordFile 高阶流式加密：计算明文 SHA-256 指纹，派生密钥，执行 AAD 绑定加密并输出 [12-byte IV][密文+Tag] 密文包
//
// Deprecated: WP-09 起所有新写入路径统一使用 EncryptMedicalFile 信封加密 (随机 DEK + MasterKey 封装 + AAD 绑定)。
// 本函数仅保留用于历史遗留读取兼容，新代码请勿调用。
func EncryptRecordFile(plainData []byte, patientID uint64, recordNo string) (pack []byte, fileHash string, err error) {
	fileHash = CalculateSHA256(plainData)
	key := DeriveRecordKey("", recordNo)
	iv, err := GenerateRandomIV()
	if err != nil {
		return nil, "", fmt.Errorf("生成 IV 失败: %w", err)
	}

	aad := []byte(fmt.Sprintf("%d:%s", patientID, recordNo))
	ciphertext, err := EncryptAES256GCM(key, iv, plainData, aad)
	if err != nil {
		return nil, "", fmt.Errorf("AES-256-GCM 加密失败: %w", err)
	}

	pack = append(iv, ciphertext...)
	return pack, fileHash, nil
}

// DecryptRecordFile 高阶内存流式解密：从密文包解析 IV，重新派生密钥并基于 AAD 校验解密，全程内存运算零磁盘落地
func DecryptRecordFile(ciphertextPack []byte, patientID uint64, recordNo string) ([]byte, error) {
	return DecryptRecordFileWithSecret(ciphertextPack, patientID, recordNo, "")
}

// DecryptRecordFileWithSecret 使用指定主密钥材料执行旧派生流式解密，供非生产环境向下兼容历史存量密文。
func DecryptRecordFileWithSecret(ciphertextPack []byte, patientID uint64, recordNo, masterSecret string) ([]byte, error) {
	if len(ciphertextPack) < 12+16 {
		return nil, fmt.Errorf("密文数据包长度不足 (需至少包含 12 字节 IV 与 16 字节 GCM Tag)")
	}

	iv := ciphertextPack[:12]
	ciphertext := ciphertextPack[12:]
	key := DeriveRecordKey(masterSecret, recordNo)
	aad := []byte(fmt.Sprintf("%d:%s", patientID, recordNo))

	return DecryptAES256GCM(key, iv, ciphertext, aad)
}

// ErrKEKMismatch 表示信封 DEK 标注的主密钥标识 (kek_id) 与当前配置的任何主密钥均不匹配
// （通常发生在主密钥轮转期间尚未配置 AES_PREVIOUS_MASTER_KEY 或未执行 rekey，而非密文被篡改）。
var ErrKEKMismatch = errors.New("envelope KEK mismatch")

// ComputeKEKID 基于域分离 SHA-256 计算 32 字节主密钥的 8 位十六进制稳定标识（不泄露密钥明文）
func ComputeKEKID(masterKey []byte) string {
	h := sha256.New()
	h.Write([]byte("MedTrust:KEKID:v2:"))
	h.Write(masterKey)
	sum := h.Sum(nil)
	return hex.EncodeToString(sum[:4])
}

// ExtractDEKKeyID 解析 v2:<kek_id>:<base64> 格式的加密 DEK，返回 kek_id 及是否为 v2 格式
func ExtractDEKKeyID(encryptedDEK string) (string, bool) {
	if !strings.HasPrefix(encryptedDEK, "v2:") {
		return "", false
	}
	parts := strings.SplitN(encryptedDEK, ":", 3)
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		return "", false
	}
	return parts[1], true
}

// BuildAAD 构造绑定患者ID与病历编号的附加认证数据 (防密文替换重放攻击)
func BuildAAD(patientID uint64, recordNo string) []byte {
	return []byte(fmt.Sprintf("patient:%d|record:%s", patientID, recordNo))
}

func sealDEKWithAAD(dek, aad, masterKey []byte) (string, error) {
	if len(masterKey) != 32 {
		return "", errors.New("masterKey must be 32 bytes for AES-256")
	}
	masterBlock, err := aes.NewCipher(masterKey)
	if err != nil {
		return "", err
	}
	masterGCM, err := cipher.NewGCM(masterBlock)
	if err != nil {
		return "", err
	}
	dekNonce := make([]byte, 12)
	if _, err = io.ReadFull(rand.Reader, dekNonce); err != nil {
		return "", err
	}
	sealedDEK := masterGCM.Seal(dekNonce, dekNonce, dek, aad) // 前12字节存dekNonce，绑定患者/病历AAD防跨病历DEK替换
	return fmt.Sprintf("v2:%s:%s", ComputeKEKID(masterKey), base64.StdEncoding.EncodeToString(sealedDEK)), nil
}

func unsealDEKWithKeys(encryptedDEK string, aad []byte, masterKey, previousMasterKey []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("masterKey must be 32 bytes for AES-256")
	}

	if strings.HasPrefix(encryptedDEK, "v2:") {
		parts := strings.SplitN(encryptedDEK, ":", 3)
		if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
			return nil, errors.New("invalid v2 encrypted DEK format")
		}
		kekID := parts[1]
		sealedDEK, err := base64.StdEncoding.DecodeString(parts[2])
		if err != nil || len(sealedDEK) < 12+16 {
			return nil, errors.New("invalid v2 encrypted DEK payload")
		}

		var selectedKey []byte
		primaryID := ComputeKEKID(masterKey)
		if kekID == primaryID {
			selectedKey = masterKey
		} else if len(previousMasterKey) == 32 && kekID == ComputeKEKID(previousMasterKey) {
			selectedKey = previousMasterKey
		} else {
			return nil, fmt.Errorf("%w: encrypted DEK requires kek_id=%s, active kek_id=%s", ErrKEKMismatch, kekID, primaryID)
		}

		masterBlock, err := aes.NewCipher(selectedKey)
		if err != nil {
			return nil, err
		}
		masterGCM, err := cipher.NewGCM(masterBlock)
		if err != nil {
			return nil, err
		}
		dek, err := masterGCM.Open(nil, sealedDEK[:12], sealedDEK[12:], aad)
		if err != nil {
			return nil, fmt.Errorf("failed to unseal v2 DEK (possible cross-record swap or AAD mismatch): %w", err)
		}
		return dek, nil
	}

	// 向下兼容历史 v1 信封 DEK（裸 Base64，无 v2: 前缀，nil AAD），并支持双密钥平滑回退
	sealedDEK, err := base64.StdEncoding.DecodeString(encryptedDEK)
	if err != nil || len(sealedDEK) < 12+16 {
		return nil, errors.New("invalid encrypted DEK")
	}
	tryKeys := [][]byte{masterKey}
	if len(previousMasterKey) == 32 {
		tryKeys = append(tryKeys, previousMasterKey)
	}
	var lastErr error
	for _, k := range tryKeys {
		masterBlock, bErr := aes.NewCipher(k)
		if bErr != nil {
			lastErr = bErr
			continue
		}
		masterGCM, gErr := cipher.NewGCM(masterBlock)
		if gErr != nil {
			lastErr = gErr
			continue
		}
		dek, oErr := masterGCM.Open(nil, sealedDEK[:12], sealedDEK[12:], nil)
		if oErr == nil {
			return dek, nil
		}
		lastErr = oErr
	}
	return nil, fmt.Errorf("failed to unseal DEK: %w", lastErr)
}

// EncryptMedicalFile 生成随机 256-bit DEK 与 96-bit IV，执行带 AAD 的 AES-256-GCM 信封加密模式 (v2:<kek_id>:<base64> 绑定 DEK AAD)
func EncryptMedicalFile(plainData []byte, patientID uint64, recordNo string, masterKey []byte) (cipherData []byte, encryptedDEK string, ivBase64 string, fileHash string, err error) {
	if len(masterKey) != 32 {
		return nil, "", "", "", errors.New("masterKey must be 32 bytes for AES-256")
	}
	// 1. 计算原始明文 SHA-256
	fileHash = ComputeSHA256(plainData)

	// 2. 生成 32 字节随机 DEK 与 12 字节随机 Nonce (IV)，返回前强制清零内存中的明文 DEK
	dek := make([]byte, 32)
	defer clear(dek)
	if _, err = io.ReadFull(rand.Reader, dek); err != nil {
		return
	}
	iv := make([]byte, 12)
	if _, err = io.ReadFull(rand.Reader, iv); err != nil {
		return
	}

	// 3. 使用 DEK + IV + AAD 加密明文病历
	block, err := aes.NewCipher(dek)
	if err != nil {
		return
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return
	}
	aad := BuildAAD(patientID, recordNo)
	cipherData = aesGCM.Seal(nil, iv, plainData, aad)

	// 4. 使用 MasterKey + 同源 AAD 封装保护 DEK (v2:<kek_id>:<base64>)
	encryptedDEK, err = sealDEKWithAAD(dek, aad, masterKey)
	if err != nil {
		return nil, "", "", "", err
	}

	ivBase64 = base64.StdEncoding.EncodeToString(iv)
	return cipherData, encryptedDEK, ivBase64, fileHash, nil
}

// DecryptMedicalFile 解封 DEK 并校验 AAD 与 AuthTag，还原病历明文
func DecryptMedicalFile(cipherData []byte, encryptedDEK string, ivBase64 string, patientID uint64, recordNo string, masterKey []byte) ([]byte, error) {
	return DecryptMedicalFileWithKeys(cipherData, encryptedDEK, ivBase64, patientID, recordNo, masterKey, nil)
}

// DecryptMedicalFileWithKeys 支持双主密钥平滑轮转窗口（主密钥优先，必要时回退 previousMasterKey）并校验 DEK/密文双层 AAD
func DecryptMedicalFileWithKeys(cipherData []byte, encryptedDEK string, ivBase64 string, patientID uint64, recordNo string, masterKey []byte, previousMasterKey []byte) ([]byte, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("masterKey must be 32 bytes for AES-256")
	}
	iv, err := base64.StdEncoding.DecodeString(ivBase64)
	if err != nil {
		return nil, errors.New("invalid IV nonce")
	}

	aad := BuildAAD(patientID, recordNo)

	// 1. 解封 DEK（v2 强校验 kek_id 与 BuildAAD；v1 兼容历史存量密文），离开作用域后立即清零明文 DEK
	dek, err := unsealDEKWithKeys(encryptedDEK, aad, masterKey, previousMasterKey)
	if err != nil {
		return nil, err
	}
	defer clear(dek)

	// 2. 使用 DEK + IV + AAD 解密密文并验证 GCM AuthTag
	block, err := aes.NewCipher(dek)
	if err != nil {
		return nil, err
	}
	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(iv) != aesGCM.NonceSize() {
		return nil, fmt.Errorf("invalid IV nonce length: got %d, want %d", len(iv), aesGCM.NonceSize())
	}
	plainData, err := aesGCM.Open(nil, iv, cipherData, aad)
	if err != nil {
		return nil, errors.New("ciphertext authentication failed (possible tampering or AAD mismatch)")
	}
	return plainData, nil
}

// VerifyDEKWithAAD 校验给定加密 DEK 能否使用指定主密钥与病历 AAD 正确解封（用于 rekey 落库前自检与幂等校验）
func VerifyDEKWithAAD(encryptedDEK string, patientID uint64, recordNo string, masterKey []byte) error {
	dek, err := unsealDEKWithKeys(encryptedDEK, BuildAAD(patientID, recordNo), masterKey, nil)
	if err != nil {
		return err
	}
	defer clear(dek)
	if len(dek) != 32 {
		return fmt.Errorf("unsealed DEK length invalid: %d", len(dek))
	}
	return nil
}

// RewrapDEKWithAAD 使用新主密钥将历史 v1 或旧 v2 DEK 重封装为绑定 BuildAAD(patientID, recordNo) 的 v2:<kek_id>:<base64> 信封
func RewrapDEKWithAAD(oldEncryptedDEK string, patientID uint64, recordNo string, oldMasterKey, newMasterKey []byte) (string, error) {
	if len(oldMasterKey) != 32 || len(newMasterKey) != 32 {
		return "", errors.New("master keys must be exactly 32 bytes for AES-256")
	}
	aad := BuildAAD(patientID, recordNo)
	dek, err := unsealDEKWithKeys(oldEncryptedDEK, aad, oldMasterKey, nil)
	if err != nil {
		return "", fmt.Errorf("failed to unseal DEK with old master key: %w", err)
	}
	defer clear(dek)

	return sealDEKWithAAD(dek, aad, newMasterKey)
}

// RewrapDEK 用新主密钥重新封装历史 v1 DEK (信封加密密匙轮转；v2 AAD 信封请改用 RewrapDEKWithAAD)
func RewrapDEK(oldEncryptedDEK string, oldMasterKey, newMasterKey []byte) (string, error) {
	if strings.HasPrefix(oldEncryptedDEK, "v2:") {
		return "", errors.New("v2 AAD-bound DEK requires RewrapDEKWithAAD(oldEncryptedDEK, patientID, recordNo, oldKey, newKey)")
	}
	if len(oldMasterKey) != 32 || len(newMasterKey) != 32 {
		return "", errors.New("master keys must be exactly 32 bytes for AES-256")
	}
	sealedDEK, err := base64.StdEncoding.DecodeString(oldEncryptedDEK)
	if err != nil || len(sealedDEK) < 12+16 {
		return "", errors.New("invalid encrypted DEK: decode failed or length < 28")
	}

	// 1. 使用旧主密钥解开 DEK
	oldBlock, err := aes.NewCipher(oldMasterKey)
	if err != nil {
		return "", fmt.Errorf("init old cipher failed: %w", err)
	}
	oldGCM, err := cipher.NewGCM(oldBlock)
	if err != nil {
		return "", fmt.Errorf("init old gcm failed: %w", err)
	}
	dekNonce := sealedDEK[:12]
	dek, err := oldGCM.Open(nil, dekNonce, sealedDEK[12:], nil)
	if err != nil {
		return "", fmt.Errorf("failed to unseal DEK with old master key: %w", err)
	}
	defer clear(dek)

	// 2. 生成全新 12 字节 Nonce 并用新主密钥重新封装 DEK
	newBlock, err := aes.NewCipher(newMasterKey)
	if err != nil {
		return "", fmt.Errorf("init new cipher failed: %w", err)
	}
	newGCM, err := cipher.NewGCM(newBlock)
	if err != nil {
		return "", fmt.Errorf("init new gcm failed: %w", err)
	}
	newNonce := make([]byte, 12)
	if _, err = io.ReadFull(rand.Reader, newNonce); err != nil {
		return "", fmt.Errorf("generate new nonce failed: %w", err)
	}
	newSealedDEK := newGCM.Seal(newNonce, newNonce, dek, nil)

	return base64.StdEncoding.EncodeToString(newSealedDEK), nil
}
