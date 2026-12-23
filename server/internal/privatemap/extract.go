package privatemap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/JungeJ/hearth/server/internal/pmtiles"
)

// Options tunes an extraction; zero values pick the defaults used in production.
type Options struct {
	Client      *http.Client
	Concurrency int           // parallel range requests (default 3)
	MaxGap      uint64        // neighbouring tile runs closer than this are fetched together (default 1 MiB)
	MaxChunk    uint64        // upper size of one merged range (default 4 MiB; the container has 256 MB)
	Retries     int           // see pmtiles.HTTPOptions
	Backoff     time.Duration // first retry delay
}

func (o Options) withDefaults() Options {
	if o.Concurrency <= 0 {
		o.Concurrency = 3
	}
	if o.MaxGap == 0 {
		o.MaxGap = 1 << 20
	}
	if o.MaxChunk == 0 {
		o.MaxChunk = 4 << 20
	}
	return o
}

func (o Options) http() pmtiles.HTTPOptions {
	return pmtiles.HTTPOptions{Client: o.Client, Retries: o.Retries, Backoff: o.Backoff}
}

// maxWanted bounds the tile ids computed for a request (memory guard: 8 bytes each).
const maxWanted = 40_000_000

var (
	// ErrEmpty means the source has no tiles in the chosen areas.
	ErrEmpty = errors.New("the map source has no data for these areas")
	// ErrBadBounds means a bounding box is not west<east, south<north within the world.
	ErrBadBounds = errors.New("invalid bounding box")
	// ErrTooLarge means the areas would need an unreasonable number of tiles.
	ErrTooLarge = errors.New("the chosen areas are too large")
)

// tileRange is the inclusive tile rectangle covering a bbox at one zoom.
func tileRange(z uint32, b [4]float64) (x0, x1, y0, y1 uint32) {
	n := math.Ldexp(1, int(z))
	lonToX := func(lon float64) float64 { return (lon + 180) / 360 * n }
	latToY := func(lat float64) float64 {
		lat = math.Max(-85.0511287798, math.Min(85.0511287798, lat))
		r := lat * math.Pi / 180
		return (1 - math.Asinh(math.Tan(r))/math.Pi) / 2 * n
	}
	clamp := func(v float64) uint32 { return uint32(math.Max(0, math.Min(n-1, math.Floor(v)))) } // #nosec G115 -- clamped to [0, 2^z-1]
	return clamp(lonToX(b[0])), clamp(lonToX(b[2])), clamp(latToY(b[3])), clamp(latToY(b[1]))
}

// neededIDs returns the sorted, deduplicated tile ids covering the union of bboxes for zooms
// 0..maxZ. Zoom levels occupy disjoint increasing id ranges, so sorting per zoom is enough.
func neededIDs(bboxes [][4]float64, maxZ int) ([]uint64, error) {
	if len(bboxes) == 0 {
		return nil, ErrEmpty
	}
	for _, b := range bboxes {
		if !(b[0] < b[2] && b[1] < b[3]) || b[0] < -180 || b[2] > 180 || b[1] < -90 || b[3] > 90 {
			return nil, ErrBadBounds
		}
	}
	var total uint64
	for z := 0; z <= maxZ; z++ {
		for _, b := range bboxes {
			x0, x1, y0, y1 := tileRange(uint32(z), b) // #nosec G115 -- 0 <= z <= 26
			total += uint64(x1-x0+1) * uint64(y1-y0+1)
		}
	}
	if total > maxWanted {
		return nil, ErrTooLarge
	}
	ids := make([]uint64, 0, total)
	for z := 0; z <= maxZ; z++ {
		start := len(ids)
		for _, b := range bboxes {
			x0, x1, y0, y1 := tileRange(uint32(z), b) // #nosec G115 -- 0 <= z <= 26
			for x := x0; x <= x1; x++ {
				for y := y0; y <= y1; y++ {
					ids = append(ids, pmtiles.ZXYToID(uint32(z), x, y)) // #nosec G115 -- 0 <= z <= 26
				}
			}
		}
		lvl := ids[start:]
		sort.Slice(lvl, func(i, j int) bool { return lvl[i] < lvl[j] })
		w := 0
		for i, v := range lvl {
			if i == 0 || v != lvl[i-1] {
				lvl[w] = v
				w++
			}
		}
		ids = ids[:start+w]
	}
	return ids, nil
}

