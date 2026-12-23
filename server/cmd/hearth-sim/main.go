// Command hearth-sim simulates OwnTracks phones and live viewers for load and soak tests.
//
// It impersonates N OwnTracks phones on commute schedules (POST /api/v1/owntracks with per-device
// tokens, offline queue + retry like OwnTracks) and M WebSocket viewers, writes a metrics CSV every
// interval and verifies against the history API that every acknowledged point is stored exactly once
// (no loss, no duplicates — also across server kills).
//
// Never point it at the live family server: it creates sim-* accounts. Example:
//
//	hearth-sim -yes -base http://127.0.0.1:18080 -speed 600 -duration 5m -interval 30s -out soak-out
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type options struct {
	base, out, state, metricsURL string
	devices, viewers             int
	duration, interval           time.Duration
	speed                        float64
	insecure, yes                bool
	verifyOnly                   bool
}

func main() {
	var o options
	flag.StringVar(&o.base, "base", "http://127.0.0.1:8080", "server base URL (a staging instance, never the live family server)")
	flag.StringVar(&o.out, "out", "soak-out", "output directory (metrics.csv, ledger.jsonl, report.json)")
	flag.StringVar(&o.state, "state", "", "accounts file (default <out>/state.json); reused on restart of the simulator")
	flag.StringVar(&o.metricsURL, "metrics-url", "", "Prometheus /metrics URL to sample RSS from (optional)")
	flag.IntVar(&o.devices, "devices", 10, "simulated OwnTracks phones")
	flag.IntVar(&o.viewers, "viewers", 5, "persistent WebSocket viewers")
	flag.DurationVar(&o.duration, "duration", 72*time.Hour, "how long to run (wall clock)")
	flag.DurationVar(&o.interval, "interval", 5*time.Minute, "metrics + verification interval")
	flag.Float64Var(&o.speed, "speed", 1, "simulated-day speed-up (e.g. 48 = one simulated day per 30 min); posts stay at real timestamps")
	flag.BoolVar(&o.insecure, "insecure", false, "skip TLS verification")
	flag.BoolVar(&o.yes, "yes", false, "confirm the target is a test server (required)")
	flag.BoolVar(&o.verifyOnly, "verify-only", false, "only verify the existing ledger against the server and exit")
	flag.Parse()
	if !o.yes {
		fmt.Fprintln(os.Stderr, "hearth-sim creates sim-* accounts and floods the server with points; run it against a staging instance and pass -yes")
		os.Exit(2)
	}
	if o.state == "" {
		o.state = filepath.Join(o.out, "state.json")
	}
	if err := os.MkdirAll(o.out, 0o750); err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, o); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, o options) error {
	hc := &http.Client{Timeout: 15 * time.Second}
	if o.insecure {
		hc.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} // #nosec G402 -- opt-in -insecure flag for a self-signed staging server
	}
	api := &client{base: strings.TrimRight(o.base, "/"), hc: hc}

	st, err := loadOrCreateState(ctx, api, o)
	if err != nil {
		return fmt.Errorf("setup: %w", err)
	}
	ledger, err := openLedger(filepath.Join(o.out, "ledger.jsonl"))
	if err != nil {
		return err
	}
	defer ledger.Close()

	if o.verifyOnly {
		res := verify(ctx, api, st, ledger.Snapshot())
		return writeReport(o, res, nil)
	}

	stats := newStats()
	runCtx, cancel := context.WithTimeout(ctx, o.duration)
	defer cancel()
	clock := newSimClock(time.Now(), o.speed)

	done := make(chan struct{})
	n := 0
	for i := range st.Devices {
		d := &st.Devices[i]
		n++
		go func() { runDevice(runCtx, api, d, clock, ledger, stats); done <- struct{}{} }()
	}
	for i := 0; i < o.viewers && len(st.Families) > 0; i++ {
		fam := &st.Families[i%len(st.Families)]
		n++
		go func() { runViewer(runCtx, api, fam, stats); done <- struct{}{} }()
	}

	csv, err := newMetricsCSV(filepath.Join(o.out, "metrics.csv"))
	if err != nil {
		return err
	}
	defer csv.Close()
	tick := time.NewTicker(o.interval)
	defer tick.Stop()
	log.Printf("running %d devices + %d viewers for %s (speed ×%g) against %s", len(st.Devices), o.viewers, o.duration, o.speed, o.base)
loop:
	for {
		select {
		case <-runCtx.Done():
			break loop
		case <-tick.C:
			w := stats.Window()
			rss := scrapeRSS(ctx, hc, o.metricsURL)
			v := verify(ctx, api, st, ledger.Snapshot())
			csv.Write(w, rss, v)
			log.Printf("posts ok=%d err=%d queued=%d p95=%s ws msgs=%d reconnects=%d rss=%s verify: missing=%d dupes=%d",
				w.PostsOK, w.PostsErr, stats.Queued(), w.P95, w.WSMsgs, w.WSReconnects, fmtBytes(rss), v.Missing, v.Duplicates)
		}
	}
	for ; n > 0; n-- {
		<-done
	}
	// Give queued points one more chance (the server may have been down at the very end).
	flushCtx, cancelFlush := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancelFlush()
	for i := range st.Devices {
		st.Devices[i].flush(flushCtx, api, ledger, stats)
	}
	final := verify(context.Background(), api, st, ledger.Snapshot())
	return writeReport(o, final, stats)
}

type report struct {
	Base        string       `json:"base"`
	FinishedAt  time.Time    `json:"finished_at"`
	Totals      *totals      `json:"totals,omitempty"`
	Verify      verifyResult `json:"verify"`
	Pass        bool         `json:"pass"`
	FailReasons []string     `json:"fail_reasons,omitempty"`
}

func writeReport(o options, v verifyResult, s *stats) error {
	r := report{Base: o.base, FinishedAt: time.Now().UTC(), Verify: v}
	if s != nil {
		t := s.Totals()
		r.Totals = &t
		if t.Queued > 0 {
			r.FailReasons = append(r.FailReasons, fmt.Sprintf("%d points still queued (server unreachable at the end)", t.Queued))
		}
	}
	if v.Missing > 0 {
		r.FailReasons = append(r.FailReasons, fmt.Sprintf("%d acknowledged points missing from history", v.Missing))
	}
	if v.Duplicates > 0 {
		r.FailReasons = append(r.FailReasons, fmt.Sprintf("%d duplicate points in history", v.Duplicates))
	}
	if v.Errors > 0 {
		r.FailReasons = append(r.FailReasons, fmt.Sprintf("%d history queries failed", v.Errors))
	}
	r.Pass = len(r.FailReasons) == 0
	b, _ := json.MarshalIndent(r, "", "  ")
	if err := os.WriteFile(filepath.Join(o.out, "report.json"), b, 0o600); err != nil {
		return err
	}
	fmt.Println(string(b))
	if !r.Pass {
		return errors.New("soak verification failed")
	}
	return nil
}
