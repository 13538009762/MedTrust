package config

import (
	"testing"
)

func TestConfigValidate_DemoMode(t *testing.T) {
	cfg := &Config{
		AppEnv: "demo",
	}
	cfg.Server.JWTSecret = "medtrust_secure_jwt_secret_key_2026"
	cfg.Security.AESMasterKey = "MedTrustMasterKeyAES256GCM2026!"
	cfg.Database.DSN = "root:123456@tcp(127.0.0.1:3306)/medtrust"

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Demo 模式下即使有弱密钥警告，也不应阻止启动: %v", err)
	}
}

func TestConfigValidate_ProductionMode_RejectsWeakSecrets(t *testing.T) {
	cfg := &Config{
		AppEnv: "production",
	}
	cfg.Server.JWTSecret = "medtrust_secure_jwt_secret_key_2026" // weak
	cfg.Security.AESMasterKey = "MedTrustMasterKeyAES256GCM2026!"   // weak
	cfg.Database.DSN = "root:123456@tcp(127.0.0.1:3306)/medtrust" // weak dsn

	err := cfg.Validate()
	if err == nil {
		t.Fatalf("生产模式下应拒绝弱密钥与默认口令，但 Validate() 未报错")
	}
}

func TestConfigValidate_ProductionMode_AcceptsStrongSecrets(t *testing.T) {
	cfg := &Config{
		AppEnv: "production",
	}
	cfg.Server.JWTSecret = "c3VwZXJfc2VjdXJlX2p3dF9zZWNyZXRfa2V5XzIwMjZfcHJvZA==" // strong 44 chars
	cfg.Security.AESMasterKey = "k7R9vX2mL4pQ8sY1wZ3bN5cE7tH9uI0j"                 // strong 32 chars
	cfg.Database.DSN = "medtrust_app:StrongP@ssw0rd2026!@tcp(10.0.0.5:3306)/medtrust_prod"

	if err := cfg.Validate(); err != nil {
		t.Fatalf("强配置在生产模式下应验证通过，但报错: %v", err)
	}
}

// 生产模式下密钥为空（已从 config.yaml 外置）必须 fail-fast，不得静默回退。
func TestConfigValidate_ProductionMode_RejectsEmptySecrets(t *testing.T) {
	cfg := &Config{AppEnv: "production"}
	cfg.Server.JWTSecret = ""
	cfg.Security.AESMasterKey = ""
	cfg.Database.DSN = ""

	err := cfg.Validate()
	if err == nil {
		t.Fatalf("生产模式下密钥与 DSN 全空时应拒绝启动")
	}
}

// demo 模式下未配置主密钥时，GetAESMasterKey 返回进程内一次性随机 32 字节密钥，
// 且不得再回退到硬编码的 "MedTrustMasterKeyAES256GCM2026!"。
func TestGetAESMasterKey_DemoGeneratesEphemeralKey(t *testing.T) {
	cfg := &Config{AppEnv: "demo"}
	cfg.Security.AESMasterKey = ""

	k1 := cfg.GetAESMasterKey()
	if len(k1) != 32 {
		t.Fatalf("一次性 demo 主密钥长度应为 32 字节，实际: %d", len(k1))
	}
	if string(k1) == "MedTrustMasterKeyAES256GCM2026!" {
		t.Fatalf("demo 模式下不得回退到硬编码模板弱密钥")
	}
	// 同一进程内应保持稳定（否则已加密的密文当次请求内都无法解开）
	if k2 := cfg.GetAESMasterKey(); string(k2) != string(k1) {
		t.Fatalf("同进程内一次性主密钥应保持一致")
	}
}

// 生产模式未配置主密钥时 GetAESMasterKey 返回 nil，由调用方/启动校验拒绝。
func TestGetAESMasterKey_ProductionWithoutKeyReturnsNil(t *testing.T) {
	cfg := &Config{AppEnv: "production"}
	cfg.Security.AESMasterKey = ""

	if k := cfg.GetAESMasterKey(); k != nil {
		t.Fatalf("生产模式未配置主密钥时应返回 nil，实际长度: %d", len(k))
	}
}

// 生产模式配置了非 32 字节或非法 base64: 主密钥时，GetAESMasterKey 必须返回 nil，不得用 "!" 补齐/截断。
func TestGetAESMasterKey_ProductionRejectsInvalidNonEmptyKey(t *testing.T) {
	for _, raw := range []string{"short", "base64:not-valid-base64!!!"} {
		cfg := &Config{AppEnv: "production"}
		cfg.Security.AESMasterKey = raw
		if k := cfg.GetAESMasterKey(); k != nil {
			t.Fatalf("生产模式非法主密钥 %q 应返回 nil，实际长度: %d", raw, len(k))
		}
	}
}

