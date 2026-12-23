package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func fmtBytes(b float64) string {
	if b <= 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.1fMB", b/1e6)
}

// ------------------------------------------------------------------ stats

type window struct {
	PostsOK, PostsErr    int
	P50, P95, Max        time.Duration
	WSMsgs, WSReconnects int
}

type totals struct {
	PostsOK      int   `json:"posts_ok"`
	PostsErr     int   `json:"posts_err"`
	Queued       int64 `json:"queued_at_end"`
	Dropped      int   `json:"dropped_queue_overflow"`
	WSMsgs       int   `json:"ws_messages"`
	WSReconnects int   `json:"ws_reconnects"`
	P95Ms        int64 `json:"post_p95_ms_overall"`
	MaxMs        int64 `json:"post_max_ms_overall"`
}

type stats struct {
	mu  sync.Mutex
	w   window
	lat []time.Duration
	all []time.Duration // capped reservoir for the overall p95
	t   totals
}

func newStats() *stats { return &stats{} }

func (s *stats) postOK(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.w.PostsOK++
	s.t.PostsOK++
	s.lat = append(s.lat, d)
	if len(s.all) < 500000 {
		s.all = append(s.all, d)
	}
	if ms := d.Milliseconds(); ms > s.t.MaxMs {
		s.t.MaxMs = ms
	}
}
func (s *stats) postErr()       { s.mu.Lock(); s.w.PostsErr++; s.t.PostsErr++; s.mu.Unlock() }
func (s *stats) wsMsg()         { s.mu.Lock(); s.w.WSMsgs++; s.t.WSMsgs++; s.mu.Unlock() }
func (s *stats) wsReconnect()   { s.mu.Lock(); s.w.WSReconnects++; s.t.WSReconnects++; s.mu.Unlock() }
func (s *stats) queued(n int64) { s.mu.Lock(); s.t.Queued += n; s.mu.Unlock() }
func (s *stats) dropped(n int)  { s.mu.Lock(); s.t.Dropped += n; s.mu.Unlock() }
func (s *stats) Queued() int64  { s.mu.Lock(); defer s.mu.Unlock(); return s.t.Queued }

func percentile(d []time.Duration, p float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	c := append([]time.Duration(nil), d...)
	sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
	i := int(float64(len(c)-1) * p)
	return c[i]
}

// Window returns and resets the counters since the last call.
func (s *stats) Window() window {
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.w
	w.P50, w.P95, w.Max = percentile(s.lat, 0.5), percentile(s.lat, 0.95), percentile(s.lat, 1)
	s.w, s.lat = window{}, nil
	return w
}

func (s *stats) Totals() totals {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.t
	t.P95Ms = percentile(s.all, 0.95).Milliseconds()
	return t
}

// ------------------------------------------------------------------ metrics CSV + RSS

type metricsCSV struct {
	f *os.File
	w *csv.Writer
}

func newMetricsCSV(path string) (*metricsCSV, error) {
	_, statErr := os.Stat(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) // #nosec G304 -- operator-chosen output path
	if err != nil {
		return nil, err
	}
	m := &metricsCSV{f: f, w: csv.NewWriter(f)}
	if os.IsNotExist(statErr) {
		_ = m.w.Write([]string{"time", "posts_ok", "posts_err", "p50_ms", "p95_ms", "max_ms", "ws_msgs", "ws_reconnects", "rss_bytes", "verify_checked", "verify_missing", "verify_dupes"})
		m.w.Flush()
	}
	return m, nil
}

func (m *metricsCSV) Write(w window, rss float64, v verifyResult) {
	_ = m.w.Write([]string{time.Now().UTC().Format(time.RFC3339), strconv.Itoa(w.PostsOK), strconv.Itoa(w.PostsErr),
		strconv.FormatInt(w.P50.Milliseconds(), 10), strconv.FormatInt(w.P95.Milliseconds(), 10), strconv.FormatInt(w.Max.Milliseconds(), 10),
		strconv.Itoa(w.WSMsgs), strconv.Itoa(w.WSReconnects), strconv.FormatFloat(rss, 'f', 0, 64),
		strconv.Itoa(v.Checked), strconv.Itoa(v.Missing), strconv.Itoa(v.Duplicates)})
	m.w.Flush()
}

func (m *metricsCSV) Close() error { m.w.Flush(); return m.f.Close() }

// scrapeRSS reads process_resident_memory_bytes from a Prometheus endpoint; 0 when unavailable.
func scrapeRSS(ctx context.Context, hc *http.Client, url string) float64 {
	if url == "" {
		return 0
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return 0
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	return parseRSS(resp.Body)
}

func parseRSS(r io.Reader) float64 {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "process_resident_memory_bytes "); ok {
			f, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
			return f
		}
	}
	return 0
}

// ------------------------------------------------------------------ ledger

