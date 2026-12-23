package privatemap

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/pmtiles"
)

var (
	nlBox   = [4]float64{3.3, 50.74, 7.25, 53.6}
	westBox = [4]float64{-9.35, 35.9, -1.2, 43.85}
	fast    = Options{Backoff: time.Millisecond}
)

func TestExtractBBoxSelection(t *testing.T) {
	data := planet(t)
	srv := newPlanetServer(t, data)
	const maxZ = 5
	for name, boxes := range map[string][][4]float64{
		"single":   {nlBox},
		"two":      {nlBox, westBox},
		"overlap":  {nlBox, {5, 52, 9, 55}},
		"tiny":     {{4.89, 52.37, 4.9, 52.38}},
		"dateline": {{170.5, -20, 179.9, 20}},
	} {
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "private.pmtiles")
			var calls [][2]int64
			err := ExtractWith(context.Background(), fast, srv.URL, boxes, maxZ, out, func(d, tot int64) { calls = append(calls, [2]int64{d, tot}) })
			if err != nil {
				t.Fatal(err)
			}
			r := openOut(t, out)
			h := r.Header
			if !h.Clustered || h.MinZoom != 0 || h.MaxZoom != maxZ || h.TileType != 1 || h.TileCompression != pmtiles.CompressionNone {
				t.Fatalf("header %+v", h)
			}
			u := unionBounds(boxes)
			if h.MinLon != u[0] || h.MinLat != u[1] || h.MaxLon != u[2] || h.MaxLat != u[3] {
				t.Fatalf("bounds %+v want %v", h, u)
			}
			present := 0
			for z := uint32(0); z <= planetMaxZ; z++ {
				for x := uint32(0); x < 1<<z; x++ {
					for y := uint32(0); y < 1<<z; y++ {
						want := false
						if z <= maxZ {
							for _, b := range boxes {
								want = want || tileIntersects(z, x, y, b)
							}
						}
						got, err := r.Tile(z, x, y)
						switch {
						case want && (err != nil || string(got) != tileBody(z, x, y)):
							t.Fatalf("tile %d/%d/%d missing or wrong: %q %v", z, x, y, got, err)
						case !want && !errors.Is(err, pmtiles.ErrNoTile):
							t.Fatalf("tile %d/%d/%d should be absent: %q %v", z, x, y, got, err)
						}
						if want {
							present++
						}
					}
				}
			}
			if uint64(present) != h.AddressedTiles {
				t.Fatalf("addressed %d, present %d", h.AddressedTiles, present)
			}
			m := r.Metadata()
			if string(m["name"]) != `"planet"` || string(m["vector_layers"]) != `[{"id":"water"}]` {
				t.Fatalf("metadata %v", m)
			}
			if got, want := string(m["bounds"]), boundsJSON(u); got != want {
				t.Fatalf("metadata bounds %s want %s", got, want)
			}
			// Progress: starts at (0,total), never decreases, ends at (total,total).
			if len(calls) < 2 || calls[0][0] != 0 || calls[0][1] == 0 {
				t.Fatalf("progress %v", calls)
			}
			last := calls[len(calls)-1]
			if last[0] != last[1] {
				t.Fatalf("progress end %v", last)
			}
			for i := 1; i < len(calls); i++ {
				if calls[i][0] < calls[i-1][0] || calls[i][1] != calls[0][1] {
					t.Fatalf("progress not monotonic: %v", calls)
				}
			}
			est, err := EstimateWith(context.Background(), fast, srv.URL, boxes, maxZ)
			if err != nil || est != last[1] {
				t.Fatalf("estimate %d %v, total %d", est, err, last[1])
			}
			if names := dirNames(t, filepath.Dir(out)); len(names) != 1 {
				t.Fatalf("leftover files %v", names)
			}
		})
	}
}

func boundsJSON(b [4]float64) string {
	raw, _ := json.Marshal(b)
	return string(raw)
}

