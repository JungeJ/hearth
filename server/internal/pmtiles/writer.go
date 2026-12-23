package pmtiles

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

// rootBudget is how many bytes the header plus the (compressed) root directory may use: the spec
// wants them inside the first 16 KiB so one initial range request gets both.
const rootBudget = 16384 - HeaderLen

// Ref addresses stored tile data inside a Writer (offset relative to the data section).
type Ref struct {
	Offset uint64
	Length uint32
}

// Writer builds a PMTiles v3 archive. Tile bytes stream into a temporary file while the entries
// (id, ref, run length) stay in memory; Finish then lays out header, root directory, metadata,
// leaf directories and tile data. Internal compression is gzip, the archive is marked clustered.
type Writer struct {
	root     *os.Root
	tmpName  string
	tmp      *os.File
	bw       *bufio.Writer
	dataLen  uint64
	entries  []wEntry
	lastData []byte // last AddTile payload (kept only while small) for run merging
	lastRef  Ref
	haveLast bool
	maxEnd   uint64 // end of the furthest data referenced so far
	contents uint64 // entries that reference data not referenced before
	addr     uint64
	err      error
}

type wEntry struct {
	id     uint64
	ref    Ref
	run    uint32
	isLeaf bool
}

// NewWriter creates a Writer whose scratch file lives in root (use Close to delete it).
func NewWriter(root *os.Root) (*Writer, error) {
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return nil, err
	}
	name := "pmtiles-data-" + hex.EncodeToString(rnd[:]) + ".tmp"
	f, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	return &Writer{root: root, tmpName: name, tmp: f, bw: bufio.NewWriterSize(f, 1<<20)}, nil
}

// ScratchPrefix / ScratchSuffix identify leftover scratch files of a killed process.
const (
	ScratchPrefix = "pmtiles-data-"
	ScratchSuffix = ".tmp"
)

// AppendData stores bytes in the data section and returns where they live.
func (w *Writer) AppendData(b []byte) (Ref, error) {
	if w.err != nil {
		return Ref{}, w.err
	}
	if uint64(len(b)) > math.MaxUint32 {
		return Ref{}, errors.New("pmtiles: tile too large")
	}
	if _, err := w.bw.Write(b); err != nil {
		w.err = err
		return Ref{}, err
	}
	ref := Ref{Offset: w.dataLen, Length: uint32(len(b))} // #nosec G115 -- checked above
	w.dataLen += uint64(len(b))
	return ref, nil
}

// AddRef adds tile id pointing at already stored data. ids must strictly increase. A tile that
// directly follows the previous id and shares its data extends that entry's run length.
func (w *Writer) AddRef(id uint64, ref Ref) error {
	if w.err != nil {
		return w.err
	}
	if ref.Length == 0 {
		return errors.New("pmtiles: empty tile")
	}
	if n := len(w.entries); n > 0 {
		last := &w.entries[n-1]
		end := last.id + uint64(last.run)
		if id < end {
			return fmt.Errorf("pmtiles: tile id %d is not after %d", id, end-1)
		}
		if id == end && last.ref == ref && last.run < math.MaxUint32 {
			last.run++
			w.addr++
			return nil
		}
	}
	w.entries = append(w.entries, wEntry{id: id, ref: ref, run: 1})
	if end := ref.Offset + uint64(ref.Length); end > w.maxEnd {
		w.maxEnd = end
		w.contents++
	}
	w.addr++
	return nil
}

// AddTile stores data for tile id (increasing ids) and merges it into the previous entry's run
// when the bytes are identical and the id is consecutive.
func (w *Writer) AddTile(id uint64, data []byte) error {
	if w.haveLast && w.lastData != nil && bytes.Equal(w.lastData, data) {
		if n := len(w.entries); n > 0 && w.entries[n-1].id+uint64(w.entries[n-1].run) == id {
			return w.AddRef(id, w.lastRef)
		}
	}
	ref, err := w.AppendData(data)
	if err != nil {
		return err
	}
	if err := w.AddRef(id, ref); err != nil {
		return err
	}
	w.lastRef, w.haveLast = ref, true
	w.lastData = nil
	if len(data) <= 64<<10 {
		w.lastData = append([]byte(nil), data...)
	}
	return nil
}

// Close deletes the scratch file. Safe to call more than once and after Finish.
func (w *Writer) Close() error {
	if w.tmp == nil {
		return nil
	}
	cerr := w.tmp.Close()
	rerr := w.root.Remove(w.tmpName)
	w.tmp = nil
	return errors.Join(cerr, rerr)
}

// Meta is what Finish needs besides the tiles.
type Meta struct {
	TileCompression uint8
	TileType        uint8
	// Bounds in degrees: west, south, east, north. CenterZoom is the zoom of the default view.
	Bounds     [4]float64
	CenterZoom uint8
	// Metadata is the JSON metadata object (vector_layers, attribution, ...).
	Metadata map[string]json.RawMessage
}

