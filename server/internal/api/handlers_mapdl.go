package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/JungeJ/hearth/server/internal/privatemap"
)

// requireAdmin lets only the server admin (users.is_admin, the first registrant) through; it writes
// the error response itself and returns false otherwise. The private map is one shared, large file
// on the server's disk, so no family owner may start or delete it.
func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	u, err := s.store.GetUser(r.Context(), userIDFrom(r.Context()))
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "unknown user")
		return false
	}
	if !u.IsAdmin {
		writeErr(w, http.StatusForbidden, "forbidden", "only the server admin can manage the private map")
		return false
	}
	return true
}

// requireMember lets only users who belong to at least one family read the private map's tiles.
func (s *Server) requireMember(next http.HandlerFunc) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		ms, _, err := s.store.ListMemberships(r.Context(), userIDFrom(r.Context()))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "db error")
			return
		}
		if len(ms) == 0 {
			writeErr(w, http.StatusForbidden, "forbidden", "join a family first")
			return
		}
		next(w, r)
	})
}

func (s *Server) privateMapStatus() privateMapStatusDTO {
	out := privateMapStatusDTO{Areas: []string{}, SizeBytes: s.pm.Size()}
	for _, a := range privatemap.Catalogue() {
		out.Catalogue = append(out.Catalogue, privateMapAreaDTO{ID: a.ID, Name: a.Name, Bounds: a.Bounds, EstBytes: a.EstBytes})
	}
	if r, mt, err := s.maps.Current(); err == nil {
		h := r.Header
		b := [4]float64{h.MinLon, h.MinLat, h.MaxLon, h.MaxLat}
		u := mt.UTC().Format(time.RFC3339)
		out.Available, out.Bounds, out.UpdatedAt = true, &b, &u
	}
	if info, ok := s.pm.Current(); ok {
		out.Areas = info.Areas
		if info.Build != "" {
			out.Build = &info.Build
		}
		if out.Available && !info.UpdatedAt.IsZero() {
			u := info.UpdatedAt.UTC().Format(time.RFC3339)
			out.UpdatedAt = &u
		}
	}
	j := s.pm.Status()
	out.Job = privateMapJobDTO{State: j.State, Areas: j.Areas, DoneBytes: j.DoneBytes, TotalBytes: j.TotalBytes}
	if j.StartedAt != nil {
		u := j.StartedAt.UTC().Format(time.RFC3339)
		out.Job.StartedAt = &u
	}
	if j.Error != "" {
		out.Job.Error = &j.Error
	}
	return out
}

func (s *Server) handlePrivateMapStatus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.privateMapStatus())
}

type privateMapDownloadReq struct {
	Areas []string `json:"areas"`
}

func (s *Server) handlePrivateMapDownload(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var req privateMapDownloadReq
	if !decodeJSON(w, r, &req) {
		return
	}
	switch err := s.pm.Start(req.Areas); {
	case err == nil:
		writeJSON(w, http.StatusAccepted, s.privateMapStatus())
	case errors.Is(err, privatemap.ErrBusy):
		writeErr(w, http.StatusConflict, "conflict", "a map download is already running")
	case errors.Is(err, privatemap.ErrNoAreas):
		writeErr(w, http.StatusBadRequest, "bad_request", "choose at least one area")
	case errors.Is(err, privatemap.ErrUnknownArea):
		writeErr(w, http.StatusBadRequest, "bad_request", "unknown area")
	case errors.Is(err, privatemap.ErrInsufficientStorage):
		writeErr(w, http.StatusInsufficientStorage, "insufficient_storage",
			"The server does not have enough free disk space for these areas. Choose fewer or smaller areas, or free up space on the server.")
	default:
		s.log.Warn("private map: cannot start download", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal", "cannot start the download")
	}
}

func (s *Server) handlePrivateMapCancel(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	s.pm.Cancel() // nothing running is fine: the call is idempotent
	writeJSON(w, http.StatusOK, s.privateMapStatus())
}

func (s *Server) handlePrivateMapDelete(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	switch err := s.pm.Delete(); {
	case err == nil:
		writeJSON(w, http.StatusOK, s.privateMapStatus())
	case errors.Is(err, privatemap.ErrBusy):
		writeErr(w, http.StatusConflict, "conflict", "a map download is running; cancel it first")
	default:
		s.log.Warn("private map: delete failed", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal", "cannot delete the private map")
	}
}
