package pmtiles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestWriter(t *testing.T) (*Writer, *os.Root, string) {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	w, err := NewWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w, root, dir
}

func finishToFile(t *testing.T, w *Writer, dir string, m Meta) *Reader {
	t.Helper()
	p := filepath.Join(dir, "out.pmtiles")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Finish(f, m); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	rf, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	r, err := NewReader(rf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func TestIDToZXYRoundTrip(t *testing.T) {
	for z := uint32(0); z <= 6; z++ {
		for x := uint32(0); x < 1<<z; x++ {
			for y := uint32(0); y < 1<<z; y++ {
				gz, gx, gy := IDToZXY(ZXYToID(z, x, y))
				if gz != z || gx != x || gy != y {
					t.Fatalf("%d/%d/%d -> %d/%d/%d", z, x, y, gz, gx, gy)
				}
			}
		}
	}
	for _, c := range [][3]uint32{{14, 8192, 5000}, {14, 16383, 16383}, {20, 1, 1048575}} {
		gz, gx, gy := IDToZXY(ZXYToID(c[0], c[1], c[2]))
		if [3]uint32{gz, gx, gy} != c {
			t.Fatalf("%v -> %d/%d/%d", c, gz, gx, gy)
		}
	}
}

func TestWriterRoundTripSmall(t *testing.T) {
	w, _, dir := newTestWriter(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(w.AddTile(ZXYToID(0, 0, 0), []byte("root")))
	must(w.AddTile(ZXYToID(1, 0, 0), []byte("same"))) // ids 1,2: identical consecutive -> one run
	must(w.AddTile(ZXYToID(1, 0, 1), []byte("same")))
	must(w.AddTile(ZXYToID(1, 1, 0), []byte("other"))) // id 4
	ref, err := w.AppendData([]byte("shared"))
	must(err)
	must(w.AddRef(ZXYToID(2, 0, 0), ref)) // id 5
	must(w.AddRef(ZXYToID(2, 3, 3), ref)) // id 15, reuses the same bytes
	if err := w.AddTile(5, []byte("x")); err == nil {
		t.Fatal("non-increasing id accepted")
	}
	if err := w.AddRef(100, Ref{}); err == nil {
		t.Fatal("empty tile accepted")
	}
	meta := Meta{TileCompression: CompressionGzip, TileType: 1, Bounds: [4]float64{3.3, 50.7, 7.2, 53.6}, CenterZoom: 6,
		Metadata: map[string]json.RawMessage{"vector_layers": json.RawMessage(`[{"id":"water"}]`), "name": json.RawMessage(`"x"`)}}
	r := finishToFile(t, w, dir, meta)
	h := r.Header
	if !h.Clustered || h.InternalCompression != CompressionGzip || h.TileCompression != CompressionGzip || h.TileType != 1 {
		t.Fatalf("header %+v", h)
	}
	if h.MinZoom != 0 || h.MaxZoom != 2 || h.CenterZoom != 6 {
		t.Fatalf("zooms %+v", h)
	}
	if h.MinLon != 3.3 || h.MinLat != 50.7 || h.MaxLon != 7.2 || h.MaxLat != 53.6 {
		t.Fatalf("bounds %+v", h)
	}
	if h.AddressedTiles != 6 || h.TileEntries != 5 || h.TileContents != 4 {
		t.Fatalf("counts %+v", h)
	}
	if h.RootOffset != HeaderLen || h.RootOffset+h.RootLength > 16384 {
		t.Fatalf("root placement %+v", h)
	}
	for id, want := range map[[3]uint32]string{
		{0, 0, 0}: "root", {1, 0, 0}: "same", {1, 0, 1}: "same", {1, 1, 0}: "other", {2, 0, 0}: "shared", {2, 3, 3}: "shared",
	} {
		got, err := r.Tile(id[0], id[1], id[2])
		if err != nil || string(got) != want {
			t.Errorf("tile %v: %q %v", id, got, err)
		}
	}
	if _, err := r.Tile(1, 1, 1); !errors.Is(err, ErrNoTile) {
		t.Errorf("missing tile: %v", err)
	}
	m := r.Metadata()
	if string(m["name"]) != `"x"` || len(m["vector_layers"]) == 0 {
		t.Errorf("metadata %v", m)
	}
}

func TestWriterManyTilesUsesLeafDirectories(t *testing.T) {
	w, _, dir := newTestWriter(t)
	type tl struct{ z, x, y uint32 }
	var order []tl
	for z := uint32(0); z <= 8; z++ {
		for x := uint32(0); x < 1<<z; x++ {
			for y := uint32(0); y < 1<<z; y++ {
				order = append(order, tl{z, x, y})
			}
		}
	}
	// Tiles must go in id order.
	byID := make(map[uint64]tl, len(order))
	ids := make([]uint64, 0, len(order))
	for _, o := range order {
		id := ZXYToID(o.z, o.x, o.y)
		byID[id] = o
		ids = append(ids, id)
	}
	sortU64(ids)
	for _, id := range ids {
		o := byID[id]
		if err := w.AddTile(id, []byte(tileBody(o.z, o.x, o.y))); err != nil {
			t.Fatal(err)
		}
	}
	r := finishToFile(t, w, dir, Meta{TileCompression: CompressionNone, TileType: 1, Bounds: [4]float64{-180, -85, 180, 85}})
	if r.Header.LeafLength == 0 {
		t.Fatalf("expected leaf directories: %+v", r.Header)
	}
	if r.Header.RootOffset+r.Header.RootLength > 16384 {
		t.Fatalf("root dir outside the first 16 KiB: %+v", r.Header)
	}
	if r.Header.MaxZoom != 8 {
		t.Fatalf("maxzoom %d", r.Header.MaxZoom)
	}
	for _, o := range order {
		got, err := r.Tile(o.z, o.x, o.y)
		want := tileBody(o.z, o.x, o.y)
		if err != nil || string(got) != want {
			t.Fatalf("tile %v: %q %v", o, got, err)
		}
	}
	// Walk visits every entry in id order, and honours pruning.
	var n int
	var last uint64
	if err := r.Walk(context.Background(), nil, func(e TileEntry) error {
		if n > 0 && e.ID <= last {
			t.Fatalf("walk out of order at %d", e.ID)
		}
		last = e.ID
		n++
		return nil
	}); err != nil || n != len(order) {
		t.Fatalf("walk visited %d of %d: %v", n, len(order), err)
	}
	lo, hi := ZXYToID(8, 0, 0), ZXYToID(8, 0, 0)+1000
	n = 0
	if err := r.Walk(context.Background(), func(a, b uint64) bool { return a < hi && b > lo }, func(e TileEntry) error {
		if e.ID+uint64(e.Run) <= lo || e.ID >= hi {
			t.Fatalf("pruned walk visited %d", e.ID)
		}
		n++
		return nil
	}); err != nil || n != 1000 {
		t.Fatalf("pruned walk: %d %v", n, err)
	}
	// Errors from visit stop the walk; a cancelled context too.
	boom := errors.New("boom")
	if err := r.Walk(context.Background(), nil, func(TileEntry) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("visit error: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.Walk(ctx, nil, func(TileEntry) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

// tileBody makes tiles of varying length so the directory does not compress to nothing.
func tileBody(z, x, y uint32) string {
	h := ZXYToID(z, x, y) * 0x9E3779B97F4A7C15
	h ^= h >> 29
	h *= 0xBF58476D1CE4E5B9
	h ^= h >> 32
	return fmt.Sprintf("tile %d/%d/%d ", z, x, y) + strings.Repeat("p", int(h%150))
}

func sortU64(a []uint64) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

func TestWriterEmptyAndScratch(t *testing.T) {
	w, root, dir := newTestWriter(t)
	var buf bytes.Buffer
	if err := w.Finish(&buf, Meta{Bounds: [4]float64{0, 0, 1, 1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseHeader(buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	// Finish closes the writer and removes the scratch file.
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		t.Errorf("leftover %s", e.Name())
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	w2, err := NewWriter(root)
	if err != nil {
		t.Fatal(err)
	}
	_ = w2.Close()
}

func TestReadData(t *testing.T) {
	r := openFixture(t, fixOpts{})
	b, err := r.ReadData(0, 2)
	if err != nil || len(b) != 2 {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := r.ReadData(r.Header.DataLength, 1); !errors.Is(err, ErrFormat) {
		t.Fatalf("beyond data: %v", err)
	}
}

func serveFile(t *testing.T, path string, hook func(w http.ResponseWriter, r *http.Request) bool) *httptest.Server {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hook != nil && hook(w, r) {
			return
		}
		http.ServeContent(w, r, "x.pmtiles", time.Time{}, bytes.NewReader(raw))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHTTPReader(t *testing.T) {
	p := filepath.Join(t.TempDir(), "t.pmtiles")
	buildFixture(t, p, fixtureTiles(), fixOpts{gzipDirs: true, leafFrom: 3, meta: `{"name":"remote"}`})
	var fails, reqs atomic.Int32
	srv := serveFile(t, p, func(w http.ResponseWriter, r *http.Request) bool {
		reqs.Add(1)
		if fails.Add(-1) >= 0 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return true
		}
		return false
	})
	fails.Store(2) // two transient failures, then success
	r, err := OpenHTTP(context.Background(), srv.URL, HTTPOptions{Backoff: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if string(r.Metadata()["name"]) != `"remote"` {
		t.Fatalf("metadata %v", r.Metadata())
	}
	got, err := r.Tile(2, 3, 3)
	if err != nil || string(got) != "bb" {
		t.Fatalf("tile %q %v", got, err)
	}
	if reqs.Load() < 4 {
		t.Fatalf("expected retries, saw %d requests", reqs.Load())
	}
}

func TestHTTPReaderErrors(t *testing.T) {
	ctx := context.Background()
	for name, h := range map[string]http.HandlerFunc{
		"404":     func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) },
		"500":     func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "x", 500) },
		"norange": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 5000)) }, // 200 but garbage
		"short": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Range", "bytes 0-1/2")
			w.WriteHeader(206)
			_, _ = w.Write([]byte("PM"))
		},
	} {
		srv := httptest.NewServer(h)
		_, err := OpenHTTP(ctx, srv.URL, HTTPOptions{Retries: 1, Backoff: time.Millisecond})
		srv.Close()
		if err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	// 200 for offset > 0 (server ignores Range) is refused rather than misread.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 5000)) }))
	defer srv.Close()
	s := NewHTTPSource(ctx, srv.URL, HTTPOptions{Retries: -1})
	if _, err := s.ReadAt(make([]byte, 10), 100); err == nil {
		t.Error("200 at offset > 0 accepted")
	}
	if n, err := s.ReadAt(nil, 0); n != 0 || err != nil {
		t.Errorf("empty read: %d %v", n, err)
	}
	// Unreachable server.
	dead := httptest.NewServer(nil)
	u := dead.URL
	dead.Close()
	if _, err := NewHTTPSource(ctx, u, HTTPOptions{Retries: -1}).ReadAt(make([]byte, 4), 0); err == nil {
		t.Error("dead server accepted")
	}
	// Cancelled context stops retries promptly.
	cctx, cancel := context.WithCancel(ctx)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "x", 503) }))
	defer slow.Close()
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := NewHTTPSource(cctx, slow.URL, HTTPOptions{Retries: 10, Backoff: time.Minute}).ReadAt(make([]byte, 4), 0)
	if !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
		t.Errorf("cancel: %v after %v", err, time.Since(start))
	}
}
