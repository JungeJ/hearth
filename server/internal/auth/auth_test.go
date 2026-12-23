package auth

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestHashAndVerify(t *testing.T) {
	h, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "argon2id$") {
		t.Fatalf("unexpected hash format: %s", h)
	}
	if !VerifyPassword(h, "correct horse battery staple") {
		t.Fatal("valid password rejected")
	}
	if VerifyPassword(h, "wrong password") {
		t.Fatal("invalid password accepted")
	}
	if VerifyPassword("garbage", "x") {
		t.Fatal("garbage hash accepted")
	}
}

func TestJWTIssueParse(t *testing.T) {
	svc := NewService("0123456789abcdef0123456789abcdef", 15*time.Minute)
	now := time.Now()
	tok, err := svc.IssueAccess("user-1", now)
	if err != nil {
		t.Fatal(err)
	}
	uid, err := svc.ParseAccess(tok)
	if err != nil || uid != "user-1" {
		t.Fatalf("parse: uid=%q err=%v", uid, err)
	}
	// Tampered signature
	if _, err := svc.ParseAccess(tok + "x"); err == nil {
		t.Fatal("tampered token accepted")
	}
	// Expired
	old := time.Now().Add(-2 * time.Hour)
	expired, err := svc.IssueAccess("user-1", old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ParseAccess(expired); err == nil {
		t.Fatal("expired token accepted")
	}
	// Wrong secret
	other := NewService("ffffffffffffffffffffffffffffffff", time.Minute)
	if _, err := other.ParseAccess(tok); err == nil {
		t.Fatal("token accepted by wrong secret")
	}
}

func TestOpaqueToken(t *testing.T) {
	raw, hash, err := NewOpaqueToken()
	if err != nil {
		t.Fatal(err)
	}
	if raw == "" || hash == "" || raw == hash {
		t.Fatal("invalid token pair")
	}
	if HashToken(raw) != hash {
		t.Fatal("hash mismatch")
	}
	raw2, _, _ := NewOpaqueToken()
	if raw2 == raw {
		t.Fatal("tokens must differ")
	}
}

func TestLoginLimiter(t *testing.T) {
	l := NewLoginLimiter(3, time.Minute)
	now := time.Now()
	for i := 0; i < 3; i++ {
		if !l.Allow("k", now) {
			t.Fatalf("attempt %d should be allowed", i+1)
		}
	}
	if l.Allow("k", now) {
		t.Fatal("4th attempt should be blocked")
	}
	if !l.Allow("k", now.Add(2*time.Minute)) {
		t.Fatal("attempt after window should be allowed")
	}
	l.Reset("k")
	if !l.Allow("k", now) {
		t.Fatal("reset should allow again")
	}
}

func TestJWTStrictValidation(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	svc := NewService(secret, time.Minute)
	now := time.Now()
	sign := func(m jwt.SigningMethod, c Claims) string {
		tok, err := jwt.NewWithClaims(m, c).SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	good := Claims{UserID: "u", RegisteredClaims: jwt.RegisteredClaims{
		Subject: "u", Issuer: "hearth", ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute))}}
	if _, err := svc.ParseAccess(sign(jwt.SigningMethodHS256, good)); err != nil {
		t.Fatalf("good token rejected: %v", err)
	}
	if _, err := svc.ParseAccess(sign(jwt.SigningMethodHS512, good)); err == nil {
		t.Fatal("HS512 accepted (only HS256 allowed)")
	}
	badIss := good
	badIss.Issuer = "someone-else"
	if _, err := svc.ParseAccess(sign(jwt.SigningMethodHS256, badIss)); err == nil {
		t.Fatal("wrong issuer accepted")
	}
	noExp := good
	noExp.ExpiresAt = nil
	if _, err := svc.ParseAccess(sign(jwt.SigningMethodHS256, noExp)); err == nil {
		t.Fatal("token without exp accepted")
	}
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, good).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := svc.ParseAccess(none); err == nil {
		t.Fatal("alg none accepted")
	}
}

func TestDummyVerify(t *testing.T) {
	DummyVerify("anything") // must not panic and must do the argon2 work
	if dummyHash == "" {
		t.Fatal("dummy hash not initialised")
	}
}

func TestLimiterBlockedAndBounded(t *testing.T) {
	l := NewLoginLimiter(2, time.Minute)
	now := time.Now()
	if l.Blocked("k", now) {
		t.Fatal("unknown key blocked")
	}
	l.Allow("k", now)
	l.Allow("k", now)
	if !l.Blocked("k", now) || l.Blocked("k", now.Add(2*time.Minute)) {
		t.Fatal("Blocked should be true inside the window only")
	}
	// Expired entries are swept once the map is large.
	for i := 0; i < sweepAt+10; i++ {
		l.Allow(fmt.Sprintf("old-%d", i), now)
	}
	later := now.Add(10 * time.Minute)
	l.Allow("fresh", later)
	if n := l.Len(); n > 5 {
		t.Fatalf("expired entries not swept: %d", n)
	}
	// Hard cap: attacker-chosen keys cannot grow the map without bound.
	big := NewLoginLimiter(2, time.Hour)
	for i := 0; i < maxLimiterKeys+500; i++ {
		big.Allow(fmt.Sprintf("k-%d", i), now)
	}
	if n := big.Len(); n > maxLimiterKeys {
		t.Fatalf("limiter grew to %d keys", n)
	}
}
