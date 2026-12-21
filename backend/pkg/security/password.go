package security

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var CommonWeakPasswords = map[string]bool{
	"123456":    true,
	"12345678":  true,
	"123456789": true,
	"password":  true,
	"admin123":  true,
	"admin":     true,
	"root":      true,
	"qwerty":    true,
}

// IsWeakPassword 检查是否属于常见弱密码字典
func IsWeakPassword(password string) bool {
	return CommonWeakPasswords[strings.ToLower(strings.TrimSpace(password))]
}

// ValidatePasswordStrength 校验密码复杂度强度 (长度>=8 且 UTF-8 字节数<=72 防 Bcrypt 截断，必须含 ASCII 英文字母与 ASCII 数字，非弱口令黑名单)。
// 仅作用于注册、改密与管理员重置/建号接口，绝不用于阻断存量预置演示账号登录。
func ValidatePasswordStrength(password string) error {
	if len(password) > 72 {
		return errors.New("密码长度不能超过 72 字节（避免 Bcrypt 截断）")
	}
	p := strings.TrimSpace(password)
	if utf8.RuneCountInString(p) < 8 {
		return errors.New("密码长度不能少于 8 个字符")
	}
	if len(p) > 72 {
		return errors.New("密码长度不能超过 72 字节（避免 Bcrypt 截断）")
	}
	if IsWeakPassword(p) {
		return errors.New("所选密码过于简单，属于常见弱密码字典，请使用更复杂的密码组合")
	}

	var hasASCIILetter, hasASCIIDigit bool
	for _, r := range p {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasASCIILetter = true
		} else if r >= '0' && r <= '9' {
			hasASCIIDigit = true
		}
	}

	if !hasASCIILetter || !hasASCIIDigit {
		return errors.New("密码必须同时包含 ASCII 英文字母和数字组合")
	}

	return nil
}