func gzipBytes(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(b); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeEntries(es []wEntry) []byte {
	b := binary.AppendUvarint(nil, uint64(len(es)))
	var last uint64
	for _, e := range es {
		b = binary.AppendUvarint(b, e.id-last)
		last = e.id
	}
	for _, e := range es {
		b = binary.AppendUvarint(b, uint64(e.run))
	}
	for _, e := range es {
		b = binary.AppendUvarint(b, uint64(e.ref.Length))
	}
	for i, e := range es {
		if i > 0 && e.run > 0 && es[i-1].run > 0 && e.ref.Offset == es[i-1].ref.Offset+uint64(es[i-1].ref.Length) {
			b = binary.AppendUvarint(b, 0)
		} else {
			b = binary.AppendUvarint(b, e.ref.Offset+1)
		}
	}
	return b
}

// layoutDirs returns the compressed root directory and concatenated leaf directories. Without
// leaves when everything fits the root budget; otherwise leaf size grows until the root fits.
func layoutDirs(es []wEntry) (root, leaves []byte, err error) {
	if len(es) == 0 {
		root, err = gzipBytes(encodeEntries(nil))
		return root, nil, err
	}
	if root, err = gzipBytes(encodeEntries(es)); err != nil {
		return nil, nil, err
	}
	if len(root) <= rootBudget {
		return root, nil, nil
	}
	for leafSize := 4096; ; leafSize *= 2 {
		var ptrs []wEntry
		leaves = leaves[:0]
		for i := 0; i < len(es); i += leafSize {
			j := min(i+leafSize, len(es))
			c, err := gzipBytes(encodeEntries(es[i:j]))
			if err != nil {
				return nil, nil, err
			}
			ptrs = append(ptrs, wEntry{id: es[i].id, ref: Ref{Offset: uint64(len(leaves)), Length: uint32(len(c))}, run: 0}) // #nosec G115 -- a leaf is far below 4 GiB
			leaves = append(leaves, c...)
		}
		if root, err = gzipBytes(encodeEntries(ptrs)); err != nil {
			return nil, nil, err
		}
		if len(root) <= rootBudget || leafSize >= len(es) {
			return root, leaves, nil
		}
	}
}

func e7(deg float64) uint32 {
	return uint32(int32(math.Round(deg * 1e7))) // #nosec G115 -- degrees * 1e7 fit in int32; stored as two's complement per spec
}

// Finish writes the complete archive to dst (header, root, metadata, leaves, tile data) and
// leaves dst positioned at its end. The caller syncs and closes dst. The Writer is closed.
func (w *Writer) Finish(dst io.Writer, m Meta) error {
	defer w.Close()
	if w.err != nil {
		return w.err
	}
	if err := w.bw.Flush(); err != nil {
		return err
	}
	root, leaves, err := layoutDirs(w.entries)
	if err != nil {
		return err
	}
	metaJSON, err := json.Marshal(m.Metadata)
	if err != nil {
		return err
	}
	if m.Metadata == nil {
		metaJSON = []byte("{}")
	}
	meta, err := gzipBytes(metaJSON)
	if err != nil {
		return err
	}
	minZ, maxZ := uint8(0), uint8(0)
	if len(w.entries) > 0 {
		z0, _, _ := IDToZXY(w.entries[0].id)
		last := w.entries[len(w.entries)-1]
		z1, _, _ := IDToZXY(last.id + uint64(last.run) - 1)
		minZ, maxZ = uint8(z0), uint8(z1) // #nosec G115 -- zoom <= 26
	}
	h := make([]byte, HeaderLen)
	copy(h, "PMTiles")
	h[7] = 3
	put := func(o int, v uint64) { binary.LittleEndian.PutUint64(h[o:], v) }
	rootOff := uint64(HeaderLen)
	metaOff := rootOff + uint64(len(root))
	leafOff := metaOff + uint64(len(meta))
	dataOff := leafOff + uint64(len(leaves))
	put(8, rootOff)
	put(16, uint64(len(root)))
	put(24, metaOff)
	put(32, uint64(len(meta)))
	put(40, leafOff)
	put(48, uint64(len(leaves)))
	put(56, dataOff)
	put(64, w.dataLen)
	put(72, w.addr)
	put(80, uint64(len(w.entries)))
	put(88, w.contents)
	h[96] = 1 // clustered
	h[97] = CompressionGzip
	h[98], h[99] = m.TileCompression, m.TileType
	h[100], h[101] = minZ, maxZ
	b := m.Bounds
	for i, v := range b {
		binary.LittleEndian.PutUint32(h[102+4*i:], e7(v))
	}
	h[118] = m.CenterZoom
	binary.LittleEndian.PutUint32(h[119:], e7((b[0]+b[2])/2))
	binary.LittleEndian.PutUint32(h[123:], e7((b[1]+b[3])/2))
	for _, part := range [][]byte{h, root, meta, leaves} {
		if _, err := dst.Write(part); err != nil {
			return err
		}
	}
	if _, err := w.tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	n, err := io.Copy(dst, io.LimitReader(w.tmp, int64(w.dataLen))) // #nosec G115 -- bounded by what we wrote
	if err != nil {
		return err
	}
	if uint64(n) != w.dataLen { // #nosec G115 -- io.Copy never returns a negative count
		return errors.New("pmtiles: scratch file truncated")
	}
	return nil
}