// want is one tile to write: its id and the index of its blob in plan.blobs. Offsets and lengths are
// dropped once the blobs are known (24 -> 16 bytes per tile: Germany + France are millions).
type want struct {
	id uint64
	bi uint32
}

type blob struct {
	off    uint64
	length uint32
}

type plan struct {
	wants []want // in tile-id order
	blobs []blob // distinct stored tiles, sorted by source offset
	total int64  // sum of blob lengths
}

// makePlan walks the source directories (pruned to the needed id ranges) and lists the tiles to copy.
func makePlan(ctx context.Context, r *pmtiles.Reader, bboxes [][4]float64, maxZoom int) (*plan, error) {
	maxZ := min(maxZoom, int(r.Header.MaxZoom))
	ids, err := neededIDs(bboxes, maxZ)
	if err != nil {
		return nil, err
	}
	intersects := func(lo, hi uint64) bool {
		i := sort.Search(len(ids), func(k int) bool { return ids[k] >= lo })
		return i < len(ids) && ids[i] < hi
	}
	p := &plan{}
	type rawWant struct {
		id, off uint64
		length  uint32
	}
	var raw []rawWant
	err = r.Walk(ctx, intersects, func(e pmtiles.TileEntry) error {
		hi := e.ID + uint64(e.Run)
		i := sort.Search(len(ids), func(k int) bool { return ids[k] >= e.ID })
		for ; i < len(ids) && ids[i] < hi; i++ {
			raw = append(raw, rawWant{id: ids[i], off: e.Offset, length: e.Length})
		}
		return nil
	})
	ids = nil // the planning list is no longer needed; let it be collected
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, ErrEmpty
	}
	p.blobs = make([]blob, len(raw))
	for i, w := range raw {
		p.blobs[i] = blob{w.off, w.length}
	}
	sort.Slice(p.blobs, func(i, j int) bool {
		if p.blobs[i].off != p.blobs[j].off {
			return p.blobs[i].off < p.blobs[j].off
		}
		return p.blobs[i].length < p.blobs[j].length
	})
	w := 0
	for i, b := range p.blobs {
		if i == 0 || b != p.blobs[i-1] {
			p.blobs[w] = b
			w++
		}
	}
	p.blobs = p.blobs[:w:w]
	for _, b := range p.blobs {
		p.total += int64(b.length)
	}
	p.wants = make([]want, len(raw))
	for i, t := range raw {
		bi := sort.Search(len(p.blobs), func(k int) bool {
			b := p.blobs[k]
			return b.off > t.off || (b.off == t.off && b.length >= t.length)
		})
		p.wants[i] = want{id: t.id, bi: uint32(bi)} // #nosec G115 -- bi < len(blobs) <= len(raw) < 2^32
	}
	return p, nil
}

type chunk struct {
	first, last int // blob index range [first, last]
	start, end  uint64
}

func (p *plan) chunks(o Options) []chunk {
	var out []chunk
	for i, b := range p.blobs {
		end := b.off + uint64(b.length)
		if n := len(out); n > 0 {
			c := &out[n-1]
			if b.off >= c.end && b.off-c.end < o.MaxGap && end-c.start <= o.MaxChunk {
				c.last, c.end = i, max(c.end, end)
				continue
			}
		}
		out = append(out, chunk{first: i, last: i, start: b.off, end: end})
	}
	return out
}

// Estimate returns how many tile bytes extracting the areas would download (directory pass only).
func Estimate(ctx context.Context, srcURL string, bboxes [][4]float64, maxZoom int) (int64, error) {
	return EstimateWith(ctx, Options{}, srcURL, bboxes, maxZoom)
}

// EstimateWith is Estimate with explicit options.
func EstimateWith(ctx context.Context, o Options, srcURL string, bboxes [][4]float64, maxZoom int) (int64, error) {
	o = o.withDefaults()
	r, err := pmtiles.OpenHTTP(ctx, srcURL, o.http())
	if err != nil {
		return 0, err
	}
	p, err := makePlan(ctx, r, bboxes, maxZoom)
	if err != nil {
		return 0, err
	}
	return p.total, nil
}

