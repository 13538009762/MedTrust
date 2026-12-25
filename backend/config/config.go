package config

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

type Config struct {
	AppEnv string `yaml:"app_env"` // "demo" (default) or "production"

	Server struct {
		Port           int    `yaml:"port"`
		JWTSecret      string `yaml:"jwt_secret"`
		JWTExpireHours int    `yaml:"jwt_expire_hours"`
	} `yaml:"server"`
	Database struct {
		DSN string `yaml:"dsn"`
	} `yaml:"database"`
	IPFS struct {
		Mode       string `yaml:"mode"` // "live" or "mock"
		APIURL     string `yaml:"api_url"`
		StorageDir string `yaml:"storage_dir"`
	} `yaml:"ipfs"`
	Blockchain struct {
		Mode        string `yaml:"mode"` // "fabric" or "mock"
		ChannelID   string `yaml:"channel_id"`
		ChaincodeID string `yaml:"chaincode_id"`
		LedgerDir   string `yaml:"ledger_dir"`
		Fabric      struct {
			Mode               string `yaml:"mode"`
			Enabled            bool   `yaml:"enabled"`
			PeerEndpoint       string `yaml:"peer_endpoint"`
			GatewayPeer        string `yaml:"gateway_peer"`
			MSPID              string `yaml:"msp_id"`
			TLSCertPath        string `yaml:"tls_cert_path"`
			CertPath           string `yaml:"cert_path"`
			KeyPath            string `yaml:"key_path"`
			SupervisorMSPID    string `yaml:"supervisor_msp_id"`
			SupervisorCertPath string `yaml:"supervisor_cert_path"`
			SupervisorKeyPath  string `yaml:"supervisor_key_path"`
		} `yaml:"fabric"`
	} `yaml:"blockchain"`

	Security struct {
		AESMasterKey         string `yaml:"aes_master_key"`
		AESPreviousMasterKey string `yaml:"aes_previous_master_key"`
		CORSAllowedOrigins   string `yaml:"cors_allowed_origins"`
		TrustedProxies       string `yaml:"trusted_proxies"`
	} `yaml:"security"`

	Risk struct {
		LowThreshold  int `yaml:"low_threshold"`
		HighThreshold int `yaml:"high_threshold"`
	} `yaml:"risk"`

	Redis struct {
		Addr     string `yaml:"addr"`
		Password string `yaml:"password"`
		DB       int    `yaml:"db"`
	} `yaml:"redis"`

	AI struct {
		Enabled         bool    `yaml:"enabled"`
		APIURL          string  `yaml:"api_url"`
		APIKey          string  `yaml:"api_key"`
		Model           string  `yaml:"model"`
		Temperature     float64 `yaml:"temperature"`
		Thinking        string  `yaml:"thinking"`
		ReasoningEffort string  `yaml:"reasoning_effort"`
	} `yaml:"ai"`
}

// IsProduction 判断当前是否处于严格生产模式
func (c *Config) IsProduction() bool {
	return strings.ToLower(strings.TrimSpace(c.AppEnv)) == "production"
}

// IsFabricMode 判断当前是否处于真实 Hyperledger Fabric 联盟链模式（与 InitBlockchainService 解析优先级一致）
func (c *Config) IsFabricMode() bool {
	if mode := strings.ToLower(strings.TrimSpace(c.Blockchain.Mode)); mode != "" {
		return mode == "fabric"
	}
	if mode := strings.ToLower(strings.TrimSpace(c.Blockchain.Fabric.Mode)); mode != "" {
		return mode == "fabric"
	}
	return c.Blockchain.Fabric.Enabled
}

// parseStrictAES32Key 严格解析 32 字节 AES-256 密钥（支持 base64: 前缀解码或恰好 32 字节原始串）
func parseStrictAES32Key(raw string) ([]byte, bool) {
	k := strings.TrimSpace(raw)
	if k == "" {
		return nil, false
	}
	if strings.HasPrefix(k, "base64:") {
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(k, "base64:"))
		if err == nil && len(decoded) == 32 {
			return decoded, true
		}
		return nil, false
	}
	if len(k) == 32 {
		return []byte(k), true
	}
	return nil, false
}

