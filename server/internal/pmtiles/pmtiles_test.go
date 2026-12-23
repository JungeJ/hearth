package pmtiles

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"
)

type fixTile struct {
	z, x, y uint32
	run     uint32 // >1: same data for run consecutive tile ids
	data    []byte
}

type fixOpts struct {
	gzipDirs bool
	leafFrom int // entries with index >= leafFrom go into one leaf directory (0 = none)
	meta     string
}

func uv(b []byte, v uint64) []byte { return binary.AppendUvarint(b, v) }

type fe struct {
	id, off uint64
	length  uint32
	run     uint32
}

func encodeDir(es []fe, contiguous bool) []byte {
	b := uv(nil, uint64(len(es)))
	var last uint64
	for _, e := range es {
		b = uv(b, e.id-last)
		last = e.id
	}
	for _, e := range es {
		b = uv(b, uint64(e.run))
	}
	for _, e := range es {
		b = uv(b, uint64(e.length))
	}
	for i, e := range es {
		if contiguous && i > 0 && e.run > 0 && es[i-1].run > 0 && e.off == es[i-1].off+uint64(es[i-1].length) {
			b = uv(b, 0)
		} else {
			b = uv(b, e.off+1)
		}
	}
	return b
}

func gz(b []byte) []byte {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

// buildFixture writes a PMTiles v3 archive (header + root + metadata + leaves + data).
func buildFixture(t *testing.T, path string, tiles []fixTile, o fixOpts) {
	t.Helper()
	type item struct {
		id   uint64
		run  uint32
		data []byte
	}
	items := make([]item, len(tiles))
	for i, tl := range tiles {
		items[i] = item{ZXYToID(tl.z, tl.x, tl.y), max(tl.run, 1), tl.data}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].id < items[j].id })
	var data []byte
	es := make([]fe, len(items))
	for i, it := range items {
		es[i] = fe{id: it.id, off: uint64(len(data)), length: uint32(len(it.data)), run: it.run}
		data = append(data, it.data...)
	}
	pack := func(b []byte) []byte {
		if o.gzipDirs {
			return gz(b)
		}
		return b
	}
	var root, leaf []byte
	if o.leafFrom > 0 {
		leaf = pack(encodeDir(es[o.leafFrom:], true))
		rootEs := append([]fe{}, es[:o.leafFrom]...)
		rootEs = append(rootEs, fe{id: es[o.leafFrom].id, off: 0, length: uint32(len(leaf)), run: 0})
		root = pack(encodeDir(rootEs, true))
	} else {
		root = pack(encodeDir(es, true))
	}
	meta := pack([]byte(o.meta))
	h := make([]byte, HeaderLen)
	copy(h, "PMTiles")
	h[7] = 3
	put := func(off int, v uint64) { binary.LittleEndian.PutUint64(h[off:], v) }
	rootOff := uint64(HeaderLen)
	metaOff := rootOff + uint64(len(root))
	leafOff := metaOff + uint64(len(meta))
	dataOff := leafOff + uint64(len(leaf))
	put(8, rootOff)
	put(16, uint64(len(root)))
	put(24, metaOff)
	put(32, uint64(len(meta)))
	put(40, leafOff)
	put(48, uint64(len(leaf)))
	put(56, dataOff)
	put(64, uint64(len(data)))
	h[97] = CompressionNone
	if o.gzipDirs {
		h[97] = CompressionGzip
	}
	h[98], h[99] = CompressionGzip, 1
	h[100], h[101] = 0, 2
	pi := func(off int, deg float64) {
		binary.LittleEndian.PutUint32(h[off:], uint32(int32(deg*1e7))) //nolint:gosec // test
	}
	pi(102, 3.0)
	pi(106, -50.5)
	pi(110, 7.5)
	pi(114, 53.5)
	h[118] = 1
	pi(119, 5.25)
	pi(123, 52.0)
	out := bytes.Join([][]byte{h, root, meta, leaf, data}, nil)
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
}

func fixtureTiles() []fixTile {
	var ts []fixTile
	ts = append(ts, fixTile{0, 0, 0, 1, gz([]byte("z0"))})
	// z1: 1/0/0 and 1/0/1 are ids 1 and 2 and share one run_length=2 entry.
	ts = append(ts, fixTile{1, 0, 0, 2, gz([]byte("z1-run"))})
	ts = append(ts, fixTile{1, 1, 0, 1, gz([]byte("z1-1-0"))})
	// z2 tiles: the last ones live behind a leaf directory.
	ts = append(ts, fixTile{2, 0, 0, 1, []byte("a")}, fixTile{2, 3, 3, 1, []byte("bb")}, fixTile{2, 2, 1, 1, []byte("ccc")})
	return ts
}

