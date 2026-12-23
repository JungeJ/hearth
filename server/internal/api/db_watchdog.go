package api

import (
	"bytes"
	"context"
	"os"
	"runtime/pprof"
	"time"
)

// Database watchdog. SQLite has one write lock; if anything holds it for good (a stuck request or
// background job), every later write fails with "database is locked" while reads, and so a plain
// health check, still succeed. The watchdog tries a write every dbProbeEvery. Health reports a
// failing write at once (Docker marks the container unhealthy); after dbStuckAfter of failures it
// logs every goroutine's stack (which one holds the lock) and exits, so the container's restart
// policy brings the server back with the lock released.
const (
	dbProbeEvery   = time.Minute
	dbProbeTimeout = 15 * time.Second
	dbStuckAfter   = 5 * time.Minute
)

// RunDBWatchdog probes database writes until ctx ends.
func (s *Server) RunDBWatchdog(ctx context.Context) {
	t := time.NewTicker(s.dbProbeEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if s.probeDB(ctx) {
				return
			}
		}
	}
}

// probeDB runs one write probe; true = the database is stuck and the server is exiting.
func (s *Server) probeDB(ctx context.Context) bool {
	pctx, cancel := context.WithTimeout(ctx, dbProbeTimeout)
	err := s.store.WriteProbe(pctx)
	cancel()
	if ctx.Err() != nil {
		return false // shutting down
	}
	now := s.now()
	if err == nil {
		if since := s.dbFailSince.Swap(0); since != 0 {
			s.log.Info("database writable again", "after_s", now.Unix()-since)
		}
		return false
	}
	since := s.dbFailSince.Load()
	if since == 0 {
		since = now.Unix()
		s.dbFailSince.Store(since)
	}
	failing := time.Duration(now.Unix()-since) * time.Second
	s.log.Warn("database write probe failed", "err", err.Error(), "failing_for_s", int64(failing.Seconds()))
	if failing < s.dbStuckAfter {
		return false
	}
	var buf bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&buf, 2)
	s.log.Error("database stuck: exiting so the container restarts", "failing_for_s", int64(failing.Seconds()),
		"goroutines", buf.String())
	s.exit(1)
	return true
}

// dbWritable is false while the write probe fails (shown by GET /healthz).
func (s *Server) dbWritable() bool { return s.dbFailSince.Load() == 0 }

func osExit(code int) { os.Exit(code) }
