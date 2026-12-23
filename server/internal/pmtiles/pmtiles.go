// Package pmtiles is a minimal read-only PMTiles v3 reader: header, root and leaf directories
// (gzip or uncompressed) and tile lookup by z/x/y. Tile bytes are returned as stored together with
// their compression, so a gzip-compressed MVT can be sent as-is with Content-Encoding: gzip.
package pmtiles

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// Compression codes used by the PMTiles v3 header.
const (
	CompressionUnknown = 0
	CompressionNone    = 1
	CompressionGzip    = 2
)

// HeaderLen is the fixed size of the v3 header.
const HeaderLen = 127

const (
	maxDirBytes  = 64 << 20  // decompressed directory / metadata cap
	maxTileBytes = 256 << 20 // sanity cap for one stored tile
	maxLeafDepth = 4
	maxLeafCache = 64
	maxZoom      = 26
)

var (
	// ErrNoFile means the archive does not exist.
	ErrNoFile = errors.New("pmtiles: no file")
	// ErrNoTile means the archive has no such tile.
	ErrNoTile = errors.New("pmtiles: tile not found")
	// ErrFormat means the file is not a readable PMTiles v3 archive.
	ErrFormat = errors.New("pmtiles: invalid archive")
)

// Header is the decoded 127-byte PMTiles v3 header (only the fields Hearth needs).
type Header struct {
	RootOffset, RootLength         uint64
	MetadataOffset, MetadataLength uint64
	LeafOffset, LeafLength         uint64
	DataOffset, DataLength         uint64
	InternalCompression            uint8
	TileCompression                uint8
	TileType                       uint8
	MinZoom, MaxZoom               uint8
	// Bounds and centre in degrees.
	MinLon, MinLat, MaxLon, MaxLat float64
	CenterZoom                     uint8
	CenterLon, CenterLat           float64
	// Clustered: tile data is ordered by tile id (except deduplicated tiles).
	Clustered bool
	// Counts from the header (addressed tiles, directory entries, distinct tile contents).
	AddressedTiles, TileEntries, TileContents uint64
}

// ParseHeader decodes the header from the first 127 bytes of an archive.
func ParseHeader(b []byte) (Header, error) {
	var h Header
	if len(b) < HeaderLen || string(b[:7]) != "PMTiles" || b[7] != 3 {
		return h, fmt.Errorf("%w: bad magic or version", ErrFormat)
	}
	u64 := func(o int) uint64 { return binary.LittleEndian.Uint64(b[o:]) }
	i32 := func(o int) float64 { return float64(int32(binary.LittleEndian.Uint32(b[o:]))) / 1e7 } // #nosec G115 -- reinterpret as signed per spec
	h.RootOffset, h.RootLength = u64(8), u64(16)
	h.MetadataOffset, h.MetadataLength = u64(24), u64(32)
	h.LeafOffset, h.LeafLength = u64(40), u64(48)
	h.DataOffset, h.DataLength = u64(56), u64(64)
	h.AddressedTiles, h.TileEntries, h.TileContents = u64(72), u64(80), u64(88)
	h.Clustered = b[96] == 1
	h.InternalCompression, h.TileCompression, h.TileType = b[97], b[98], b[99]
	h.MinZoom, h.MaxZoom = b[100], b[101]
	h.MinLon, h.MinLat, h.MaxLon, h.MaxLat = i32(102), i32(106), i32(110), i32(114)
	h.CenterZoom = b[118]
	h.CenterLon, h.CenterLat = i32(119), i32(123)
	return h, nil
}

type entry struct {
	tileID, offset uint64
	length, run    uint32
}

// Reader reads one archive. It is safe for concurrent use (positioned reads only).
type Reader struct {
	src    io.ReaderAt
	closer io.Closer
	Header Header
	root   []entry

	mu     sync.Mutex
	leaves map[uint64][]entry
}

// NewReader wraps an open file. The Reader takes ownership of f.
func NewReader(f *os.File) (*Reader, error) { return NewReaderAt(f, f) }