// GetAESPreviousMasterKey 获取平滑轮转窗口期内用于解封存量 DEK 的上一代 32 字节主密钥（未配置或非法时返回 nil）
func (c *Config) GetAESPreviousMasterKey() []byte {
	if b, ok := parseStrictAES32Key(c.Security.AESPreviousMasterKey); ok {
		return b
	}
	return nil
}

var (
	ephemeralKeyOnce sync.Once
	ephemeralKey     []byte
)

// GetAESMasterKey 获取 32-byte AES 主密钥（支持 base64: 前缀编码或 32 字节明文）
//
// 密钥来源优先级：配置/AES_MASTER_KEY 环境变量 > (demo) 进程内一次性随机密钥。
// 生产模式不允许静默回退：Validate() 已 fail-fast；此处再兜一层直接返回 nil 由调用方拒绝。
func (c *Config) GetAESMasterKey() []byte {
	if b, ok := parseStrictAES32Key(c.Security.AESMasterKey); ok {
		return b
	}
	if c.IsProduction() {
		return nil
	}
	k := strings.TrimSpace(c.Security.AESMasterKey)
	// 非 32 字节的显式配置仍按历史行为补齐（demo 容灾），但会打印警告
	if len(k) > 0 {
		log.Printf("[Security WARNING] AES 主密钥长度为 %d 字节，非 32 字节标准长度，已在内存中补齐/截断使用", len(k))
		for len(k) < 32 {
			k += "!"
		}
		return []byte(k[:32])
	}
	// demo 且未配置密钥：生成进程内一次性随机密钥（重启后旧密文不可解）
	ephemeralKeyOnce.Do(func() {
		ephemeralKey = make([]byte, 32)
		if _, err := rand.Read(ephemeralKey); err != nil {
			log.Fatalf("[Security FATAL] 无法生成一次性 AES 主密钥: %v", err)
		}
		log.Println("[Security WARNING (Demo Mode)] 未配置 AES_MASTER_KEY，已生成进程内一次性随机主密钥；重启后既有密文将无法解密，请在 .env 中显式配置")
	})
	return ephemeralKey
}

