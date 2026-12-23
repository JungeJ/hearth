package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/JungeJ/hearth/server/internal/pmtiles"
)

const mapCacheControl = "private, max-age=86400"

var (
	fontstackRE = regexp.MustCompile(`^[A-Za-z0-9 ,-]{1,200}$`)
	fontRangeRE = regexp.MustCompile(`^\d{1,7}-\d{1,7}$`)
)

// privateMapInfo reports whether the owner-generated map file is usable (GET /config).
func (s *Server) privateMapInfo() privateMapDTO {
	r, mt, err := s.maps.Current()
	if err != nil {
		return privateMapDTO{}
	}
	h := r.Header
	b := [4]float64{h.MinLon, h.MinLat, h.MaxLon, h.MaxLat}
	u := mt.UTC().Format(time.RFC3339)
	return privateMapDTO{Available: true, Bounds: &b, UpdatedAt: &u}
}

func (s *Server) privateReader(w http.ResponseWriter) (*pmtiles.Reader, time.Time, bool) {
	r, mt, err := s.maps.Current()
	if err != nil {
		if !errors.Is(err, pmtiles.ErrNoFile) {
			s.log.Warn("private map unreadable", "err", err)
		}
		writeErr(w, http.StatusNotFound, "not_found", "no private map")
		return nil, time.Time{}, false
	}
	return r, mt, true
}

func (s *Server) handlePrivateTileJSON(w http.ResponseWriter, _ *http.Request) {
	r, mt, ok := s.privateReader(w)
	if !ok {
		return
	}
	h := r.Header
	tj := map[string]any{
		"tilejson": "3.0.0",
		"name":     "Hearth private map",
		"scheme":   "xyz",
		"format":   "pbf",
		// ?v= changes with every rebuild, so the 24 h tile cache cannot serve the old map.
		"tiles":       []string{fmt.Sprintf("%s/map/private/{z}/{x}/{y}.pbf?v=%d", strings.TrimRight(s.cfg.BaseURL, "/"), mt.Unix())},
		"minzoom":     h.MinZoom,
		"maxzoom":     h.MaxZoom,
		"bounds":      [4]float64{h.MinLon, h.MinLat, h.MaxLon, h.MaxLat},
		"center":      [3]float64{h.CenterLon, h.CenterLat, float64(h.CenterZoom)},
		"attribution": "© OpenStreetMap contributors · Protomaps",
	}
	if vl, ok := r.Metadata()["vector_layers"]; ok && len(vl) > 0 {
		tj["vector_layers"] = vl
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Last-Modified", mt.UTC().Format(http.TimeFormat))
	writeJSON(w, http.StatusOK, tj)
}

func (s *Server) handlePrivateTile(w http.ResponseWriter, req *http.Request) {
	y, ok := strings.CutSuffix(req.PathValue("y"), ".pbf")
	z, e1 := strconv.ParseUint(req.PathValue("z"), 10, 8)
	xv, e2 := strconv.ParseUint(req.PathValue("x"), 10, 32)
	yv, e3 := strconv.ParseUint(y, 10, 32)
	if !ok || e1 != nil || e2 != nil || e3 != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	r, mt, ok := s.privateReader(w)
	if !ok {
		return
	}
	b, err := r.Tile(uint32(z), uint32(xv), uint32(yv))
	switch {
	case errors.Is(err, pmtiles.ErrNoTile):
		w.Header().Set("Cache-Control", mapCacheControl)
		w.WriteHeader(http.StatusNoContent)
		return
	case err != nil:
		s.log.Warn("private map tile", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal", "tile read failed")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/x-protobuf")
	if r.Header.TileCompression == pmtiles.CompressionGzip {
		h.Set("Content-Encoding", "gzip")
	}
	h.Set("Cache-Control", mapCacheControl)
	h.Set("Last-Modified", mt.UTC().Format(http.TimeFormat))
	h.Set("Content-Length", strconv.Itoa(len(b)))
	_, _ = w.Write(b)
}

func (s *Server) handlePrivateFont(w http.ResponseWriter, req *http.Request) {
	stack, rng := req.PathValue("fontstack"), req.PathValue("rng")
	rng, ok := strings.CutSuffix(rng, ".pbf")
	if !ok || !fontstackRE.MatchString(stack) || !fontRangeRE.MatchString(rng) {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	root, err := os.OpenRoot(filepath.Join(s.cfg.DataDir, "maps", "fonts"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	defer root.Close()
	for _, name := range strings.Split(stack, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		f, err := root.Open(name + "/" + rng + ".pbf") // os.Root confines the open to the fonts dir
		if err != nil {
			continue
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.Header().Set("Cache-Control", mapCacheControl)
		w.Header().Set("Content-Length", fmt.Sprint(fi.Size()))
		_, _ = io.Copy(w, f)
		return
	}
	writeErr(w, http.StatusNotFound, "not_found", "not found")
}
