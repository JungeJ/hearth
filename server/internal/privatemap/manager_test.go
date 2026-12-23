package privatemap

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func init() { glyphBackoff = time.Millisecond }

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// fontServer answers every glyph request; fail makes paths containing the substring return 404.
func fontServer(t *testing.T, fail string) (*httptest.Server, *sync.Map) {
	t.Helper()
	seen := &sync.Map{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.URL.EscapedPath(), true)
		if fail != "" && strings.Contains(r.URL.Path, fail) {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("glyphs:" + r.URL.Path))
	}))
	t.Cleanup(srv.Close)
	return srv, seen
}

func newMgr(t *testing.T, build, fonts string, hook ExtractFunc) (*Manager, string) {
	t.Helper()
	data := t.TempDir()
	m := NewManager(Config{DataDir: data, BuildURL: build, FontsURL: fonts, Log: quietLog(), Extract: hook,
		DiskFree: func(string) (uint64, error) { return 1 << 50, nil },
		Now:      func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC) }})
	t.Cleanup(m.Close)
	return m, filepath.Join(data, "maps")
}

func waitState(t *testing.T, m *Manager, states ...string) Job {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		j := m.Status()
		for _, s := range states {
			if j.State == s {
				return j
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %v, at %+v", states, m.Status())
	return Job{}
}

func TestManagerFullJob(t *testing.T) {
	ps := newPlanetServer(t, planet(t))
	fs, seen := fontServer(t, "")
	m, maps := newMgr(t, ps.URL, fs.URL, nil)
	if j := m.Status(); j.State != StateIdle || j.Areas == nil || len(j.Areas) != 0 || j.StartedAt != nil {
		t.Fatalf("initial %+v", j)
	}
	if _, ok := m.Current(); ok || m.Size() != 0 {
		t.Fatal("no map expected yet")
	}
	if err := m.Start([]string{"netherlands", "belgium", "netherlands"}); err != nil {
		t.Fatal(err)
	}
	if j := m.Status(); j.StartedAt == nil || !j.StartedAt.Equal(time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("started %+v", j)
	}
	j := waitState(t, m, StateDone, StateFailed)
	if j.State != StateDone || j.Error != "" || j.TotalBytes == 0 || j.DoneBytes != j.TotalBytes || len(j.Areas) != 2 || j.Areas[0] != "netherlands" || j.Areas[1] != "belgium" {
		t.Fatalf("job %+v", j)
	}
	info, ok := m.Current()
	if !ok || len(info.Areas) != 2 || info.Build == "" {
		t.Fatalf("info %+v", info)
	}
	if info.UpdatedAt.IsZero() || m.Size() == 0 {
		t.Fatalf("info %+v size %d", info, m.Size())
	}
	r := openOut(t, filepath.Join(maps, MapFile))
	if got, err := r.Tile(3, 4, 2); err != nil || string(got) != tileBody(3, 4, 2) {
		t.Fatalf("tile %q %v", got, err)
	}
	for _, f := range FontNames {
		for _, rng := range GlyphRanges {
			b, err := os.ReadFile(filepath.Join(maps, FontsDir, f, rng+".pbf"))
			if err != nil || !strings.HasPrefix(string(b), "glyphs:/"+f+"/"+rng) {
				t.Fatalf("glyph %s %s: %q %v", f, rng, b, err)
			}
		}
	}
	if _, ok := seen.Load("/Noto%20Sans%20Regular/0-255.pbf"); !ok {
		t.Fatal("font url not escaped as expected")
	}
	names := dirNames(t, maps)
	if len(names) != 3 {
		t.Fatalf("maps dir has %v", names)
	}
	// A second job replaces the map (areas change) and the state machine allows it from done.
	if err := m.Start([]string{"luxembourg"}); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, StateDone)
	if info, _ := m.Current(); len(info.Areas) != 1 || info.Areas[0] != "luxembourg" {
		t.Fatalf("info %+v", info)
	}
	// Delete removes everything and resets the state.
	if err := m.Delete(); err != nil {
		t.Fatal(err)
	}
	if names := dirNames(t, maps); len(names) != 0 {
		t.Fatalf("after delete: %v", names)
	}
	if j := m.Status(); j.State != StateIdle {
		t.Fatalf("after delete %+v", j)
	}
	if err := m.Delete(); err != nil { // deleting nothing is fine
		t.Fatal(err)
	}
}

func blockingHook(started chan<- struct{}) ExtractFunc {
	return func(ctx context.Context, _ string, _ [][4]float64, _ int, _ string, progress func(int64, int64)) error {
		progress(10, 100)
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}
}

func TestManagerBusyCancelAndDelete(t *testing.T) {
	started := make(chan struct{}, 1)
	m, _ := newMgr(t, "https://example.invalid/b.pmtiles", "", blockingHook(started))
	if err := m.Start(nil); !errors.Is(err, ErrNoAreas) {
		t.Fatalf("empty: %v", err)
	}
	if err := m.Start([]string{"atlantis"}); !errors.Is(err, ErrUnknownArea) {
		t.Fatalf("unknown: %v", err)
	}
	if m.Cancel() {
		t.Fatal("cancel with nothing running")
	}
	if err := m.Start([]string{"netherlands"}); err != nil {
		t.Fatal(err)
	}
	<-started
	if err := m.Start([]string{"belgium"}); !errors.Is(err, ErrBusy) {
		t.Fatalf("busy: %v", err)
	}
	if err := m.Delete(); !errors.Is(err, ErrBusy) {
		t.Fatalf("delete while running: %v", err)
	}
	if j := m.Status(); j.State != StateRunning || j.DoneBytes != 10 || j.TotalBytes != 100 {
		t.Fatalf("running %+v", j)
	}
	if !m.Cancel() {
		t.Fatal("cancel should report a running job")
	}
	if j := m.Status(); j.State != StateIdle || j.Error != "" || len(j.Areas) != 0 {
		t.Fatalf("after cancel %+v", j)
	}
}

func TestManagerFailureKeepsOldMapAndReportsFriendlyError(t *testing.T) {
	var fail error
	hook := func(_ context.Context, _ string, _ [][4]float64, _ int, out string, _ func(int64, int64)) error {
		if fail != nil {
			return fail
		}
		return os.WriteFile(out, []byte("new map"), 0o600)
	}
	m, maps := newMgr(t, "https://example.invalid/b.pmtiles", "", hook)
	writeFile(t, filepath.Join(maps, MapFile), "old map")
	writeFile(t, filepath.Join(maps, InfoFile), `{"areas":["denmark"],"build":"20260101","updated_at":"2026-01-01T00:00:00Z"}`)
	for _, c := range []struct {
		err  error
		want string
		deny string
	}{
		{errors.New("boom happened"), "Boom happened", ""},
		{&fs.PathError{Op: "write", Path: "/secret/data/maps/x", Err: syscall.ENOSPC}, "Could not write the map: no space left on device", "/secret"},
		{&url.Error{Op: "Get", URL: "https://secret.example/x", Err: errors.New("connection refused")}, "Could not reach the map source: connection refused", "secret"},
		{errors.New(""), "The download failed", ""},
		{errors.New(strings.Repeat("x", 500)), "", ""},
	} {
		fail = c.err
		if err := m.Start([]string{"netherlands"}); err != nil {
			t.Fatal(err)
		}
		j := waitState(t, m, StateFailed, StateDone)
		if j.State != StateFailed || (c.want != "" && j.Error != c.want) || len(j.Error) > 201 || (c.deny != "" && strings.Contains(j.Error, c.deny)) {
			t.Fatalf("%+v want %q", j, c.want)
		}
		if b, _ := os.ReadFile(filepath.Join(maps, MapFile)); string(b) != "old map" {
			t.Fatalf("old map replaced: %q", b)
		}
	}
	if info, ok := m.Current(); !ok || info.Build != "20260101" {
		t.Fatalf("record changed: %+v", info)
	}
	// After a failure the next job can run and succeed (fonts disabled here: point at a server).
	fs, _ := fontServer(t, "")
	m.cfg.FontsURL = fs.URL
	fail = nil
	if err := m.Start([]string{"netherlands"}); err != nil {
		t.Fatal(err)
	}
	if j := waitState(t, m, StateDone, StateFailed); j.State != StateDone {
		t.Fatalf("%+v", j)
	}
	if b, _ := os.ReadFile(filepath.Join(maps, MapFile)); string(b) != "new map" {
		t.Fatalf("map %q", b)
	}
}

func TestManagerFontFailureKeepsEverythingOld(t *testing.T) {
	ps := newPlanetServer(t, planet(t))
	fs, _ := fontServer(t, "Italic")
	m, maps := newMgr(t, ps.URL, fs.URL, nil)
	writeFile(t, filepath.Join(maps, MapFile), "old map")
	writeFile(t, filepath.Join(maps, FontsDir, "Old Font", "0-255.pbf"), "old glyphs")
	if err := m.Start([]string{"netherlands"}); err != nil {
		t.Fatal(err)
	}
	j := waitState(t, m, StateFailed, StateDone)
	if j.State != StateFailed || !strings.Contains(j.Error, "HTTP 404") {
		t.Fatalf("%+v", j)
	}
	if b, _ := os.ReadFile(filepath.Join(maps, MapFile)); string(b) != "old map" {
		t.Fatalf("map %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(maps, FontsDir, "Old Font", "0-255.pbf")); string(b) != "old glyphs" {
		t.Fatalf("fonts %q", b)
	}
	if names := dirNames(t, maps); len(names) != 2 {
		t.Fatalf("leftovers %v", names)
	}
}

func TestManagerBuildNotFound(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	m, _ := newMgr(t, srv.URL, "", nil)
	if err := m.Start([]string{"netherlands"}); err != nil {
		t.Fatal(err)
	}
	j := waitState(t, m, StateFailed)
	if !strings.Contains(j.Error, "No recent map build") {
		t.Fatalf("%+v", j)
	}
}

func TestManagerStartupCleansLeftovers(t *testing.T) {
	data := t.TempDir()
	maps := filepath.Join(data, "maps")
	for _, n := range []string{"private.pmtiles.part", "private-new.pmtiles", "pmtiles-data-abc.tmp", "fonts.new/x/0-255.pbf", "fonts.old/Noto/0-255.pbf", "private.pmtiles"} {
		writeFile(t, filepath.Join(maps, n), "x")
	}
	m := NewManager(Config{DataDir: data, Log: quietLog()})
	defer m.Close()
	got := dirNames(t, maps)
	if len(got) != 2 || got[0] != "fonts" || got[1] != "private.pmtiles" {
		t.Fatalf("after cleanup: %v", got)
	}
	if b, err := os.ReadFile(filepath.Join(maps, "fonts", "Noto", "0-255.pbf")); err != nil || string(b) != "x" {
		t.Fatalf("old fonts not restored: %q %v", b, err)
	}
	// Defaults are applied.
	if m.cfg.BuildURL != DefaultBuildURL || m.cfg.FontsURL != DefaultFontsURL {
		t.Fatalf("defaults %+v", m.cfg)
	}
	// No maps dir at all is fine.
	m2 := NewManager(Config{DataDir: t.TempDir()})
	m2.Close()
	if _, ok := m2.Current(); ok {
		t.Fatal("unexpected record")
	}
	if err := m2.Delete(); err != nil {
		t.Fatal(err)
	}
}

func TestManagerCloseStopsJob(t *testing.T) {
	started := make(chan struct{}, 1)
	m, maps := newMgr(t, "https://example.invalid/b.pmtiles", "", blockingHook(started))
	if err := m.Start([]string{"netherlands"}); err != nil {
		t.Fatal(err)
	}
	<-started
	m.Close()
	if names := dirNames(t, maps); len(names) != 0 {
		t.Fatalf("leftovers %v", names)
	}
}

func TestManagerRecordCorrupt(t *testing.T) {
	m, maps := newMgr(t, "", "", nil)
	writeFile(t, filepath.Join(maps, InfoFile), "not json")
	if _, ok := m.Current(); ok {
		t.Fatal("corrupt record accepted")
	}
	writeFile(t, filepath.Join(maps, InfoFile), `{"build":"x"}`)
	if in, ok := m.Current(); !ok || in.Areas == nil {
		t.Fatalf("%+v %v", in, ok)
	}
	if err := os.Mkdir(filepath.Join(maps, MapFile), 0o750); err != nil {
		t.Fatal(err)
	}
	if m.Size() != 0 {
		t.Fatal("directory counted as map")
	}
}

func TestStartRefusesWhenDiskTooSmall(t *testing.T) {
	data := t.TempDir()
	m := NewManager(Config{DataDir: data, Log: quietLog(),
		DiskFree: func(string) (uint64, error) { return 2 << 30, nil }}) // netherlands: 2*785 MB + 1 GiB > 2 GiB
	t.Cleanup(m.Close)
	if err := m.Start([]string{"netherlands"}); !errors.Is(err, ErrInsufficientStorage) {
		t.Fatalf("want ErrInsufficientStorage, got %v", err)
	}
	if m.Status().State != StateIdle {
		t.Fatalf("no job may start: %+v", m.Status())
	}
	if err := m.Start([]string{"luxembourg"}); errors.Is(err, ErrInsufficientStorage) {
		t.Fatalf("small area fits in 2 GiB: %v", err)
	}
	m.Cancel()
}

func TestRunningDownloadAbortsWhenDiskFills(t *testing.T) {
	var calls int
	var mu sync.Mutex
	hook := func(ctx context.Context, _ string, _ [][4]float64, _ int, _ string, progress func(done, total int64)) error {
		progress(1, 100) // the first progress report sees the disk nearly full
		<-ctx.Done()
		return ctx.Err()
	}
	ps := newPlanetServer(t, planet(t))
	m, _ := newMgr(t, ps.URL, "", hook)
	m.cfg.DiskFree = func(string) (uint64, error) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls == 1 {
			return 1 << 50, nil // the check at Start
		}
		return 100 << 20, nil // 100 MB left
	}
	if err := m.Start([]string{"luxembourg"}); err != nil {
		t.Fatal(err)
	}
	j := waitState(t, m, StateFailed, StateIdle, StateDone)
	if j.State != StateFailed || !strings.Contains(j.Error, "disk is almost full") {
		t.Fatalf("want failed with disk message, got %+v", j)
	}
}