// Validate 校验启动配置的安全性
func (c *Config) Validate() error {
	isProd := c.IsProduction()
	var errs []string

	// 1. JWT 密钥校验
	jwtSec := strings.TrimSpace(c.Server.JWTSecret)
	if len(jwtSec) < 32 {
		msg := fmt.Sprintf("JWTSecret 长度不足 32 字符 (当前: %d)", len(jwtSec))
		if isProd {
			errs = append(errs, msg)
		} else {
			log.Printf("[Security WARNING (Demo Mode)] %s", msg)
		}
	}
	if isKnownWeakSecret(jwtSec) {
		msg := "JWTSecret 正使用模板默认值或已知弱密钥"
		if isProd {
			errs = append(errs, msg)
		} else {
			log.Printf("[Security WARNING (Demo Mode)] %s", msg)
		}
	}

	// 2. AES 主密钥与平滑轮转旧密钥校验（production 或 fabric 模式下强制 32 字节解码强密钥）
	isStrictCrypto := isProd || c.IsFabricMode()
	rawKey := strings.TrimSpace(c.Security.AESMasterKey)
	keyBytes, validLen := parseStrictAES32Key(rawKey)

	if isStrictCrypto {
		if !validLen {
			errs = append(errs, fmt.Sprintf("生产/Fabric 模式下 AESMasterKey 解码后必须恰好为 32 字节或有效 base64: 32字节编码 (当前输入长度: %d)", len(rawKey)))
		} else if isKnownWeakAESKeyBytes(rawKey, keyBytes) {
			errs = append(errs, "AESMasterKey 正使用模板默认弱密钥或低熵重复字节密钥（含 base64 编码形式）")
		}
	} else {
		if !validLen {
			log.Printf("[Security WARNING (Demo Mode)] AES 主密钥长度为 %d 字节，已在内存中平滑适配为 32 字节", len(rawKey))
		}
		if isKnownWeakAESKeyBytes(rawKey, keyBytes) {
			log.Printf("[Security WARNING (Demo Mode)] AESMasterKey 正使用模板默认弱密钥，生产环境请通过 AES_MASTER_KEY 环境变量注入 32 字节强随机密钥")
		}
	}

	rawPrevKey := strings.TrimSpace(c.Security.AESPreviousMasterKey)
	if rawPrevKey != "" {
		if _, prevOK := parseStrictAES32Key(rawPrevKey); !prevOK {
			msg := fmt.Sprintf("AESPreviousMasterKey 解码后必须恰好为 32 字节或有效 base64: 32字节编码 (当前输入长度: %d)", len(rawPrevKey))
			if isStrictCrypto {
				errs = append(errs, msg)
			} else {
				log.Printf("[Security WARNING (Demo Mode)] %s", msg)
			}
		}
	}

	// 2.5 风控阈值合法性校验（防止配置错误导致风控阈值失效或倒挂）
	if c.Risk.LowThreshold < 0 || c.Risk.HighThreshold < 0 {
		errs = append(errs, fmt.Sprintf("风控阈值不得为负数 (low=%d, high=%d)", c.Risk.LowThreshold, c.Risk.HighThreshold))
	} else if c.Risk.LowThreshold != 0 || c.Risk.HighThreshold != 0 {
		if c.Risk.LowThreshold <= 0 || c.Risk.HighThreshold <= c.Risk.LowThreshold || c.Risk.HighThreshold > 100 {
			msg := fmt.Sprintf("风控阈值配置非法，须满足 0 < low_threshold < high_threshold <= 100 (当前: low=%d, high=%d)", c.Risk.LowThreshold, c.Risk.HighThreshold)
			if isStrictCrypto {
				errs = append(errs, msg)
			} else {
				log.Printf("[Security WARNING (Demo Mode)] %s", msg)
			}
		}
	}

	// 3. 数据库时区参数与生产环境数据库/Redis 敏感配置校验
	dsn := strings.TrimSpace(c.Database.DSN)
	if dsn != "" {
		lowerDSN := strings.ToLower(dsn)
		if !strings.Contains(lowerDSN, "parsetime=true") || !strings.Contains(lowerDSN, "loc=") {
			log.Printf("[Config WARNING] Database DSN 建议显式包含 parseTime=True&loc=Local (或 Asia%%2FShanghai) 以避免跨时区时间偏移")
		}
	}
	if isProd {
		if dsn == "" {
			errs = append(errs, "生产环境必须通过 DB_DSN 显式配置数据库连接串")
		} else if lower := strings.ToLower(dsn); strings.Contains(lower, "root:123456") || strings.Contains(lower, ":@tcp") {
			errs = append(errs, "生产环境数据库 DSN 严禁使用默认 root 口令或空口令")
		}
		if strings.TrimSpace(c.Redis.Addr) != "" && strings.TrimSpace(c.Redis.Password) == "" {
			errs = append(errs, "生产环境启用 Redis 时必须通过 REDIS_PASSWORD 配置非空鉴权口令")
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("配置安全校验未通过 (Security Validation Failed):\n - %s", strings.Join(errs, "\n - "))
	}
	return nil
}

func isKnownWeakSecret(s string) bool {
	weak := []string{
		"medtrust_secure_jwt_secret_key_2026",
		"secret",
		"123456",
		"jwt_secret",
	}
	for _, w := range weak {
		if s == w {
			return true
		}
	}
	return false
}

func isKnownWeakAESKey(s string) bool {
	weak := []string{
		"MedTrustMasterKeyAES256GCM2026!",
		"MedTrust_System_Master_Key_AES256_GCM_2026",
		"12345678901234567890123456789012",
	}
	for _, w := range weak {
		if s == w {
			return true
		}
	}
	return false
}

func isKnownWeakAESKeyBytes(raw string, decoded []byte) bool {
	if isKnownWeakAESKey(raw) {
		return true
	}
	if len(decoded) == 0 {
		return false
	}
	if isKnownWeakAESKey(string(decoded)) {
		return true
	}
	// 低熵检测：32 字节强密钥至少应包含 8 种不同字节值（拒绝全零或单字符重复串）
	distinct := make(map[byte]struct{}, len(decoded))
	for _, b := range decoded {
		distinct[b] = struct{}{}
	}
	return len(distinct) < 8
}

var AppConfig Config

func loadDotEnv() {
	// 测试也需加载 .env：密钥与 DB_DSN 已从 config.yaml 外置，否则 go test 会因缺少 DSN/密钥失败。
	paths := []string{".env", "../.env", "../../.env", "../../../.env"}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				parts := strings.SplitN(line, "=", 2)
				if len(parts) == 2 {
					key := strings.TrimSpace(parts[0])
					val := strings.TrimSpace(parts[1])
					val = strings.Trim(val, `"'`)
					if _, exists := os.LookupEnv(key); !exists {
						_ = os.Setenv(key, val)
					}
				}
			}
			break
		}
	}
}

