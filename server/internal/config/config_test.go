package config

import (
	"strings"
	"testing"
)

func TestLoadRequiresSecret(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	t.Setenv("LISTEN_ADDR", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for missing/short JWT_SECRET")
	}
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	cfg, err := Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.ListenAddr != ":8080" {
		t.Fatalf("default listen addr: %q", cfg.ListenAddr)
	}
	if cfg.RetentionDays != 30 || cfg.RateLimitScale != 1 {
		t.Fatalf("default retention: %d", cfg.RetentionDays)
	}
	if cfg.AccessTTL.Minutes() != 15 {
		t.Fatalf("access ttl: %v", cfg.AccessTTL)
	}
	if cfg.RefreshTTL.Hours() != 720 {
		t.Fatalf("refresh ttl: %v", cfg.RefreshTTL)
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("JWT_SECRET", strings.Repeat("x", 40))
	t.Setenv("LISTEN_ADDR", ":9999")
	t.Setenv("DB_PATH", "/tmp/x.db")
	t.Setenv("DATA_DIR", "/tmp")
	t.Setenv("RETENTION_DEFAULT_DAYS", "7")
	t.Setenv("RATE_LIMIT_SCALE", "5000")
	t.Setenv("MIN_APP_VERSION", "2.0.0")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("ADMIN_ENABLED", "true")
	t.Setenv("VERSION", "v9")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":9999" || cfg.RetentionDays != 7 || cfg.RateLimitScale != 1000 || cfg.MinAppVersion != "2.0.0" ||
		cfg.LogLevel != "debug" || !cfg.AdminEnabled || cfg.Version != "v9" {
		t.Fatalf("overrides not applied: %+v", cfg)
	}
}

func TestEnvHelpers(t *testing.T) {
	t.Setenv("X_INT", "42")
	t.Setenv("X_BOOL", "true")
	if envInt("X_INT", 1) != 42 {
		t.Fatal("envInt")
	}
	if envInt("X_MISSING", 7) != 7 {
		t.Fatal("envInt default")
	}
	if envBool("X_BOOL", false) != true {
		t.Fatal("envBool")
	}
	if envBool("X_MISSING", true) != true {
		t.Fatal("envBool default")
	}
	if env("X_MISSING", "d") != "d" {
		t.Fatal("env default")
	}
}

func TestPrivateMapURLs(t *testing.T) {
	t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
	t.Setenv("PRIVATE_MAP_BUILD_URL", "")
	t.Setenv("PRIVATE_MAP_FONTS_URL", "")
	c, err := Load()
	if err != nil || c.PrivateMapBuildURL != "https://build.protomaps.com" || !strings.HasPrefix(c.PrivateMapFontsURL, "https://protomaps.github.io/") {
		t.Fatalf("defaults: %v %+v", err, c)
	}
	t.Setenv("PRIVATE_MAP_BUILD_URL", "http://127.0.0.1:9/x.pmtiles")
	t.Setenv("PRIVATE_MAP_FONTS_URL", "http://127.0.0.1:9/fonts")
	c, _ = Load()
	if c.PrivateMapBuildURL != "http://127.0.0.1:9/x.pmtiles" || c.PrivateMapFontsURL != "http://127.0.0.1:9/fonts" {
		t.Fatalf("overrides: %+v", c)
	}
}

func TestLoadProxiesRegistrationMetrics(t *testing.T) {
	t.Setenv("JWT_SECRET", strings.Repeat("x", 40))
	t.Setenv("TRUSTED_PROXIES", "172.16.0.0/12, 10.1.2.3 ::1")
	t.Setenv("REGISTRATION", "Invite")
	t.Setenv("METRICS_ADDR", "127.0.0.1:9090")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.TrustedProxies) != 3 || cfg.TrustedProxies[0].String() != "172.16.0.0/12" ||
		cfg.TrustedProxies[1].String() != "10.1.2.3/32" || cfg.TrustedProxies[2].String() != "::1/128" {
		t.Fatalf("proxies: %v", cfg.TrustedProxies)
	}
	if cfg.Registration != "invite" || cfg.MetricsAddr != "127.0.0.1:9090" {
		t.Fatalf("cfg: %+v", cfg)
	}
	t.Setenv("TRUSTED_PROXIES", "not-an-ip")
	if _, err := Load(); err == nil {
		t.Fatal("bad TRUSTED_PROXIES must fail")
	}
	t.Setenv("TRUSTED_PROXIES", "")
	t.Setenv("REGISTRATION", "closed")
	if _, err := Load(); err == nil {
		t.Fatal("bad REGISTRATION must fail")
	}
	t.Setenv("REGISTRATION", "")
	t.Setenv("METRICS_ADDR", "")
	cfg, err = Load()
	if err != nil || cfg.Registration != "open" || len(cfg.TrustedProxies) != 0 || cfg.MetricsAddr != "" {
		t.Fatalf("defaults: %+v %v", cfg, err)
	}
}