// NewReaderAt reads an archive from any positioned source (a file, or HTTP range requests).
// closer, if not nil, is closed by Close.
func NewReaderAt(src io.ReaderAt, closer io.Closer) (*Reader, error) {
	hb := make([]byte, HeaderLen)
	if _, err := src.ReadAt(hb, 0); err != nil {
		return nil, fmt.Errorf("%w: header: %v", ErrFormat, err)
	}
	h, err := ParseHeader(hb)
	if err != nil {
		return nil, err
	}
	if h.InternalCompression != CompressionNone && h.InternalCompression != CompressionGzip {
		return nil, fmt.Errorf("%w: unsupported internal compression %d", ErrFormat, h.InternalCompression)
	}
	r := &Reader{src: src, closer: closer, Header: h, leaves: map[uint64][]entry{}}
	r.root, err = r.readDir(h.RootOffset, h.RootLength)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// Close releases the file.
func (r *Reader) Close() error {
	if r.closer == nil {
		return nil
	}
	return r.closer.Close()
}

func (r *Reader) readRange(off, n uint64) ([]byte, error) {
	if n > maxDirBytes*2 || off > 1<<62 {
		return nil, fmt.Errorf("%w: range too large", ErrFormat)
	}
	b := make([]byte, n)
	if _, err := r.src.ReadAt(b, int64(off)); err != nil { // #nosec G115 -- off bounded above
		return nil, fmt.Errorf("%w: read: %v", ErrFormat, err)
	}
	return b, nil
}

func (r *Reader) decompress(b []byte) ([]byte, error) {
	if r.Header.InternalCompression == CompressionNone {
		return b, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("%w: gzip: %v", ErrFormat, err)
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, maxDirBytes))
	if err != nil {
		return nil, fmt.Errorf("%w: gzip: %v", ErrFormat, err)
	}
	return out, nil
}

func (r *Reader) readDir(off, n uint64) ([]entry, error) {
	raw, err := r.readRange(off, n)
	if err != nil {
		return nil, err
	}
	raw, err = r.decompress(raw)
	if err != nil {
		return nil, err
	}
	return parseDir(raw)
}

func parseDir(b []byte) ([]entry, error) {
	rd := bytes.NewReader(b)
	count, err := binary.ReadUvarint(rd)
	if err != nil || count > uint64(len(b)) {
		return nil, fmt.Errorf("%w: directory count", ErrFormat)
	}
	es := make([]entry, count)
	next := func() (uint64, error) {
		v, err := binary.ReadUvarint(rd)
		if err != nil {
			return 0, fmt.Errorf("%w: directory truncated", ErrFormat)
		}
		return v, nil
	}
	var last uint64
	for i := range es {
		d, err := next()
		if err != nil {
			return nil, err
		}
		last += d
		es[i].tileID = last
	}
	for i := range es {
		v, err := next()
		if err != nil {
			return nil, err
		}
		es[i].run = uint32(v) // #nosec G115 -- run lengths fit in 32 bits per spec
	}
	for i := range es {
		v, err := next()
		if err != nil {
			return nil, err
		}
		es[i].length = uint32(v) // #nosec G115 -- lengths fit in 32 bits per spec
	}
	for i := range es {
		v, err := next()
		if err != nil {
			return nil, err
		}
		switch {
		case v == 0 && i > 0:
			es[i].offset = es[i-1].offset + uint64(es[i-1].length)
		default:
			es[i].offset = v - 1
		}
	}
	return es, nil
}

// find returns the entry covering tileID (a tile entry, or a leaf pointer with run == 0).
func find(es []entry, id uint64) (entry, bool) {
	m, n := 0, len(es)-1
	for m <= n {
		k := (m + n) >> 1
		switch {
		case id > es[k].tileID:
			m = k + 1
		case id < es[k].tileID:
			n = k - 1
		default:
			return es[k], true
		}
	}
	if n >= 0 {
		e := es[n]
		if e.run == 0 || id-e.tileID < uint64(e.run) {
			return e, true
		}
	}
	return entry{}, false
}

func (r *Reader) leaf(off uint64, length uint32) ([]entry, error) {
	r.mu.Lock()
	es, ok := r.leaves[off]
	r.mu.Unlock()
	if ok {
		return es, nil
	}
	es, err := r.readDir(r.Header.LeafOffset+off, uint64(length))
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	if len(r.leaves) >= maxLeafCache {
		r.leaves = map[uint64][]entry{}
	}
	r.leaves[off] = es
	r.mu.Unlock()
	return es, nil
}