func openFixture(t *testing.T, o fixOpts) *Reader {
	t.Helper()
	p := filepath.Join(t.TempDir(), "t.pmtiles")
	buildFixture(t, p, fixtureTiles(), o)
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	r, err := NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func TestZXYToID(t *testing.T) {
	cases := []struct {
		z, x, y uint32
		id      uint64
	}{{0, 0, 0, 0}, {1, 0, 0, 1}, {1, 0, 1, 2}, {1, 1, 1, 3}, {1, 1, 0, 4}, {2, 0, 0, 5}, {2, 3, 3, 15}, {2, 3, 0, 20}}
	for _, c := range cases {
		if got := ZXYToID(c.z, c.x, c.y); got != c.id {
			t.Errorf("ZXYToID(%d,%d,%d)=%d want %d", c.z, c.x, c.y, got, c.id)
		}
	}
	// Bijective over z<=4: ids are unique and fill [base, base+4^z).
	for z := uint32(0); z <= 4; z++ {
		seen := map[uint64]bool{}
		base := uint64(0)
		for k := uint32(0); k < z; k++ {
			base += 1 << (2 * k)
		}
		for x := uint32(0); x < 1<<z; x++ {
			for y := uint32(0); y < 1<<z; y++ {
				id := ZXYToID(z, x, y)
				if id < base || id >= base+1<<(2*z) || seen[id] {
					t.Fatalf("z=%d x=%d y=%d bad id %d", z, x, y, id)
				}
				seen[id] = true
			}
		}
	}
}

func TestReaderVariants(t *testing.T) {
	for name, o := range map[string]fixOpts{
		"plain":       {},
		"gzip":        {gzipDirs: true},
		"leaf":        {leafFrom: 4},
		"leaf+gzip":   {gzipDirs: true, leafFrom: 3},
		"leaf-at-end": {leafFrom: 5},
	} {
		t.Run(name, func(t *testing.T) {
			r := openFixture(t, o)
			h := r.Header
			if h.MinZoom != 0 || h.MaxZoom != 2 || h.TileCompression != CompressionGzip || h.TileType != 1 {
				t.Fatalf("header %+v", h)
			}
			if h.MinLon != 3 || h.MinLat != -50.5 || h.MaxLon != 7.5 || h.MaxLat != 53.5 || h.CenterLon != 5.25 || h.CenterLat != 52 || h.CenterZoom != 1 {
				t.Fatalf("bounds %+v", h)
			}
			want := map[[3]uint32][]byte{
				{0, 0, 0}: gz([]byte("z0")),
				{1, 0, 0}: gz([]byte("z1-run")),
				{1, 0, 1}: gz([]byte("z1-run")), // run_length 2
				{1, 1, 0}: gz([]byte("z1-1-0")),
				{2, 0, 0}: []byte("a"),
				{2, 3, 3}: []byte("bb"),
				{2, 2, 1}: []byte("ccc"),
			}
			for k, v := range want {
				got, err := r.Tile(k[0], k[1], k[2])
				if err != nil || !bytes.Equal(got, v) {
					t.Errorf("tile %v: %q, %v", k, got, err)
				}
			}
			for _, k := range [][3]uint32{{1, 1, 1}, {2, 1, 1}, {2, 3, 0}, {3, 0, 0}, {2, 4, 0}, {2, 0, 4}, {30, 0, 0}} {
				if _, err := r.Tile(k[0], k[1], k[2]); !errors.Is(err, ErrNoTile) {
					t.Errorf("tile %v: want ErrNoTile, got %v", k, err)
				}
			}
		})
	}
}

func TestMetadata(t *testing.T) {
	r := openFixture(t, fixOpts{gzipDirs: true, meta: `{"name":"x","vector_layers":[{"id":"water"}]}`})
	m := r.Metadata()
	if string(m["name"]) != `"x"` || len(m["vector_layers"]) == 0 {
		t.Fatalf("meta %v", m)
	}
	if got := openFixture(t, fixOpts{}).Metadata(); len(got) != 0 {
		t.Fatalf("empty meta: %v", got)
	}
	if got := openFixture(t, fixOpts{meta: "not json"}).Metadata(); len(got) != 0 {
		t.Fatalf("bad meta: %v", got)
	}
	var _ json.RawMessage
}

func TestConcurrentReads(t *testing.T) {
	r := openFixture(t, fixOpts{leafFrom: 3, gzipDirs: true})
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if b, err := r.Tile(2, 3, 3); err != nil || string(b) != "bb" {
					t.Errorf("got %q %v", b, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestBadArchives(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) *os.File {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		f, _ := os.Open(p)
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	if _, err := NewReader(write("short", []byte("PMTiles"))); !errors.Is(err, ErrFormat) {
		t.Errorf("short: %v", err)
	}
	if _, err := NewReader(write("magic", make([]byte, HeaderLen))); !errors.Is(err, ErrFormat) {
		t.Errorf("magic: %v", err)
	}
	h := make([]byte, HeaderLen)
	copy(h, "PMTiles")
	h[7] = 3
	h[97] = 4 // zstd
	if _, err := NewReader(write("zstd", h)); !errors.Is(err, ErrFormat) {
		t.Errorf("zstd: %v", err)
	}
	h[97] = CompressionNone
	binary.LittleEndian.PutUint64(h[8:], 1000) // root beyond EOF
	binary.LittleEndian.PutUint64(h[16:], 10)
	if _, err := NewReader(write("eof", h)); !errors.Is(err, ErrFormat) {
		t.Errorf("eof: %v", err)
	}
	h2 := append(append([]byte{}, h[:HeaderLen]...), 0xff, 0xff, 0xff)
	binary.LittleEndian.PutUint64(h2[8:], HeaderLen)
	binary.LittleEndian.PutUint64(h2[16:], 3)
	if _, err := NewReader(write("dir", h2)); !errors.Is(err, ErrFormat) {
		t.Errorf("bad dir: %v", err)
	}
	h3 := append(append([]byte{}, h[:HeaderLen]...), 1, 0, 1) // count=1, then truncated
	binary.LittleEndian.PutUint64(h3[8:], HeaderLen)
	binary.LittleEndian.PutUint64(h3[16:], 3)
	if _, err := NewReader(write("trunc", h3)); !errors.Is(err, ErrFormat) {
		t.Errorf("trunc: %v", err)
	}
	// gzip-flagged but not gzip
	h4 := append(append([]byte{}, h[:HeaderLen]...), 1, 2, 3)
	h4[97] = CompressionGzip
	binary.LittleEndian.PutUint64(h4[8:], HeaderLen)
	binary.LittleEndian.PutUint64(h4[16:], 3)
	if _, err := NewReader(write("notgz", h4)); !errors.Is(err, ErrFormat) {
		t.Errorf("notgz: %v", err)
	}
}

func TestStoreLazyAndReload(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir, "private.pmtiles")
	if _, _, err := s.Current(); !errors.Is(err, ErrNoFile) {
		t.Fatalf("absent: %v", err)
	}
	p := filepath.Join(dir, "private.pmtiles")
	if err := os.WriteFile(p, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // second call hits the cached failure
		if _, _, err := s.Current(); !errors.Is(err, ErrFormat) {
			t.Fatalf("garbage: %v", err)
		}
	}
	buildFixture(t, p, fixtureTiles(), fixOpts{})
	r1, m1, err := s.Current()
	if err != nil {
		t.Fatal(err)
	}
	if r2, _, _ := s.Current(); r2 != r1 {
		t.Fatal("reader should be reused while the file is unchanged")
	}
	// Regenerate: new content, new mtime -> re-open.
	ts := append(fixtureTiles(), fixTile{2, 1, 3, 1, []byte("new")})
	buildFixture(t, p, ts, fixOpts{})
	later := m1.Add(time.Hour)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	r3, m3, err := s.Current()
	if err != nil || r3 == r1 || !m3.Equal(later) {
		t.Fatalf("reload: %v %v %v", err, r3 == r1, m3)
	}
	if b, err := r3.Tile(2, 1, 3); err != nil || string(b) != "new" {
		t.Fatalf("new tile %q %v", b, err)
	}
	// Removal drops the reader; a directory in place of the file is "no file".
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Current(); !errors.Is(err, ErrNoFile) {
		t.Fatalf("removed: %v", err)
	}
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Current(); !errors.Is(err, ErrNoFile) {
		t.Fatalf("dir: %v", err)
	}
}
