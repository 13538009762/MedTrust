package captcha

import (
	"strings"
	"testing"
)

const b64urlAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

// alternateTrailingChars 返回 43 字符 RawURLEncoding 签名中与原末字符高 4 位完全相同、
// 仅 2 个未使用尾比特不同的其余 3 个 Base64URL 字符。
func alternateTrailingChars(c byte) []byte {
	idx := strings.IndexByte(b64urlAlphabet, c)
	if idx < 0 {
		return nil
	}
	base := idx &^ 0x03
	var alts []byte
	for i := 0; i < 4; i++ {
		if base+i != idx {
			alts = append(alts, b64urlAlphabet[base+i])
		}
	}
	return alts
}

func TestCaptcha_RejectsBase64URLMalleabilityAndCRLF(t *testing.T) {
	res, answer, err := generateCaptchaWithAnswer()
	if err != nil {
		t.Fatalf("generateCaptchaWithAnswer failed: %v", err)
	}
	parts := strings.Split(res.CaptchaToken, ".")
	if len(parts) != 2 || len(parts[1]) != 43 {
		t.Fatalf("unexpected captcha token format: len(parts)=%d len(sig)=%d", len(parts), len(parts[1]))
	}

	// 1. 修改签名第 43 位字符的 2 个未使用尾比特：必须全部被 Strict Base64URL 拒绝（不得消费或放行）
	sig := parts[1]
	alts := alternateTrailingChars(sig[len(sig)-1])
	if len(alts) != 3 {
		t.Fatalf("expected 3 alternate trailing chars, got %d", len(alts))
	}
	for _, alt := range alts {
		mutated := parts[0] + "." + sig[:len(sig)-1] + string(alt)
		if ok, _ := VerifyCaptcha(mutated, answer); ok {
			t.Fatalf("【严重漏洞】验证码接受了 Base64URL 尾比特篡改签名: %s", mutated)
		}
	}

	// 2. 在签名或载荷中嵌入 \r / \n：必须被拒绝
	for _, mut := range []string{
		parts[0] + "." + sig[:10] + "\n" + sig[10:],
		parts[0] + "." + sig[:10] + "\r\n" + sig[10:],
		parts[0][:10] + "\n" + parts[0][10:] + "." + sig,
	} {
		if ok, _ := VerifyCaptcha(mut, answer); ok {
			t.Fatalf("【严重漏洞】验证码接受了嵌入 CR/LF 的变体令牌")
		}
	}

	// 3. 原合法令牌首次校验必须成功，第二次必须被单次消费拦截
	if ok, msg := VerifyCaptcha(res.CaptchaToken, answer); !ok {
		t.Fatalf("valid original captcha should pass after rejecting malleable variants, got msg=%s", msg)
	}
	if ok, _ := VerifyCaptcha(res.CaptchaToken, answer); ok {
		t.Fatalf("replayed valid captcha must be rejected")
	}
}