// Tile returns the stored bytes of tile z/x/y (not decompressed) or ErrNoTile.
func (r *Reader) Tile(z, x, y uint32) ([]byte, error) {
	if z > maxZoom || x >= 1<<z || y >= 1<<z {
		return nil, ErrNoTile
	}
	id := ZXYToID(z, x, y)
	es := r.root
	for depth := 0; depth <= maxLeafDepth; depth++ {
		e, ok := find(es, id)
		if !ok {
			return nil, ErrNoTile
		}
		if e.run > 0 {
			if e.length == 0 || e.length > maxTileBytes || e.offset+uint64(e.length) > r.Header.DataLength {
				return nil, ErrNoTile
			}
			return r.readTileRange(r.Header.DataOffset+e.offset, uint64(e.length))
		}
		var err error
		if es, err = r.leaf(e.offset, e.length); err != nil {
			return nil, err
		}
	}
	return nil, fmt.Errorf("%w: leaf directories nested too deep", ErrFormat)
}

func (r *Reader) readTileRange(off, n uint64) ([]byte, error) {
	b := make([]byte, n)
	if _, err := r.src.ReadAt(b, int64(off)); err != nil { // #nosec G115 -- validated against header
		return nil, fmt.Errorf("%w: tile read: %v", ErrFormat, err)
	}
	return b, nil
}

// Metadata returns the archive's JSON metadata object (empty when absent or unreadable).
func (r *Reader) Metadata() map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if r.Header.MetadataLength == 0 {
		return out
	}
	raw, err := r.readRange(r.Header.MetadataOffset, r.Header.MetadataLength)
	if err != nil {
		return out
	}
	if raw, err = r.decompress(raw); err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

// ZXYToID converts tile coordinates to the PMTiles Hilbert tile id.
func ZXYToID(z, x, y uint32) uint64 {
	var acc uint64
	for t := uint32(0); t < z; t++ {
		acc += 1 << (2 * t)
	}
	n := uint64(1) << z
	tx, ty := uint64(x), uint64(y)
	var d uint64
	for s := n / 2; s > 0; s /= 2 {
		var rx, ry uint64
		if tx&s > 0 {
			rx = 1
		}
		if ty&s > 0 {
			ry = 1
		}
		d += s * s * ((3 * rx) ^ ry)
		if ry == 0 {
			if rx == 1 {
				tx = n - 1 - tx
				ty = n - 1 - ty
			}
			tx, ty = ty, tx
		}
	}
	return acc + d
}

// Store lazily opens a PMTiles file inside dir and re-opens it when its mtime or size changes.
type Store struct {
	dir, name string

	mu      sync.Mutex
	r       *Reader
	mtime   time.Time
	size    int64
	lastErr error
}

// NewStore watches dir/name.
func NewStore(dir, name string) *Store { return &Store{dir: dir, name: name} }

// Current returns the reader for the current file, ErrNoFile when it is absent, or ErrFormat.
// A superseded reader is left to the garbage collector (its file closes then), so in-flight
// requests on the old file are never cut off.
func (s *Store) Current() (*Reader, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		s.r = nil
		return nil, time.Time{}, ErrNoFile
	}
	defer root.Close()
	fi, err := root.Stat(s.name)
	if err != nil || !fi.Mode().IsRegular() {
		s.r = nil
		return nil, time.Time{}, ErrNoFile
	}
	if s.r != nil && fi.ModTime().Equal(s.mtime) && fi.Size() == s.size {
		return s.r, s.mtime, nil
	}
	if s.r == nil && s.lastErr != nil && fi.ModTime().Equal(s.mtime) && fi.Size() == s.size {
		return nil, time.Time{}, s.lastErr
	}
	s.mtime, s.size, s.r, s.lastErr = fi.ModTime(), fi.Size(), nil, nil
	f, err := root.Open(s.name)
	if err != nil {
		s.lastErr = ErrNoFile
		return nil, time.Time{}, ErrNoFile
	}
	r, err := NewReader(f)
	if err != nil {
		_ = f.Close()
		s.lastErr = err
		return nil, time.Time{}, err
	}
	s.r = r
	return r, s.mtime, nil
}
