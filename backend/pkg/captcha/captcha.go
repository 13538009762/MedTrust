package captcha

import (
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ReplayStore 分布式验证码单次消费接口（由应用启动装配层注入 Redis 实现，解耦 pkg/captcha 与持久层）
type ReplayStore func(tokenHash string, ttl time.Duration) (usedDistributed bool, acquired bool)

var (
	// 仅在未配置 JWT_SECRET / CAPTCHA_SECRET 时使用的进程级随机兜底密钥（严禁硬编码常量）
	fallbackSecretOnce sync.Once
	fallbackSecret     []byte

	configMu       sync.RWMutex
	secretProvider func() string

	// Set of already-consumed captcha token hashes to prevent replay / brute-force attacks (local fallback)
	usedTokensLock sync.Mutex
	usedTokens     = make(map[string]int64)
	maxUsedTokens  = 10000

	// 分布式防重放钩子：由应用入口通过 Configure / SetReplayStore 注入，测试可直接覆盖
	distributedConsumeNX ReplayStore
)

// Configure 一次性注入验证码 HMAC 密钥提供者与分布式防重放存储。
func Configure(secretFn func() string, store ReplayStore) {
	configMu.Lock()
	secretProvider = secretFn
	distributedConsumeNX = store
	configMu.Unlock()
}

// SetSecretProvider 注入外部密钥解析回调（例如读取应用配置的 JWT_SECRET）。
func SetSecretProvider(fn func() string) {
	configMu.Lock()
	secretProvider = fn
	configMu.Unlock()
}

// SetReplayStore 注入分布式防重放消费存储（例如 Redis SETNX）。
func SetReplayStore(store ReplayStore) {
	configMu.Lock()
	distributedConsumeNX = store
	configMu.Unlock()
}

// resolveCaptchaSecret 动态解析验证码 HMAC 密钥：
// 优先从环境变量 CAPTCHA_SECRET、注入的 secretProvider 或环境变量 JWT_SECRET 派生隔离密钥；未配置时生成进程内一次性 CSPRNG 随机密钥。
func resolveCaptchaSecret() []byte {
	baseSecret := strings.TrimSpace(os.Getenv("CAPTCHA_SECRET"))
	if baseSecret == "" {
		configMu.RLock()
		fn := secretProvider
		configMu.RUnlock()
		if fn != nil {
			baseSecret = strings.TrimSpace(fn())
		}
	}
	if baseSecret == "" {
		baseSecret = strings.TrimSpace(os.Getenv("JWT_SECRET"))
	}
	if baseSecret != "" {
		sum := sha256.Sum256([]byte("MedTrust:CaptchaKey:" + baseSecret))
		return sum[:]
	}
	fallbackSecretOnce.Do(func() {
		fallbackSecret = make([]byte, 32)
		_, _ = crand.Read(fallbackSecret)
	})
	return fallbackSecret
}

func cryptoIntn(max int) int {
	if max <= 1 {
		return 0
	}
	n, err := crand.Int(crand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0
	}
	return int(n.Int64())
}

func cryptoInt63() int64 {
	n, err := crand.Int(crand.Reader, big.NewInt(1<<62))
	if err != nil {
		return time.Now().UnixNano()
	}
	return n.Int64()
}

func computeAnswerMAC(secret []byte, nonce, expiresAt int64, answer string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(fmt.Sprintf("%d:%d:%s", nonce, expiresAt, answer)))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

type CaptchaPayload struct {
	AnswerMAC string `json:"answer_mac"`
	ExpiresAt int64  `json:"exp"`
	Nonce     int64  `json:"nonce"`
}

type CaptchaResult struct {
	CaptchaImg   string `json:"captcha_img"`
	CaptchaToken string `json:"captcha_token"`
}

type glyphPt struct {
	x float64
	y float64
}

// vectorGlyphPolylines 定义 0~9、+、-、=、? 在 10x16 归一化画布上的多段折线轮廓，
// 渲染时再注入微幅随机控制点扰动、旋转与缩放，以纯 <path d="..."/> 矢量路径输出（彻底消除 <text> 明文节点）。
var vectorGlyphPolylines = map[rune][][]glyphPt{
	'0': {
		{{5, 1}, {8.5, 2.5}, {9.5, 8}, {8.5, 13.5}, {5, 15}, {1.5, 13.5}, {0.5, 8}, {1.5, 2.5}, {5, 1}},
	},
	'1': {
		{{2.2, 4}, {5.2, 1}, {5.2, 15}},
		{{2.2, 15}, {8.2, 15}},
	},
	'2': {
		{{1.2, 4.2}, {3, 1.4}, {6.8, 1.2}, {8.8, 3.8}, {8.4, 6.8}, {1.2, 14.8}, {9.0, 14.8}},
	},
	'3': {
		{{1.5, 3.0}, {4.5, 1.0}, {8.2, 2.5}, {8.2, 6.2}, {4.8, 7.8}},
		{{4.8, 7.8}, {8.8, 9.5}, {8.5, 13.6}, {4.8, 15.0}, {1.4, 13.2}},
	},
	'4': {
		{{7.2, 15.0}, {7.2, 1.2}, {1.0, 10.6}, {9.4, 10.6}},
	},
	'5': {
		{{8.6, 1.4}, {2.0, 1.4}, {1.5, 7.2}, {5.4, 6.6}, {8.8, 8.6}, {8.6, 13.4}, {5.0, 15.0}, {1.4, 13.6}},
	},
	'6': {
		{{8.2, 2.4}, {5.2, 1.0}, {1.8, 3.8}, {1.2, 9.8}, {2.2, 14.0}, {5.6, 15.0}, {8.8, 13.0}, {8.6, 9.0}, {5.4, 7.4}, {1.6, 9.2}},
	},
	'7': {
		{{1.2, 1.5}, {9.0, 1.5}, {3.6, 15.0}},
	},
	'8': {
		{{5.0, 7.8}, {2.0, 6.2}, {1.8, 2.8}, {5.0, 1.0}, {8.2, 2.8}, {8.0, 6.2}, {5.0, 7.8}, {1.4, 9.8}, {1.6, 13.6}, {5.0, 15.0}, {8.4, 13.6}, {8.6, 9.8}, {5.0, 7.8}},
	},
	'9': {
		{{8.6, 6.6}, {5.2, 8.2}, {1.8, 6.6}, {1.6, 2.8}, {5.0, 1.0}, {8.4, 2.8}, {8.8, 8.8}, {7.4, 13.8}, {4.4, 15.0}, {1.8, 13.8}},
	},
	'+': {
		{{5.0, 4.0}, {5.0, 12.0}},
		{{1.0, 8.0}, {9.0, 8.0}},
	},
	'-': {
		{{1.2, 8.0}, {8.8, 8.0}},
	},
	'=': {
		{{1.2, 5.8}, {8.8, 5.8}},
		{{1.2, 10.4}, {8.8, 10.4}},
	},
	'?': {
		{{1.8, 4.2}, {3.6, 1.4}, {7.2, 1.4}, {8.8, 3.8}, {8.0, 6.8}, {5.0, 8.8}, {5.0, 11.4}},
		{{5.0, 14.2}, {5.0, 15.2}},
	},
}

func renderVectorGlyphPaths(ch rune, originX, originY float64) string {
	strokes, ok := vectorGlyphPolylines[ch]
	if !ok {
		return ""
	}
	rot := float64(cryptoIntn(27) - 13)            // -13° ~ +13°
	scaleX := 0.90 + float64(cryptoIntn(22))/100.0 // 0.90 ~ 1.11
	scaleY := 0.92 + float64(cryptoIntn(20))/100.0 // 0.92 ~ 1.11
	hue := 142 + cryptoIntn(76)                    // Emerald to teal
	light := 28 + cryptoIntn(12)
	strokeWidth := 1.9 + float64(cryptoIntn(7))/10.0

	var d strings.Builder
	for _, stroke := range strokes {
		for idx, pt := range stroke {
			// 为每个顶点添加细微随机几何扰动，阻止静态路径模板哈希反查
			jx := pt.x + (float64(cryptoIntn(11))-5.0)*0.08
			jy := pt.y + (float64(cryptoIntn(11))-5.0)*0.08
			if idx == 0 {
				d.WriteString(fmt.Sprintf("M%.2f %.2f ", jx, jy))
			} else {
				d.WriteString(fmt.Sprintf("L%.2f %.2f ", jx, jy))
			}
		}
	}

	return fmt.Sprintf(
		`<path d="%s" fill="none" stroke="hsl(%d, 82%%, %d%%)" stroke-width="%.1f" stroke-linecap="round" stroke-linejoin="round" transform="translate(%.1f %.1f) rotate(%.1f 5 8) scale(%.2f %.2f)" />`,
		strings.TrimSpace(d.String()), hue, light, strokeWidth, originX, originY, rot, scaleX, scaleY,
	)
}

// GenerateCaptcha creates a random math problem and renders it as a vector-path SVG image (base64 data URI).
func GenerateCaptcha() (*CaptchaResult, error) {
	res, _, err := generateCaptchaWithAnswer()
	return res, err
}

func generateCaptchaWithAnswer() (*CaptchaResult, string, error) {
	// 运算数 0~9：个位数加减运算（允许生成重复题目/答案；单 token 仍保持一次性消费防重放）
	num1 := cryptoIntn(10)
	num2 := cryptoIntn(10)

	op := "+"
	var answer int
	if cryptoIntn(2) == 0 {
		op = "+"
		answer = num1 + num2
	} else {
		op = "-"
		if num1 < num2 {
			num1, num2 = num2, num1
		}
		answer = num1 - num2
	}

	challenge := fmt.Sprintf("%d %s %d = ?", num1, op, num2)
	answerStr := strconv.Itoa(answer)

	width, height := 148, 40

	// 贝塞尔干扰曲线（同样使用 <path>）
	var noisePaths strings.Builder
	for i := 0; i < 4; i++ {
		x1 := cryptoIntn(width / 3)
		y1 := cryptoIntn(height)
		cx := width/4 + cryptoIntn(width/2)
		cy := cryptoIntn(height)
		x2 := width*2/3 + cryptoIntn(width/3)
		y2 := cryptoIntn(height)
		hue := cryptoIntn(360)
		noisePaths.WriteString(fmt.Sprintf(
			`<path d="M%d %d Q%d %d %d %d" fill="none" stroke="hsl(%d, 65%%, 55%%)" stroke-width="1.2" opacity="0.45" />`,
			x1, y1, cx, cy, x2, y2, hue,
		))
	}

	// 随机干扰噪点
	var noiseDots strings.Builder
	for i := 0; i < 30; i++ {
		cx := cryptoIntn(width)
		cy := cryptoIntn(height)
		radius := 0.8 + float64(cryptoIntn(14))/10.0
		hue := cryptoIntn(360)
		noiseDots.WriteString(fmt.Sprintf(
			`<circle cx="%d" cy="%d" r="%.1f" fill="hsl(%d, 60%%, 60%%)" opacity="0.45" />`,
			cx, cy, radius, hue,
		))
	}

	// 纯矢量路径轮廓渲染每个字符（彻底移除 <text> 标签，阻断 DOM/正则明文提取）
	// 个位数算式固定为 "a op b = ?"（5 个符号 + 4 个空格，总宽约 89px），居中排布于 148px 画布内
	var glyphContent strings.Builder
	cursorX := 28.0
	for _, ch := range challenge {
		if ch == ' ' {
			cursorX += 6.0
			continue
		}
		yJitter := 10.0 + float64(cryptoIntn(7))
		xJitter := cursorX + float64(cryptoIntn(3)-1)
		glyphContent.WriteString(renderVectorGlyphPaths(ch, xJitter, yJitter))
		cursorX += 13.0
	}

	svg := fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 %d %d" xmlns="http://www.w3.org/2000/svg" style="background: #f0fdf4; border: 1px solid #bbf7d0; border-radius: 6px; user-select: none;">%s%s%s</svg>`,
		width, height, width, height, noisePaths.String(), noiseDots.String(), glyphContent.String())

	encodedSVG := base64.StdEncoding.EncodeToString([]byte(svg))
	imgDataURI := "data:image/svg+xml;base64," + encodedSVG

	// Create signed token (5 min expiration); 答案仅以带 Nonce 的 HMAC 摘要封存，绝不回传明文答案
	secret := resolveCaptchaSecret()
	expiresAt := time.Now().Add(5 * time.Minute).Unix()
	nonce := cryptoInt63()
	payload := CaptchaPayload{
		AnswerMAC: computeAnswerMAC(secret, nonce, expiresAt, answerStr),
		ExpiresAt: expiresAt,
		Nonce:     nonce,
	}

	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, "", err
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadBytes)

	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payloadB64))
	sigB64 := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	token := payloadB64 + "." + sigB64

	return &CaptchaResult{
		CaptchaImg:   imgDataURI,
		CaptchaToken: token,
	}, answerStr, nil
}

