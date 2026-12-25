package authjwt_test

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"medtrust-backend/pkg/authjwt"
)

func TestGenerateAndParseToken_RoundTrip(t *testing.T) {
	secret := "unit-test-secret-key-at-least-32-bytes"
	sub := authjwt.TokenSubject{
		UserID:              42,
		UserNo:              "DOC042",
		Username:            "doc_test",
		Role:                "doctor",
		HospitalID:          2,
		DepartmentID:        5,
		MustChangePwd:       true,
		PasswordChangedAtNs: time.Now().Add(time.Second).UnixNano(),
	}

	tok, err := authjwt.GenerateToken(sub, secret, 2)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	claims, err := authjwt.ParseToken(tok, secret)
	if err != nil {
		t.Fatalf("ParseToken failed: %v", err)
	}
	if claims.UserID != 42 || claims.UserNo != "DOC042" || claims.Role != "doctor" || !claims.MustChangePwd {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if claims.ID == "" {
		t.Fatalf("expected non-empty jti")
	}
	if claims.IssuedAtNano < sub.PasswordChangedAtNs {
		t.Fatalf("expected IssuedAtNano >= PasswordChangedAtNs")
	}
}

func TestParseToken_RejectsWrongSecretExpiredAndNonHMAC(t *testing.T) {
	secret := "correct-secret-key-at-least-32-bytes"
	tok, err := authjwt.GenerateToken(authjwt.TokenSubject{UserID: 1, Username: "u"}, secret, 1)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	if _, err := authjwt.ParseToken(tok, "wrong-secret"); err == nil {
		t.Fatalf("expected wrong secret to fail")
	}

	expired := authjwt.CustomClaims{
		UserID: 1,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
		},
	}
	expTok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, expired).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign expired failed: %v", err)
	}
	if _, err := authjwt.ParseToken(expTok, secret); err == nil {
		t.Fatalf("expected expired token to fail")
	}

	noneTok, err := jwt.NewWithClaims(jwt.SigningMethodNone, authjwt.CustomClaims{UserID: 1}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none failed: %v", err)
	}
	if _, err := authjwt.ParseToken(noneTok, secret); err == nil {
		t.Fatalf("expected alg=none token to fail")
	}
}

func TestBlacklistKeyForToken(t *testing.T) {
	if got := authjwt.BlacklistKeyForToken("a.b.c", &authjwt.CustomClaims{RegisteredClaims: jwt.RegisteredClaims{ID: "jti-123"}}); got != "jti:jti-123" {
		t.Fatalf("expected jti key, got %q", got)
	}

	tok := "hdr.payload.sig"
	sum := sha256.Sum256([]byte("hdr.payload"))
	wantSigin := "sigin:" + hex.EncodeToString(sum[:])
	if got := authjwt.BlacklistKeyForToken(tok, &authjwt.CustomClaims{}); got != wantSigin {
		t.Fatalf("expected %q, got %q", wantSigin, got)
	}

	raw := "malformed"
	if got := authjwt.BlacklistKeyForToken(raw, nil); !strings.HasPrefix(got, "raw:") {
		t.Fatalf("expected raw: prefix, got %q", got)
	}
}
