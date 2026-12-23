// Package privatemap builds the family's private map on the server: it extracts chosen areas from
// the Protomaps world build over HTTP range requests into $DATA_DIR/maps/private.pmtiles, fetches
// the matching glyphs, and runs that as one cancellable background job.
package privatemap

import (
	"errors"
	"fmt"
)

// MaxZoom is the deepest zoom extracted (MapLibre over-zooms beyond it).
const MaxZoom = 14

// Area is one selectable region of the catalogue.
type Area struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Bounds is [west, south, east, north] in degrees.
	Bounds [4]float64 `json:"bounds"`
	// EstBytes is a rough size of the extract at MaxZoom: static numbers measured with Estimate on
	// the 2026-12-13 Protomaps build (bounding rectangles, so they include bits of neighbouring
	// countries). They drift as OSM grows; good for "about 800 MB" in the picker only.
	EstBytes int64 `json:"est_bytes"`
}

const mb = int64(1) << 20

var catalogue = []Area{
	{"netherlands", "Netherlands", [4]float64{3.30, 50.74, 7.25, 53.60}, 785 * mb},
	{"belgium", "Belgium", [4]float64{2.50, 49.49, 6.42, 51.52}, 566 * mb},
	{"luxembourg", "Luxembourg", [4]float64{5.72, 49.43, 6.55, 50.19}, 60 * mb},
	{"germany", "Germany", [4]float64{5.85, 47.26, 15.05, 55.10}, 3481 * mb},
	{"france", "France", [4]float64{-5.20, 41.30, 9.60, 51.15}, 4553 * mb},
	{"united-kingdom", "United Kingdom", [4]float64{-8.70, 49.80, 1.80, 60.90}, 1493 * mb},
	{"spain", "Spain", [4]float64{-9.35, 35.90, 4.40, 43.85}, 1696 * mb},
	{"italy", "Italy", [4]float64{6.60, 35.45, 18.60, 47.15}, 2350 * mb},
	{"austria", "Austria", [4]float64{9.50, 46.35, 17.20, 49.05}, 1086 * mb},
	{"switzerland", "Switzerland", [4]float64{5.94, 45.80, 10.52, 47.82}, 510 * mb},
	{"denmark", "Denmark", [4]float64{8.00, 54.50, 15.20, 57.80}, 468 * mb},
}

// Catalogue returns a copy of the selectable areas.
func Catalogue() []Area { return append([]Area(nil), catalogue...) }

var (
	// ErrNoAreas means the request named no area.
	ErrNoAreas = errors.New("no areas chosen")
	// ErrUnknownArea means an id is not in the catalogue.
	ErrUnknownArea = errors.New("unknown area")
)

// Resolve maps ids to catalogue areas (deduplicated, in catalogue order).
func Resolve(ids []string) ([]Area, error) {
	if len(ids) == 0 {
		return nil, ErrNoAreas
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []Area
	for _, a := range catalogue {
		if want[a.ID] {
			out = append(out, a)
			delete(want, a.ID)
		}
	}
	if len(want) > 0 {
		for _, id := range ids {
			if want[id] {
				return nil, fmt.Errorf("%w: %q", ErrUnknownArea, id)
			}
		}
	}
	return out, nil
}

// BBoxes returns the bounding boxes of areas.
func BBoxes(as []Area) [][4]float64 {
	out := make([][4]float64, len(as))
	for i, a := range as {
		out[i] = a.Bounds
	}
	return out
}

// IDs returns the area ids.
func IDs(as []Area) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.ID
	}
	return out
}