// VerifyCaptcha validates that the token is authentic, unexpired, matches the answer, and has not been replayed.
func VerifyCaptcha(token string, answer string) (bool, string) {
	answer = strings.TrimSpace(answer)
	token = strings.TrimSpace(token)
	if token == "" || answer == "" {
		return false, "请输入计算验证码"
	}
	if strings.ContainsAny(token, " \t\r\n") {
		return false, "验证码令牌格式非法"
	}

	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return false, "验证码令牌无效"
	}

	payloadB64, sigB64 := parts[0], parts[1]
	secret := resolveCaptchaSecret()

	// 先严格验签（Strict 模式拒绝未用填充位改写及嵌入换行）：杜绝 Base64URL 签名延展性绕过防重放
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payloadB64))
	expectedSig := mac.Sum(nil)

	actualSig, err := base64.RawURLEncoding.Strict().DecodeString(sigB64)
	if err != nil || !hmac.Equal(actualSig, expectedSig) {
		return false, "验证码签名校验失败"
	}

	// Decode payload strictly
	payloadBytes, err := base64.RawURLEncoding.Strict().DecodeString(payloadB64)
	if err != nil {
		return false, "验证码数据损坏"
	}

	var payload CaptchaPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return false, "验证码格式异常"
	}
	if payload.Nonce == 0 {
		return false, "验证码格式异常"
	}

	// Check expiration
	if time.Now().Unix() > payload.ExpiresAt {
		return false, "验证码已过期，请刷新"
	}

	// 原子检查并立即消费规范 Nonce+ExpiresAt（而非原始 token 字符串），彻底阻断签名变体防重放绕过与答案穷举
	canonicalKey := fmt.Sprintf("nonce:%d:%d", payload.Nonce, payload.ExpiresAt)
	if !consumeTokenAtomic(canonicalKey, payload.ExpiresAt) {
		return false, "验证码已被使用，请刷新后重试"
	}

	// Check answer MAC in constant time
	expectedAnswerMAC, err1 := base64.RawURLEncoding.Strict().DecodeString(computeAnswerMAC(secret, payload.Nonce, payload.ExpiresAt, answer))
	actualAnswerMAC, err2 := base64.RawURLEncoding.Strict().DecodeString(payload.AnswerMAC)
	if err1 != nil || err2 != nil || len(actualAnswerMAC) == 0 || !hmac.Equal(actualAnswerMAC, expectedAnswerMAC) {
		return false, "验证码计算错误，请重新输入"
	}

	return true, ""
}

