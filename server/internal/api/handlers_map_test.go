package api

import (
	"bytes"
	"encoding/binary"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JungeJ/hearth/server/internal/pmtiles"
)

// writeTinyPMTiles writes a minimal valid archive: one gzip-flagged tile at z0 (root directory only).
func writeTinyPMTiles(t *testing.T, path string, tile []byte) {
	t.Helper()
	dir := binary.AppendUvarint(nil, 1) // count
	dir = binary.AppendUvarint(dir, 0)  // tile id 0 (0/0/0)
	dir = binary.AppendUvarint(dir, 1)  // run length
	dir = binary.AppendUvarint(dir, uint64(len(tile)))
	dir = binary.AppendUvarint(dir, 1) // offset 0 (+1)
	meta := []byte(`{"vector_layers":[{"id":"water","fields":{}}]}`)
	h := make([]byte, pmtiles.HeaderLen)
	copy(h, "PMTiles")
	h[7] = 3
	put := func(o int, v uint64) { binary.LittleEndian.PutUint64(h[o:], v) }
	rootOff := uint64(pmtiles.HeaderLen)
	metaOff := rootOff + uint64(len(dir))
	dataOff := metaOff + uint64(len(meta))
	put(8, rootOff)
	put(16, uint64(len(dir)))
	put(24, metaOff)
	put(32, uint64(len(meta)))
	put(56, dataOff)
	put(64, uint64(len(tile)))
	h[97], h[98], h[99], h[100], h[101] = pmtiles.CompressionNone, pmtiles.CompressionGzip, 1, 0, 5
	pi := func(o int, deg float64) { binary.LittleEndian.PutUint32(h[o:], uint32(int32(deg*1e7))) } //nolint:gosec // test
	pi(102, 3.0)
	pi(106, 50.5)
	pi(110, 7.5)
	pi(114, 53.5)
	h[118] = 6
	pi(119, 5.0)
	pi(123, 52.0)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Join([][]byte{h, dir, meta, tile}, nil), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPrivateMapNoFile(t *testing.T) {
	e := newEnv(t)
	u := e.register("mapper")
	e.expect(http.StatusCreated, "POST", "/api/v1/families", u.AccessToken, map[string]string{"name": "Maps"})
	cfg := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/config", "", nil))
	pm := cfg["private_map"].(map[string]any)
	if pm["available"] != false || pm["bounds"] != nil || pm["updated_at"] != nil {
		t.Fatalf("private_map: %v", pm)
	}
	e.expect(http.StatusNotFound, "GET", "/map/private/tiles.json", u.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/map/private/0/0/0.pbf", u.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/map/private/fonts/Noto%20Sans%20Regular/0-255.pbf", u.AccessToken, nil)
}

func TestPrivateMapRequiresAuth(t *testing.T) {
	e := newEnv(t)
	writeTinyPMTiles(t, filepath.Join(e.api.cfg.DataDir, "maps", "private.pmtiles"), []byte("tile"))
	for _, p := range []string{"/map/private/tiles.json", "/map/private/0/0/0.pbf", "/map/private/fonts/A/0-255.pbf"} {
		e.expect(http.StatusUnauthorized, "GET", p, "", nil)
		e.expect(http.StatusUnauthorized, "GET", p, "garbage", nil)
	}
}

func TestPrivateMapServing(t *testing.T) {
	e := newEnv(t)
	e.api.cfg.BaseURL = "https://hearth.example.org/"
	u := e.register("mapper")
	e.expect(http.StatusCreated, "POST", "/api/v1/families", u.AccessToken, map[string]string{"name": "Maps"})
	data := e.api.cfg.DataDir
	writeTinyPMTiles(t, filepath.Join(data, "maps", "private.pmtiles"), []byte("tile-bytes"))

	cfg := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/config", "", nil))
	pm := cfg["private_map"].(map[string]any)
	b := pm["bounds"].([]any)
	if pm["available"] != true || len(b) != 4 || b[0] != 3.0 || b[3] != 53.5 || pm["updated_at"] == nil {
		t.Fatalf("private_map: %v", pm)
	}

	tj := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/map/private/tiles.json", u.AccessToken, nil))
	tiles := tj["tiles"].([]any)
	if tj["tilejson"] != "3.0.0" || !strings.HasPrefix(tiles[0].(string), "https://hearth.example.org/map/private/{z}/{x}/{y}.pbf?v=") ||
		tj["minzoom"] != 0.0 || tj["maxzoom"] != 5.0 || tj["vector_layers"] == nil {
		t.Fatalf("tilejson: %v", tj)
	}

	resp, raw := e.do("GET", "/map/private/0/0/0.pbf", u.AccessToken, nil, map[string]string{"Accept-Encoding": "gzip"})
	if resp.StatusCode != 200 || string(raw) != "tile-bytes" {
		t.Fatalf("tile: %d %q", resp.StatusCode, raw)
	}
	if resp.Header.Get("Content-Type") != "application/x-protobuf" || resp.Header.Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("headers: %v", resp.Header)
	}
	if resp.Header.Get("Content-Encoding") != "gzip" {
		// Go's client would transparently gunzip only when it set Accept-Encoding itself; ours did not.
		t.Fatalf("want gzip content-encoding: %v", resp.Header)
	}
	// Missing tile in range -> 204; malformed coordinates -> 404.
	e.expect(http.StatusNoContent, "GET", "/map/private/1/1/1.pbf", u.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/map/private/0/0/0.png", u.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/map/private/a/0/0.pbf", u.AccessToken, nil)

	// Fonts.
	fdir := filepath.Join(data, "maps", "fonts", "Noto Sans Regular")
	if err := os.MkdirAll(fdir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fdir, "0-255.pbf"), []byte("glyphs"), 0o600); err != nil {
		t.Fatal(err)
	}
	resp, raw = e.do("GET", "/map/private/fonts/Noto%20Sans%20Regular/0-255.pbf", u.AccessToken, nil, nil)
	if resp.StatusCode != 200 || string(raw) != "glyphs" || resp.Header.Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("font: %d %q %v", resp.StatusCode, raw, resp.Header)
	}
	// Comma-separated stack: first existing font wins.
	raw = e.expect(http.StatusOK, "GET", "/map/private/fonts/Missing%20Font,Noto%20Sans%20Regular/0-255.pbf", u.AccessToken, nil)
	if string(raw) != "glyphs" {
		t.Fatalf("stack: %q", raw)
	}
	for _, bad := range []string{
		"/map/private/fonts/Noto%20Sans%20Regular/256-511.pbf",        // missing range
		"/map/private/fonts/Noto%20Sans%20Regular/abc.pbf",            // bad range
		"/map/private/fonts/Noto%20Sans%20Regular/0-255",              // no suffix
		"/map/private/fonts/..%2F..%2Fhearth/0-255.pbf",               // traversal
		"/map/private/fonts/Noto%20Sans%20Regular%2F..%2Fx/0-255.pbf", // slash
		"/map/private/fonts/Noto.Sans/0-255.pbf",                      // dot
	} {
		if resp, _ := e.do("GET", bad, u.AccessToken, nil, nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", bad, resp.StatusCode)
		}
	}

	// A corrupt replacement: config says unavailable, tiles 404.
	if err := os.WriteFile(filepath.Join(data, "maps", "private.pmtiles"), []byte("broken file"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg = decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/config", "", nil))
	if cfg["private_map"].(map[string]any)["available"] != false {
		t.Fatalf("corrupt file should be unavailable: %v", cfg)
	}
	e.expect(http.StatusNotFound, "GET", "/map/private/0/0/0.pbf", u.AccessToken, nil)
}