func TestExtractDeduplicatesSharedTiles(t *testing.T) {
	srv := newPlanetServer(t, planet(t))
	out := filepath.Join(t.TempDir(), "o.pmtiles")
	if err := ExtractWith(context.Background(), fast, srv.URL, [][4]float64{{-60, -60, 60, 60}}, 6, out, nil); err != nil {
		t.Fatal(err)
	}
	r := openOut(t, out)
	if r.Header.TileContents >= r.Header.TileEntries {
		t.Fatalf("ocean tiles were not shared: %+v", r.Header)
	}
	// The shared ocean tile is stored once, so the data section is smaller than one copy per tile.
	if r.Header.TileContents >= r.Header.AddressedTiles {
		t.Fatalf("no sharing: %+v", r.Header)
	}
}

func TestExtractRangeMerging(t *testing.T) {
	data := planet(t)
	boxes := [][4]float64{{-60, -60, 60, 60}}
	run := func(o Options) int32 {
		srv := newPlanetServer(t, data)
		out := filepath.Join(t.TempDir(), "o.pmtiles")
		if err := ExtractWith(context.Background(), o, srv.URL, boxes, 7, out, nil); err != nil {
			t.Fatal(err)
		}
		return srv.dataReqs.Load()
	}
	merged := run(fast)
	unmerged := run(Options{Backoff: time.Millisecond, MaxGap: 1, MaxChunk: 1})
	if merged > 2 {
		t.Errorf("default options should merge into one or two ranges, got %d", merged)
	}
	if unmerged < 50 || unmerged <= merged {
		t.Errorf("tiny chunk limits should split into many requests: %d vs %d", unmerged, merged)
	}
	mid := run(Options{Backoff: time.Millisecond, MaxGap: 200, MaxChunk: 64 << 10})
	if mid <= merged || mid >= unmerged {
		t.Errorf("mid options: %d (merged %d, unmerged %d)", mid, merged, unmerged)
	}
}

func TestExtractRetriesTransientErrors(t *testing.T) {
	srv := newPlanetServer(t, planet(t))
	srv.hook = func(w http.ResponseWriter, _ *http.Request, n int32) bool {
		if n <= 2 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return true
		}
		return false
	}
	out := filepath.Join(t.TempDir(), "o.pmtiles")
	if err := ExtractWith(context.Background(), fast, srv.URL, [][4]float64{nlBox}, 4, out, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
}

func TestExtractFailureKeepsOldMap(t *testing.T) {
	srv := newPlanetServer(t, planet(t))
	srv.hook = func(w http.ResponseWriter, _ *http.Request, _ int32) bool {
		http.Error(w, "down", http.StatusInternalServerError)
		return true
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "private.pmtiles")
	writeFile(t, out, "old map")
	err := ExtractWith(context.Background(), Options{Backoff: time.Millisecond, Retries: 1}, srv.URL, [][4]float64{nlBox}, 4, out, nil)
	if err == nil {
		t.Fatal("expected failure")
	}
	if b, _ := os.ReadFile(out); string(b) != "old map" {
		t.Fatalf("old map replaced: %q", b)
	}
	if names := dirNames(t, dir); len(names) != 1 {
		t.Fatalf("leftovers %v", names)
	}
}

func TestExtractCancelMidway(t *testing.T) {
	srv := newPlanetServer(t, planet(t))
	var started atomic.Int32
	release := make(chan struct{})
	srv.hook = func(w http.ResponseWriter, r *http.Request, _ int32) bool {
		started.Add(1)
		select {
		case <-release:
		case <-r.Context().Done():
		}
		return false
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "private.pmtiles")
	writeFile(t, out, "old map")
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	errc := make(chan error, 1)
	go func() {
		errc <- ExtractWith(ctx, Options{Backoff: time.Millisecond, MaxGap: 1, MaxChunk: 1}, srv.URL, [][4]float64{nlBox, westBox}, 6, out, func(d, _ int64) {})
	}()
	for started.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	once.Do(cancel)
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the extraction")
	}
	close(release)
	if b, _ := os.ReadFile(out); string(b) != "old map" {
		t.Fatalf("old map replaced: %q", b)
	}
	if names := dirNames(t, dir); len(names) != 1 {
		t.Fatalf("leftovers %v", names)
	}
}