func LoadConfig(path string) (*Config, error) {
	loadDotEnv()

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(data, &AppConfig); err != nil {
		return nil, err
	}
	if AppConfig.AppEnv == "" {
		AppConfig.AppEnv = "demo"
	}
	if v := os.Getenv("APP_ENV"); v != "" {
		AppConfig.AppEnv = v
	}
	if v := os.Getenv("JWT_SECRET"); v != "" {
		AppConfig.Server.JWTSecret = v
	}
	if v := os.Getenv("DB_DSN"); v != "" {
		AppConfig.Database.DSN = v
	}
	if v := os.Getenv("AES_MASTER_KEY"); v != "" {
		AppConfig.Security.AESMasterKey = v
	}
	if v := os.Getenv("MEDTRUST_CRYPTO_MASTER_KEY"); v != "" {
		AppConfig.Security.AESMasterKey = v
	}
	if v := os.Getenv("AES_PREVIOUS_MASTER_KEY"); v != "" {
		AppConfig.Security.AESPreviousMasterKey = v
	}
	if v := os.Getenv("MEDTRUST_CRYPTO_PREVIOUS_MASTER_KEY"); v != "" {
		AppConfig.Security.AESPreviousMasterKey = v
	}
	if v := os.Getenv("CORS_ALLOWED_ORIGINS"); v != "" {
		AppConfig.Security.CORSAllowedOrigins = v
	}
	if v := os.Getenv("TRUSTED_PROXIES"); v != "" {
		AppConfig.Security.TrustedProxies = v
	}
	if v := strings.TrimSpace(os.Getenv("AI_API_KEY")); v != "" {
		AppConfig.AI.APIKey = v
		AppConfig.AI.Enabled = true
	} else if v := strings.TrimSpace(os.Getenv("DEEPSEEK_API_KEY")); v != "" {
		AppConfig.AI.APIKey = v
		AppConfig.AI.Enabled = true
	}
	if v := strings.TrimSpace(os.Getenv("AI_API_URL")); v != "" {
		AppConfig.AI.APIURL = v
	}
	if v := strings.TrimSpace(os.Getenv("AI_MODEL")); v != "" {
		AppConfig.AI.Model = v
	}
	if v := strings.TrimSpace(os.Getenv("AI_THINKING")); v != "" {
		AppConfig.AI.Thinking = v
	}
	if v := strings.TrimSpace(os.Getenv("AI_REASONING_EFFORT")); v != "" {
		AppConfig.AI.ReasoningEffort = v
	}
	if v := os.Getenv("REDIS_ADDR"); v != "" {
		AppConfig.Redis.Addr = v
	}
	if v := os.Getenv("REDIS_PASSWORD"); v != "" {
		AppConfig.Redis.Password = v
	}
	if v := os.Getenv("FABRIC_PEER_ENDPOINT"); v != "" {
		AppConfig.Blockchain.Fabric.PeerEndpoint = v
	}
	if v := os.Getenv("FABRIC_SUPERVISOR_MSP_ID"); v != "" {
		AppConfig.Blockchain.Fabric.SupervisorMSPID = v
	}
	if v := os.Getenv("FABRIC_SUPERVISOR_CERT_PATH"); v != "" {
		AppConfig.Blockchain.Fabric.SupervisorCertPath = v
	}
	if v := os.Getenv("FABRIC_SUPERVISOR_KEY_PATH"); v != "" {
		AppConfig.Blockchain.Fabric.SupervisorKeyPath = v
	}
	if v := os.Getenv("IPFS_API_URL"); v != "" {
		AppConfig.IPFS.APIURL = v
	}
	if v := os.Getenv("BLOCKCHAIN_MODE"); v != "" {
		AppConfig.Blockchain.Mode = v
	}
	return &AppConfig, nil
}