type ledgerEntry struct {
	U   string  `json:"u"`
	Tst int64   `json:"tst"`
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

// ledger is the append-only record of points the server acknowledged (2xx). It survives simulator
// restarts so a resumed run verifies everything sent so far.
type ledger struct {
	mu sync.Mutex
	f  *os.File
	m  map[string][]ledgerEntry
}

func openLedger(path string) (*ledger, error) {
	l := &ledger{m: map[string][]ledgerEntry{}}
	if f, err := os.Open(path); err == nil { // #nosec G304 -- operator-chosen output path
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var e ledgerEntry
			if json.Unmarshal(sc.Bytes(), &e) == nil {
				l.m[e.U] = append(l.m[e.U], e)
			}
		}
		_ = f.Close()
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) // #nosec G304 -- operator-chosen output path
	if err != nil {
		return nil, err
	}
	l.f = f
	return l, nil
}

func (l *ledger) Add(uid string, tst int64, lat, lon float64) {
	e := ledgerEntry{uid, tst, lat, lon}
	b, _ := json.Marshal(e)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.m[uid] = append(l.m[uid], e)
	_, _ = l.f.Write(append(b, '\n'))
}

func (l *ledger) Snapshot() map[string][]ledgerEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[string][]ledgerEntry, len(l.m))
	for k, v := range l.m {
		out[k] = append([]ledgerEntry(nil), v...)
	}
	return out
}

func (l *ledger) Close() error { return l.f.Close() }

// ------------------------------------------------------------------ verification

type verifyResult struct {
	Checked    int      `json:"checked"`
	Missing    int      `json:"missing"`
	Duplicates int      `json:"duplicates"`
	Errors     int      `json:"query_errors"`
	Examples   []string `json:"examples,omitempty"`
}

// verify checks every ledger point against GET /members/{uid}/history (queried by the family owner,
// in 30-minute windows so the 2000-point cap never downsamples).
func verify(ctx context.Context, c *client, st *state, snap map[string][]ledgerEntry) verifyResult {
	var res verifyResult
	for i := range st.Devices {
		d := &st.Devices[i]
		entries := snap[d.Account.UserID]
		if len(entries) == 0 {
			continue
		}
		owner := &st.Families[d.FamilyIdx].Owner
		tok, err := owner.session().get(ctx, c)
		if err != nil {
			res.Errors++
			continue
		}
		counts, errs := historyCounts(ctx, c, tok, d.Account.UserID, entries)
		res.Errors += errs
		if errs > 0 {
			continue
		}
		for tst, n := range counts {
			if n > 1 {
				res.Duplicates += n - 1
				res.note(fmt.Sprintf("dup %s tst=%d ×%d", d.Account.Username, tst, n))
			}
		}
		for _, e := range entries {
			res.Checked++
			if counts[e.Tst] == 0 {
				res.Missing++
				res.note(fmt.Sprintf("missing %s tst=%d", d.Account.Username, e.Tst))
			}
		}
	}
	return res
}

func (r *verifyResult) note(s string) {
	if len(r.Examples) < 20 {
		r.Examples = append(r.Examples, s)
	}
}

func historyCounts(ctx context.Context, c *client, tok, uid string, entries []ledgerEntry) (map[int64]int, int) {
	from, to := entries[0].Tst, entries[0].Tst
	for _, e := range entries {
		from, to = min(from, e.Tst), max(to, e.Tst)
	}
	counts := map[int64]int{}
	errs := 0
	const win = 1800
	for a := from; a <= to; a += win {
		var h struct {
			Points []struct {
				RecordedAt int64 `json:"recorded_at"`
			} `json:"points"`
		}
		path := fmt.Sprintf("/api/v1/members/%s/history?from=%d&to=%d&max_points=2000", uid, a, min(a+win-1, to))
		if err := c.do(ctx, "GET", path, tok, nil, nil, &h); err != nil {
			errs++
			continue
		}
		for _, p := range h.Points {
			counts[p.RecordedAt]++
		}
	}
	return counts, errs
}

// ------------------------------------------------------------------ WebSocket viewer

func runViewer(ctx context.Context, c *client, fam *family, s *stats) {
	wsBase := strings.Replace(strings.Replace(c.base, "https://", "wss://", 1), "http://", "ws://", 1)
	firstConn := true
	for ctx.Err() == nil {
		if !firstConn {
			s.wsReconnect()
		}
		firstConn = false
		if err := viewOnce(ctx, c, fam, wsBase, s); err != nil && ctx.Err() == nil {
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
	}
}

func viewOnce(ctx context.Context, c *client, fam *family, wsBase string, s *stats) error {
	tok, err := fam.Owner.session().get(ctx, c)
	if err != nil {
		return err
	}
	var t struct {
		Ticket string `json:"ticket"`
	}
	if err := c.do(ctx, "POST", "/api/v1/ws-ticket", tok, nil, map[string]string{"family_id": fam.ID}, &t); err != nil {
		return err
	}
	conn, _, err := websocket.Dial(ctx, wsBase+"/api/v1/ws?ticket="+t.Ticket, &websocket.DialOptions{HTTPClient: noTimeout(c.hc)})
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(4 << 20)
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			return err
		}
		s.wsMsg()
	}
}

// noTimeout copies hc without its overall timeout (it would cut the long-lived WebSocket).
func noTimeout(hc *http.Client) *http.Client {
	cp := *hc
	cp.Timeout = 0
	return &cp
}
