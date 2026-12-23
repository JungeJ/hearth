package config

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ListenAddr    string
	DBPath        string
	DataDir       string
	JWTSecret     string
	BaseURL       string
	RetentionDays int
	// RateLimitScale multiplies the per-user API rate limits (ws tickets, heartbeats, ingest, pings).
	// Default 1; the E2E harness raises it because one test user signs in many times a minute.
	// Login and invite-join limits are never scaled.
	RateLimitScale  int
	MinAppVersion   string
	LogLevel        string
	AdminEnabled    bool
	Version         string
	AccessTTL       time.Duration
	RefreshTTL      time.Duration
	VAPIDPublicKey  string // Web Push; push is disabled when either key is empty
	VAPIDPrivateKey string
	VAPIDSubject    string
	AllowPlainHTTP  bool // dev/test only: skips nothing server-side (TLS is termined by Caddy anyway)
	// MapTileOrigins are the map style/tile/glyph origins allowed by the PWA's CSP.
	MapTileOrigins []string
	// PrivateMapBuildURL is the Protomaps build index (or one .pmtiles file) the owner's
	// "download private map" extracts from; PrivateMapFontsURL hosts the glyph PBFs.
	PrivateMapBuildURL string
	PrivateMapFontsURL string
	// TrustedProxies are the reverse proxies (CIDRs/IPs) whose X-Forwarded-For header is believed
	// when deriving the client IP for rate limits (A3). Empty = use the socket peer address.
	TrustedProxies []netip.Prefix
	// Registration is "open" (anyone can create an account, the default) or "invite" (after the
	// first user, sign-up needs a valid family invite code).
	Registration string
	// MetricsAddr, when set (e.g. "127.0.0.1:9090"), serves /metrics on its own listener. Empty = off.
	MetricsAddr string
}

func Load() (*Config, error) {
	c := &Config{
		ListenAddr:      env("LISTEN_ADDR", ":8080"),
		DBPath:          env("DB_PATH", "/data/hearth.db"),
		DataDir:         env("DATA_DIR", "/data"),
		JWTSecret:       os.Getenv("JWT_SECRET"),
		BaseURL:         env("BASE_URL", "http://localhost:8080"),
		MinAppVersion:   env("MIN_APP_VERSION", "1.0.0"),
		LogLevel:        env("LOG_LEVEL", "info"),
		AdminEnabled:    envBool("ADMIN_ENABLED", false),
		Version:         env("VERSION", "dev"),
		AccessTTL:       15 * time.Minute,
		RefreshTTL:      30 * 24 * time.Hour,
		VAPIDPublicKey:  os.Getenv("VAPID_PUBLIC_KEY"),
		VAPIDPrivateKey: os.Getenv("VAPID_PRIVATE_KEY"),
		VAPIDSubject:    env("VAPID_SUBJECT", "mailto:admin@localhost"),
		AllowPlainHTTP:  envBool("ALLOW_PLAIN_HTTP", false), // tests/smoke only: lets push endpoints be http://
	}
	c.RetentionDays = envInt("RETENTION_DEFAULT_DAYS", 30)
	c.RateLimitScale = min(max(envInt("RATE_LIMIT_SCALE", 1), 1), 1000)
	c.MapTileOrigins = strings.Fields(env("MAP_TILE_ORIGINS", "https://tiles.openfreemap.org"))
	c.PrivateMapBuildURL = env("PRIVATE_MAP_BUILD_URL", "https://build.protomaps.com")
	c.PrivateMapFontsURL = env("PRIVATE_MAP_FONTS_URL", "https://protomaps.github.io/basemaps-assets/fonts")
	var err error
	if c.TrustedProxies, err = ParseProxies(os.Getenv("TRUSTED_PROXIES")); err != nil {
		return nil, err
	}
	c.Registration = strings.ToLower(env("REGISTRATION", "open"))
	if c.Registration != "open" && c.Registration != "invite" {
		return nil, errors.New("REGISTRATION must be open or invite")
	}
	c.MetricsAddr = os.Getenv("METRICS_ADDR")
	if len(c.JWTSecret) < 32 {
		return nil, errors.New("JWT_SECRET must be at least 32 bytes")
	}
	return c, nil
}

// ParseProxies parses a comma/space separated list of CIDRs or single IPs.
func ParseProxies(v string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if p, err := netip.ParsePrefix(f); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, fmt.Errorf("TRUSTED_PROXIES: %q is not a CIDR or IP", f)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envBool(k string, def bool) bool {
	if v := os.Getenv(k); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}