func TestConfigValidate_FabricMode_EnforcesStrongDecodedKeyAndThresholds(t *testing.T) {
	// 1. fabric 模式下即使 app_env=demo，也必须校验强 32 字节主密钥（包括拦截 base64 编码的弱密钥）
	cfgWeak := &Config{AppEnv: "demo"}
	cfgWeak.Blockchain.Mode = "fabric"
	// base64("MedTrustMasterKeyAES256GCM2026!") -> 弱密钥经过 base64 伪装也必须被拦截
	cfgWeak.Security.AESMasterKey = "base64:TWVkVHJ1c3RNYXN0ZXJLZXlBRVMyNTZHQ00yMDI2IQ=="
	if err := cfgWeak.Validate(); err == nil {
		t.Fatalf("fabric 模式下使用 base64 伪装的已知弱主密钥应被拒绝")
	}

	// 2. 低熵重复字节密钥（全 0x41）应被拒绝
	cfgLowEntropy := &Config{AppEnv: "demo"}
	cfgLowEntropy.Blockchain.Mode = "fabric"
	cfgLowEntropy.Security.AESMasterKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if err := cfgLowEntropy.Validate(); err == nil {
		t.Fatalf("fabric 模式下低熵重复字节主密钥应被拒绝")
	}

	// 3. 错误风险阈值 (Low >= High 或 >100 或负数) 必须拦截
	cfgBadThreshold := &Config{AppEnv: "demo"}
	cfgBadThreshold.Blockchain.Mode = "fabric"
	cfgBadThreshold.Security.AESMasterKey = "k7R9vX2mL4pQ8sY1wZ3bN5cE7tH9uI0j"
	cfgBadThreshold.Risk.LowThreshold = 70
	cfgBadThreshold.Risk.HighThreshold = 60
	if err := cfgBadThreshold.Validate(); err == nil {
		t.Fatalf("LowThreshold >= HighThreshold 应被 Validate() 拦截")
	}

	// 4. 非法 AESPreviousMasterKey 长度应被拦截
	cfgBadPrev := &Config{AppEnv: "production"}
	cfgBadPrev.Server.JWTSecret = "c3VwZXJfc2VjdXJlX2p3dF9zZWNyZXRfa2V5XzIwMjZfcHJvZA=="
	cfgBadPrev.Security.AESMasterKey = "k7R9vX2mL4pQ8sY1wZ3bN5cE7tH9uI0j"
	cfgBadPrev.Security.AESPreviousMasterKey = "too-short-prev-key"
	cfgBadPrev.Database.DSN = "medtrust_app:StrongP@ssw0rd2026!@tcp(10.0.0.5:3306)/medtrust_prod"
	if err := cfgBadPrev.Validate(); err == nil {
		t.Fatalf("非 32 字节的 AESPreviousMasterKey 应被 Validate() 拦截")
	}

	// 5. 合法强主密钥 + 合法旧主密钥 + 合法阈值 -> 通过且可解析 GetAESPreviousMasterKey
	cfgGood := &Config{AppEnv: "demo"}
	cfgGood.Blockchain.Mode = "fabric"
	cfgGood.Security.AESMasterKey = "k7R9vX2mL4pQ8sY1wZ3bN5cE7tH9uI0j"
	cfgGood.Security.AESPreviousMasterKey = "p9M3qT6xR2wV8yC4zB1nH5kJ7dF0gL2s"
	cfgGood.Risk.LowThreshold = 30
	cfgGood.Risk.HighThreshold = 60
	if err := cfgGood.Validate(); err != nil {
		t.Fatalf("合法 fabric 加密配置应校验通过，实际报错: %v", err)
	}
	if prev := cfgGood.GetAESPreviousMasterKey(); string(prev) != "p9M3qT6xR2wV8yC4zB1nH5kJ7dF0gL2s" {
		t.Fatalf("GetAESPreviousMasterKey 返回值异常: %q", string(prev))
	}
}

func TestConfigLoad_DeepSeekDefaultsAndEnvFallback(t *testing.T) {
	saved := AppConfig
	t.Cleanup(func() { AppConfig = saved })

	t.Setenv("AI_API_KEY", "")
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("AI_API_URL", "")
	t.Setenv("AI_MODEL", "")
	t.Setenv("AI_THINKING", "")
	t.Setenv("AI_REASONING_EFFORT", "")

	cfg, err := LoadConfig("config.yaml")
	if err != nil {
		t.Fatalf("LoadConfig(config.yaml) failed: %v", err)
	}
	if cfg.AI.APIURL != "https://api.deepseek.com" {
		t.Fatalf("expected api_url=https://api.deepseek.com, got %q", cfg.AI.APIURL)
	}
	if cfg.AI.Model != "deepseek-flash" {
		t.Fatalf("expected model=deepseek-flash, got %q", cfg.AI.Model)
	}
	if cfg.AI.Thinking != "enabled" {
		t.Fatalf("expected thinking=enabled, got %q", cfg.AI.Thinking)
	}
	if cfg.AI.ReasoningEffort != "high" {
		t.Fatalf("expected reasoning_effort=high, got %q", cfg.AI.ReasoningEffort)
	}
	if cfg.AI.APIKey != "" {
		t.Fatalf("config.yaml must not contain hardcoded api_key, got non-empty key")
	}

	t.Setenv("DEEPSEEK_API_KEY", "sk-test-env")
	cfg, err = LoadConfig("config.yaml")
	if err != nil {
		t.Fatalf("LoadConfig with DEEPSEEK_API_KEY failed: %v", err)
	}
	if cfg.AI.APIKey != "sk-test-env" || !cfg.AI.Enabled {
		t.Fatalf("expected DEEPSEEK_API_KEY fallback to populate api_key and enable AI, got key=%q enabled=%v", cfg.AI.APIKey, cfg.AI.Enabled)
	}
}
