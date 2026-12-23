package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// A write lock held by someone else: health turns 503 "locked", the stuck watchdog dumps the
// goroutines and exits; once the lock is gone the probe recovers and health is ok again.
func TestDBWatchdogDetectsHeldWriteLock(t *testing.T) {
	env := newEnv(t)
	logs := &syncBuf{}
	env.api.log = slog.New(slog.NewTextHandler(logs, nil))
	exited := -1
	env.api.exit = func(code int) { exited = code }
	env.api.dbStuckAfter = 0

	if env.api.probeDB(context.Background()) {
		t.Fatal("healthy database reported stuck")
	}
	if !env.api.dbWritable() {
		t.Fatal("healthy database not writable")
	}

	other, err := sql.Open("sqlite", "file:"+filepath.Join(filepath.Dir(env.api.cfg.DBPath), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	holder, err := other.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.ExecContext(context.Background(), `BEGIN IMMEDIATE`); err != nil {
		t.Fatal(err)
	}

	if !env.api.probeDB(context.Background()) || exited != 1 {
		t.Fatalf("held write lock: stuck=%v exit=%d", env.api.dbWritable(), exited)
	}
	if !strings.Contains(logs.String(), "database stuck") || !strings.Contains(logs.String(), "goroutine") {
		t.Fatalf("no goroutine dump in log: %.300s", logs.String())
	}
	resp, body := env.do(http.MethodGet, "/healthz", "", nil, nil)
	var h healthDTO
	_ = json.Unmarshal(body, &h)
	if resp.StatusCode != http.StatusServiceUnavailable || h.DB != "locked" {
		t.Fatalf("health while locked: %d %s", resp.StatusCode, body)
	}

	if _, err := holder.ExecContext(context.Background(), `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	_ = holder.Close()
	if env.api.probeDB(context.Background()) || !env.api.dbWritable() {
		t.Fatal("probe did not recover after the lock was released")
	}
	if resp, body := env.do(http.MethodGet, "/healthz", "", nil, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("health after recovery: %d %s", resp.StatusCode, body)
	}
}