// Extract copies the tiles of the union of bboxes for zooms 0..maxZoom from the PMTiles archive at
// srcURL into a new archive at out (written as out+".part", fsynced, then renamed). progress, if
// not nil, gets (done, total) tile bytes: first (0, total) once the directory pass is finished.
func Extract(ctx context.Context, srcURL string, bboxes [][4]float64, maxZoom int, out string, progress func(done, total int64)) error {
	return ExtractWith(ctx, Options{}, srcURL, bboxes, maxZoom, out, progress)
}

// ExtractWith is Extract with explicit options.
func ExtractWith(ctx context.Context, o Options, srcURL string, bboxes [][4]float64, maxZoom int, out string, progress func(done, total int64)) (err error) {
	o = o.withDefaults()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dir, name := filepath.Split(out)
	if dir == "" {
		dir = "."
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	part := name + ".part"
	defer func() {
		if err != nil {
			_ = root.Remove(part)
		}
	}()

	r, err := pmtiles.OpenHTTP(ctx, srcURL, o.http())
	if err != nil {
		return err
	}
	h := r.Header
	if !h.Clustered {
		return errors.New("the map source is not a clustered archive")
	}
	p, err := makePlan(ctx, r, bboxes, maxZoom)
	if err != nil {
		return err
	}
	if progress != nil {
		progress(0, p.total)
	}
	w, err := pmtiles.NewWriter(root)
	if err != nil {
		return err
	}
	defer w.Close()
	refs, err := fetchAll(ctx, r, p, o, w, progress)
	if err != nil {
		return err
	}
	for _, t := range p.wants {
		if err := w.AddRef(t.id, refs[t.bi]); err != nil {
			return err
		}
	}
	p.wants, p.blobs = nil, nil

	meta := r.Metadata()
	union := unionBounds(bboxes)
	if _, ok := meta["bounds"]; ok {
		meta["bounds"], _ = json.Marshal(union)
	}
	f, err := root.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(f, 1<<20)
	err = w.Finish(bw, pmtiles.Meta{
		TileCompression: h.TileCompression, TileType: h.TileType,
		Bounds: union, CenterZoom: uint8(min(maxZoom, 6)), // #nosec G115 -- 0..6
		Metadata: meta,
	})
	if err == nil {
		err = bw.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return root.Rename(part, name)
}

func unionBounds(bs [][4]float64) [4]float64 {
	u := bs[0]
	for _, b := range bs[1:] {
		u[0], u[1] = math.Min(u[0], b[0]), math.Min(u[1], b[1])
		u[2], u[3] = math.Max(u[2], b[2]), math.Max(u[3], b[3])
	}
	return u
}

type chunkRes struct {
	data []byte
	err  error
}

// fetchAll downloads the plan's blobs in merged ranges (Concurrency at a time, at most a small
// window ahead of the writer), appends them to w in source-offset order and returns where each
// blob (same index as p.blobs) was stored.
func fetchAll(ctx context.Context, r *pmtiles.Reader, p *plan, o Options, w *pmtiles.Writer, progress func(done, total int64)) ([]pmtiles.Ref, error) {
	chunks := p.chunks(o)
	results := make([]chan chunkRes, len(chunks))
	for i := range results {
		results[i] = make(chan chunkRes, 1)
	}
	window := make(chan struct{}, o.Concurrency+2)
	netSem := make(chan struct{}, o.Concurrency)
	var wg sync.WaitGroup
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		wg.Wait()
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i, c := range chunks {
			select {
			case window <- struct{}{}:
			case <-ctx.Done():
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				select {
				case netSem <- struct{}{}:
				case <-ctx.Done():
					results[i] <- chunkRes{err: ctx.Err()}
					return
				}
				defer func() { <-netSem }()
				b, err := r.ReadData(c.start, c.end-c.start)
				results[i] <- chunkRes{b, err}
			}()
		}
	}()

	refs := make([]pmtiles.Ref, len(p.blobs))
	var done int64
	for i, c := range chunks {
		var res chunkRes
		select {
		case res = <-results[i]:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if res.err != nil {
			return nil, res.err
		}
		for bi := c.first; bi <= c.last; bi++ {
			b := p.blobs[bi]
			rel := b.off - c.start
			ref, err := w.AppendData(res.data[rel : rel+uint64(b.length)])
			if err != nil {
				return nil, err
			}
			refs[bi] = ref
			done += int64(b.length)
		}
		<-window
		if progress != nil {
			progress(done, p.total)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return refs, nil
}
