package privatemap

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/pmtiles"
)

const planetMaxZ = 7

// tileBody is the content of tile z/x/y in the fixture planet; some tiles are "ocean" (shared).
func tileBody(z, x, y uint32) string {
	if isOcean(z, x, y) {
		return "ocean-tile-shared-content"
	}
	h := pmtiles.ZXYToID(z, x, y) * 0x9E3779B97F4A7C15
	h ^= h >> 29
	h *= 0xBF58476D1CE4E5B9
	h ^= h >> 32
	return fmt.Sprintf("tile %d/%d/%d ", z, x, y) + strings.Repeat("p", int(h%150))
}

func isOcean(z, x, y uint32) bool { return z >= 4 && (x*7+y*3)%5 == 0 }

var (
	planetOnce  sync.Once
	planetBytes []byte
)

// planet returns a PMTiles archive with every tile of zooms 0..planetMaxZ (21845 tiles, leaf
// directories, deduplicated ocean tiles, gzip directories, vector_layers + bounds metadata).
func planet(t testing.TB) []byte {
	t.Helper()
	planetOnce.Do(func() {
		dir, err := os.MkdirTemp("", "planet")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		w, err := pmtiles.NewWriter(root)
		if err != nil {
			t.Fatal(err)
		}
		defer w.Close()
		type tl struct{ z, x, y uint32 }
		byID := map[uint64]tl{}
		var ids []uint64
		for z := uint32(0); z <= planetMaxZ; z++ {
			for x := uint32(0); x < 1<<z; x++ {
				for y := uint32(0); y < 1<<z; y++ {
					id := pmtiles.ZXYToID(z, x, y)
					byID[id] = tl{z, x, y}
					ids = append(ids, id)
				}
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		ocean, err := w.AppendData([]byte(tileBody(4, 0, 0)))
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			o := byID[id]
			if isOcean(o.z, o.x, o.y) {
				err = w.AddRef(id, ocean)
			} else {
				err = w.AddTile(id, []byte(tileBody(o.z, o.x, o.y)))
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		var buf bytes.Buffer
		err = w.Finish(&buf, pmtiles.Meta{
			TileCompression: pmtiles.CompressionNone, TileType: 1, Bounds: [4]float64{-180, -85, 180, 85}, CenterZoom: 2,
			Metadata: map[string]json.RawMessage{"vector_layers": json.RawMessage(`[{"id":"water"}]`), "bounds": json.RawMessage(`[-180,-85,180,85]`), "name": json.RawMessage(`"planet"`)},
		})
		if err != nil {
			t.Fatal(err)
		}
		planetBytes = buf.Bytes()
	})
	return planetBytes
}

// planetServer serves the fixture with Range support and counts data-section requests.
type planetServer struct {
	*httptest.Server
	dataReqs atomic.Int32
	dataOff  uint64
	// hook runs for data requests before serving; return true when it wrote the response.
	hook func(w http.ResponseWriter, r *http.Request, n int32) bool
}

func newPlanetServer(t *testing.T, data []byte) *planetServer {
	t.Helper()
	h, err := pmtiles.ParseHeader(data)
	if err != nil {
		t.Fatal(err)
	}
	ps := &planetServer{dataOff: h.DataOffset}
	ps.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rng, ok := strings.CutPrefix(r.Header.Get("Range"), "bytes="); ok {
			from, _, _ := strings.Cut(rng, "-")
			if start, err := strconv.ParseUint(from, 10, 64); err == nil && start >= ps.dataOff {
				n := ps.dataReqs.Add(1)
				if ps.hook != nil && ps.hook(w, r, n) {
					return
				}
			}
		}
		http.ServeContent(w, r, "p.pmtiles", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(ps.Close)
	return ps
}

// tileIntersects is an independent check (Web Mercator tile bounds vs bbox, open overlap).
func tileIntersects(z, x, y uint32, b [4]float64) bool {
	n := math.Ldexp(1, int(z))
	lon := func(x float64) float64 { return x/n*360 - 180 }
	lat := func(y float64) float64 { return math.Atan(math.Sinh(math.Pi*(1-2*y/n))) * 180 / math.Pi }
	w, e := lon(float64(x)), lon(float64(x)+1)
	nn, s := lat(float64(y)), lat(float64(y)+1)
	return w < b[2] && e > b[0] && s < b[3] && nn > b[1]
}

func openOut(t *testing.T, path string) *pmtiles.Reader {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := pmtiles.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

func writeFile(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}