// consumeTokenAtomic 优先通过 Redis SETNX 实现跨实例原子单次消费，Redis 离线时平滑降级至本地互斥表。
func consumeTokenAtomic(token string, expiresAt int64) bool {
	sum := sha256.Sum256([]byte(token))
	tokenHash := hex.EncodeToString(sum[:])

	now := time.Now().Unix()
	ttlSeconds := expiresAt - now + 10
	if ttlSeconds < 30 {
		ttlSeconds = 30
	}
	configMu.RLock()
	consumeNX := distributedConsumeNX
	configMu.RUnlock()
	if consumeNX != nil {
		if usedRedis, acquired := consumeNX(tokenHash, time.Duration(ttlSeconds)*time.Second); usedRedis {
			return acquired
		}
	}

	usedTokensLock.Lock()
	defer usedTokensLock.Unlock()

	if _, used := usedTokens[tokenHash]; used {
		return false
	}

	if len(usedTokens) >= maxUsedTokens {
		for k, exp := range usedTokens {
			if exp < now {
				delete(usedTokens, k)
			}
		}
		if len(usedTokens) >= maxUsedTokens {
			// 按最早过期顺序淘汰 10%，尽量保护较新未过期防重放记录
			type kv struct {
				k   string
				exp int64
			}
			items := make([]kv, 0, len(usedTokens))
			for k, exp := range usedTokens {
				items = append(items, kv{k: k, exp: exp})
			}
			sort.Slice(items, func(i, j int) bool { return items[i].exp < items[j].exp })
			evict := maxUsedTokens / 10
			if evict < 1 {
				evict = 1
			}
			for i := 0; i < evict && i < len(items); i++ {
				delete(usedTokens, items[i].k)
			}
		}
	}
	usedTokens[tokenHash] = expiresAt
	return true
}
