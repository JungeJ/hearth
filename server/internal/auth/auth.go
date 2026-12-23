package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/argon2"
)

var ErrInvalidToken = errors.New("invalid token")

// Argon2id parameters (RPi friendly; ~64 MB per hash).
const (
	argonTime    = 1
	argonMemory  = 64 * 1024
	argonThreads = 4
	argonKeyLen  = 32
	saltLen      = 16
)

func HashPassword(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 || parts[0] != "argon2id" || parts[1] != "v=19" {
		return false
	}
	var m uint32
	var t uint32
	var p uint8
	for _, kv := range strings.Split(parts[2], ",") {
		pair := strings.SplitN(kv, "=", 2)
		if len(pair) != 2 {
			return false
		}
		switch pair[0] {
		case "m":
			v, err := strconv.ParseUint(pair[1], 10, 32)
			if err != nil {
				return false
			}
			m = uint32(v)
		case "t":
			v, err := strconv.ParseUint(pair[1], 10, 32)
			if err != nil {
				return false
			}
			t = uint32(v)
		case "p":
			v, err := strconv.ParseUint(pair[1], 10, 8)
			if err != nil {
				return false
			}
			p = uint8(v)
		}
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	if len(want) == 0 || len(want) > 128 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want))) // #nosec G115 -- bounded above
	return subtle.ConstantTimeCompare(got, want) == 1
}

type Service struct {
	secret    []byte
	AccessTTL time.Duration
}

func NewService(secret string, accessTTL time.Duration) *Service {
	return &Service{secret: []byte(secret), AccessTTL: accessTTL}
}

type Claims struct {
	UserID string `json:"sub"`
	jwt.RegisteredClaims
}

func (s *Service) IssueAccess(userID string, now time.Time) (string, error) {
	claims := Claims{
		UserID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.AccessTTL)),
			Issuer:    "hearth",
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
}

func (s *Service) ParseAccess(token string) (string, error) {
	parsed, err := jwt.ParseWithClaims(token, &Claims{}, func(*jwt.Token) (any, error) {
		return s.secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("hearth"), jwt.WithExpirationRequired())
	if err != nil || !parsed.Valid {
		return "", ErrInvalidToken
	}
	claims, ok := parsed.Claims.(*Claims)
	if !ok || claims.UserID == "" {
		return "", ErrInvalidToken
	}
	return claims.UserID, nil
}

// NewOpaqueToken returns the raw token and its storage hash.
func NewOpaqueToken() (raw, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, HashToken(raw), nil
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// DummyVerify burns the same Argon2id work as a real verification (against a throw-away hash) so a
// login for an unknown username takes as long as one for a known user (no enumeration by timing).
func DummyVerify(password string) {
	dummyOnce.Do(func() { dummyHash, _ = HashPassword("hearth-dummy-password") })
	_ = VerifyPassword(dummyHash, password)
}

var (
	dummyOnce sync.Once
	dummyHash string
)

// maxLimiterKeys bounds limiter memory: expired entries are swept once the map reaches
// sweepAt, and if it is still at maxLimiterKeys afterwards arbitrary entries are dropped.
const (
	sweepAt        = 1024
	maxLimiterKeys = 50000
)

// LoginLimiter is an in-memory fixed-window limiter for login attempts.
type LoginLimiter struct {
	mu      sync.Mutex
	entries map[string]window
	Max     int
	Window  time.Duration

	nextSweep time.Time
}

type window struct {
	count int
	reset time.Time
}

func NewLoginLimiter(max int, period time.Duration) *LoginLimiter {
	return &LoginLimiter{entries: map[string]window{}, Max: max, Window: period}
}

// Len reports the number of tracked keys (tests, metrics).
func (l *LoginLimiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// prune is called with l.mu held before inserting a new key: expired entries are swept at most
// once a minute, and the hard cap evicts one arbitrary entry per insert (O(1)).
func (l *LoginLimiter) prune(now time.Time) {
	if len(l.entries) >= sweepAt && now.After(l.nextSweep) {
		for k, e := range l.entries {
			if now.After(e.reset) {
				delete(l.entries, k)
			}
		}
		l.nextSweep = now.Add(time.Minute)
	}
	if len(l.entries) >= maxLimiterKeys {
		for k := range l.entries {
			delete(l.entries, k)
			break
		}
	}
}

// Blocked reports whether key is over its limit, without counting an attempt.
func (l *LoginLimiter) Blocked(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	return ok && !now.After(e.reset) && e.count >= l.Max
}

func (l *LoginLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok || now.After(e.reset) {
		l.prune(now)
		l.entries[key] = window{count: 1, reset: now.Add(l.Window)}
		return true
	}
	if e.count >= l.Max {
		return false
	}
	e.count++
	l.entries[key] = e
	return true
}

func (l *LoginLimiter) Reset(key string) {
	l.mu.Lock()
	delete(l.entries, key)
	l.mu.Unlock()
}
