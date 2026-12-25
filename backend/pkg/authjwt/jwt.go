package authjwt

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// TicketPayload 一次性接入票据序列化载荷（JSON 结构化存储，杜绝分隔符注入，含签发时间戳与会话黑名单键支持改密/登出即时吊销）
type TicketPayload struct {
	UserID       uint64 `json:"user_id"`
	UserNo       string `json:"user_no"`
	Role         string `json:"role"`
	Username     string `json:"username"`
	HospitalID   uint64 `json:"hospital_id"`
	DepartmentID uint64 `json:"department_id"`
	IssuedAtNano int64  `json:"iat_ns,omitempty"`
	TokenKey     string `json:"token_key,omitempty"`
}

// CustomClaims JWT 载荷声明（与历史 middleware.CustomClaims 保持字段及 JSON 标签完全一致）
type CustomClaims struct {
	UserID        uint64 `json:"user_id"`
	UserNo        string `json:"user_no"`
	Username      string `json:"username"`
	Role          string `json:"role"`
	HospitalID    uint64 `json:"hospital_id"`
	DepartmentID  uint64 `json:"department_id"`
	MustChangePwd bool   `json:"must_change_pwd,omitempty"`
	IssuedAtNano  int64  `json:"iat_ns,omitempty"`
	jwt.RegisteredClaims
}

// TokenSubject 签发 JWT 令牌所需的纯值对象（解耦 model.User 与框架层）
type TokenSubject struct {
	UserID              uint64
	UserNo              string
	Username            string
	Role                string
	HospitalID          uint64
	DepartmentID        uint64
	MustChangePwd       bool
	PasswordChangedAtNs int64
}

// BlacklistKeyForToken 生成抗 Base64URL 签名延展性的规范 JWT 黑名单键。
// 优先采用 jti；兼容无 jti 存量令牌时使用 header.payload 的 SHA-256 摘要，杜绝改写签名末位未用比特绕过登出黑名单。
func BlacklistKeyForToken(tokenStr string, claims *CustomClaims) string {
	if claims != nil && strings.TrimSpace(claims.ID) != "" {
		return "jti:" + strings.TrimSpace(claims.ID)
	}
	parts := strings.Split(tokenStr, ".")
	if len(parts) == 3 && parts[0] != "" && parts[1] != "" {
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		return "sigin:" + hex.EncodeToString(sum[:])
	}
	sum := sha256.Sum256([]byte(tokenStr))
	return "raw:" + hex.EncodeToString(sum[:])
}

// GenerateToken 使用 HS256 签发包含随机 jti 与纳秒签发时间戳的 JWT。
func GenerateToken(sub TokenSubject, secret string, expireHours int) (string, error) {
	now := time.Now()
	iatNs := now.UnixNano()
	if sub.PasswordChangedAtNs > iatNs {
		iatNs = sub.PasswordChangedAtNs
	}
	jtiBytes := make([]byte, 16)
	_, _ = rand.Read(jtiBytes)
	jti := hex.EncodeToString(jtiBytes)

	if expireHours <= 0 {
		expireHours = 24
	}
	expire := now.Add(time.Duration(expireHours) * time.Hour)
	claims := CustomClaims{
		UserID:        sub.UserID,
		UserNo:        sub.UserNo,
		Username:      sub.Username,
		Role:          sub.Role,
		HospitalID:    sub.HospitalID,
		DepartmentID:  sub.DepartmentID,
		MustChangePwd: sub.MustChangePwd,
		IssuedAtNano:  iatNs,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			ExpiresAt: jwt.NewNumericDate(expire),
			IssuedAt:  jwt.NewNumericDate(now),
			Subject:   sub.Username,
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

// ParseToken 启用严格 Base64URL 解码与 HMAC 算法校验解析 JWT。
func ParseToken(tokenStr, secret string) (*CustomClaims, error) {
	claims := &CustomClaims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(secret), nil
	}, jwt.WithStrictDecoding())
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}
