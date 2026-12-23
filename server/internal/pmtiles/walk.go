package pmtiles

import (
	"context"
	"fmt"
	"math"
)

// TileEntry is one directory entry that addresses tile data: tile ids ID..ID+Run-1 all share the
// bytes at Offset (relative to the start of the data section) of Length bytes.
type TileEntry struct {
	ID     uint64
	Run    uint32
	Offset uint64
	Length uint32
}

// Walk visits every tile entry of the archive in tile-id order. intersects (may be nil) is asked
// whether the half-open tile-id range [lo, hi) can contain wanted tiles; ranges for which it
// returns false are skipped, and so are the leaf directories behind them (never even fetched).
// Leaf directories are read once and not cached, so walking a planet-sized archive stays small.
func (r *Reader) Walk(ctx context.Context, intersects func(lo, hi uint64) bool, visit func(TileEntry) error) error {
	return r.walk(ctx, r.root, math.MaxUint64, 0, intersects, visit)
}

func (r *Reader) walk(ctx context.Context, es []entry, parentHi uint64, depth int, intersects func(lo, hi uint64) bool, visit func(TileEntry) error) error {
	if depth > maxLeafDepth {
		return fmt.Errorf("%w: leaf directories nested too deep", ErrFormat)
	}
	for i, e := range es {
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.run > 0 {
			if intersects != nil && !intersects(e.tileID, e.tileID+uint64(e.run)) {
				continue
			}
			if e.length == 0 || e.offset+uint64(e.length) > r.Header.DataLength {
				return fmt.Errorf("%w: tile entry out of range", ErrFormat)
			}
			if err := visit(TileEntry{ID: e.tileID, Run: e.run, Offset: e.offset, Length: e.length}); err != nil {
				return err
			}
			continue
		}
		hi := parentHi
		if i+1 < len(es) {
			hi = es[i+1].tileID
		}
		if intersects != nil && !intersects(e.tileID, hi) {
			continue
		}
		if e.offset+uint64(e.length) > r.Header.LeafLength {
			return fmt.Errorf("%w: leaf directory out of range", ErrFormat)
		}
		leaf, err := r.readDir(r.Header.LeafOffset+e.offset, uint64(e.length))
		if err != nil {
			return err
		}
		if err := r.walk(ctx, leaf, hi, depth+1, intersects, visit); err != nil {
			return err
		}
	}
	return nil
}

// ReadData returns n bytes of the tile data section starting at off (relative to its start).
func (r *Reader) ReadData(off, n uint64) ([]byte, error) {
	if n > maxTileBytes || off+n > r.Header.DataLength || off+n < off {
		return nil, fmt.Errorf("%w: data range out of bounds", ErrFormat)
	}
	return r.readTileRange(r.Header.DataOffset+off, n)
}

// IDToZXY is the inverse of ZXYToID.
func IDToZXY(id uint64) (z, x, y uint32) {
	var acc uint64
	for z = 0; z < maxZoom; z++ {
		n := uint64(1) << (2 * z)
		if id < acc+n {
			break
		}
		acc += n
	}
	t := id - acc
	side := uint64(1) << z
	var tx, ty uint64
	for s := uint64(1); s < side; s *= 2 {
		rx := 1 & (t / 2)
		ry := 1 & (t ^ rx)
		if ry == 0 {
			if rx == 1 {
				tx = s - 1 - tx
				ty = s - 1 - ty
			}
			tx, ty = ty, tx
		}
		tx += s * rx
		ty += s * ry
		t /= 4
	}
	return z, uint32(tx), uint32(ty) // #nosec G115 -- z <= 26, so x and y fit in 32 bits
}
