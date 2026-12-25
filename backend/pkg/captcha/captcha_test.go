package captcha_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"medtrust-backend/pkg/captcha"
)

func TestCaptchaConfigureInjection(t *testing.T) {
	defer captcha.Configure(nil, nil)
	captcha.Configure(func() string { return "injected-secret-for-test" }, func(string, time.Duration) (bool, bool) {
		return true, true
	})

	res, err := captcha.GenerateCaptcha()
	if err != nil {
		t.Fatalf("GenerateCaptcha failed: %v", err)
	}
	// Changing secret provider should invalidate verification of previously signed token
	captcha.Configure(func() string { return "different-secret-for-test" }, func(string, time.Duration) (bool, bool) {
		return true, true
	})
	if ok, _ := captcha.VerifyCaptcha(res.CaptchaToken, "1"); ok {
		t.Fatalf("expected verification to fail after secret rotation")
	}
}

func TestGenerateCaptcha_UsesVectorPathsWithoutTextTags(t *testing.T) {
	for i := 0; i < 10; i++ {
		res, err := captcha.GenerateCaptcha()
		if err != nil {
			t.Fatalf("GenerateCaptcha failed: %v", err)
		}
		const prefix = "data:image/svg+xml;base64,"
		if !strings.HasPrefix(res.CaptchaImg, prefix) {
			t.Fatalf("Expected SVG data URI, got %s", res.CaptchaImg)
		}
		svgBytes, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(res.CaptchaImg, prefix))
		if err != nil {
			t.Fatalf("Failed to decode SVG base64: %v", err)
		}
		svg := string(svgBytes)
		lowerSVG := strings.ToLower(svg)

		// 核心安全断言：彻底移除 <text> 文本节点，防止正则直接刮取明文算式
		if strings.Contains(lowerSVG, "<text") {
			t.Fatalf("【安全漏洞】验证码 SVG 仍包含 <text> 标签，可被正则直接提取明文算式: %s", svg)
		}
		// 必须包含矢量路径 <path d="..."/>
		if !strings.Contains(lowerSVG, "<path ") || !strings.Contains(lowerSVG, `d="`) {
			t.Fatalf("验证码 SVG 必须使用 <path d=\"...\"/> 矢量轮廓渲染字符，实际: %s", svg)
		}

		// Token payload 必须仅含 answer_mac，不泄露明文 answer
		parts := strings.Split(res.CaptchaToken, ".")
		if len(parts) != 2 {
			t.Fatalf("Invalid token format: %s", res.CaptchaToken)
		}
		payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
		if err != nil {
			t.Fatalf("Failed to decode token payload: %v", err)
		}
		var rawMap map[string]interface{}
		if err := json.Unmarshal(payloadBytes, &rawMap); err != nil {
			t.Fatalf("Failed to unmarshal payload JSON: %v", err)
		}
		if _, hasPlainAnswer := rawMap["answer"]; hasPlainAnswer {
			t.Fatalf("【安全漏洞】captcha_token 中仍在明文泄露 answer 字段: %s", string(payloadBytes))
		}
		if macStr, ok := rawMap["answer_mac"].(string); !ok || macStr == "" {
			t.Fatalf("期望 payload 使用非空 answer_mac 摘要，实际: %v", rawMap)
		}
	}
}

func TestCaptchaTamperSignature(t *testing.T) {
	res, err := captcha.GenerateCaptcha()
	if err != nil {
		t.Fatalf("GenerateCaptcha failed: %v", err)
	}

	parts := strings.Split(res.CaptchaToken, ".")
	tamperedToken := parts[0] + ".tampered_signature"

	if ok, _ := captcha.VerifyCaptcha(tamperedToken, "42"); ok {
		t.Fatalf("Expected tampered token to fail")
	}
	if ok, _ := captcha.VerifyCaptcha("", "42"); ok {
		t.Fatalf("Expected empty token to fail")
	}
	if ok, _ := captcha.VerifyCaptcha(res.CaptchaToken, ""); ok {
		t.Fatalf("Expected empty answer to fail")
	}
}