func TestExtractCancelFromProgress(t *testing.T) {
	srv := newPlanetServer(t, planet(t))
	dir := t.TempDir()
	out := filepath.Join(dir, "private.pmtiles")
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	err := ExtractWith(ctx, Options{Backoff: time.Millisecond, MaxGap: 1, MaxChunk: 1}, srv.URL, [][4]float64{nlBox}, 6, out, func(d, _ int64) {
		if n++; n == 3 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if names := dirNames(t, dir); len(names) != 0 {
		t.Fatalf("leftovers %v", names)
	}
}

func TestExtractRejects(t *testing.T) {
	data := append([]byte(nil), planet(t)...)
	srv := newPlanetServer(t, data)
	dir := t.TempDir()
	out := filepath.Join(dir, "o.pmtiles")
	for name, boxes := range map[string][][4]float64{
		"none":     nil,
		"inverted": {{7, 53, 3, 50}},
		"offworld": {{-200, 0, 10, 10}},
	} {
		if err := ExtractWith(context.Background(), fast, srv.URL, boxes, 4, out, nil); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if _, err := neededIDs([][4]float64{{-180, -85, 180, 85}}, 14); !errors.Is(err, ErrTooLarge) {
		t.Errorf("world at z14: %v", err)
	}
	// A source that is not clustered, a missing source, a bad output directory.
	data[96] = 0
	srv2 := newPlanetServer(t, data)
	if err := ExtractWith(context.Background(), fast, srv2.URL, [][4]float64{nlBox}, 4, out, nil); err == nil {
		t.Error("unclustered source accepted")
	}
	if err := ExtractWith(context.Background(), Options{Retries: -1}, srv.URL+"/x", [][4]float64{nlBox}, 4, filepath.Join(dir, "nodir", "o.pmtiles"), nil); err == nil {
		t.Error("missing output dir accepted")
	}
	if _, err := EstimateWith(context.Background(), Options{Retries: -1}, "http://127.0.0.1:1/x.pmtiles", [][4]float64{nlBox}, 4); err == nil {
		t.Error("dead source accepted")
	}
	if names := dirNames(t, dir); len(names) != 0 {
		t.Fatalf("leftovers %v", names)
	}
}

func TestEstimateDefaults(t *testing.T) {
	srv := newPlanetServer(t, planet(t))
	n, err := Estimate(context.Background(), srv.URL, [][4]float64{nlBox}, 3)
	if err != nil || n <= 0 {
		t.Fatalf("%d %v", n, err)
	}
	out := filepath.Join(t.TempDir(), "o.pmtiles")
	if err := Extract(context.Background(), srv.URL, [][4]float64{nlBox}, 3, out, nil); err != nil {
		t.Fatal(err)
	}
}

func TestTileRangeAndIDs(t *testing.T) {
	x0, x1, y0, y1 := tileRange(0, [4]float64{-180, -90, 180, 90})
	if x0 != 0 || x1 != 0 || y0 != 0 || y1 != 0 {
		t.Fatalf("z0 %d %d %d %d", x0, x1, y0, y1)
	}
	x0, x1, y0, y1 = tileRange(14, [4]float64{4.89, 52.37, 4.9, 52.38})
	if x0 > x1 || y0 > y1 || x1-x0 > 2 || y1-y0 > 2 {
		t.Fatalf("z14 %d %d %d %d", x0, x1, y0, y1)
	}
	ids, err := neededIDs([][4]float64{nlBox, nlBox}, 3)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(ids); i++ {
		if ids[i] <= ids[i-1] {
			t.Fatal("ids not strictly increasing")
		}
	}
}
