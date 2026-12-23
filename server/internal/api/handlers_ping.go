package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/JungeJ/hearth/server/internal/store"
)

const (
	pingTTLSeconds   = 600 // a ping stays open this long
	pingFreshSeconds = 120 // no ping when the member's location is younger than this
)

type pushPrefsDTO struct {
	Arrivals bool `json:"arrivals"`
	Pings    bool `json:"pings"`
	Battery  bool `json:"battery"`
}

func (s *Server) handleGetPushPrefs(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetPushPrefs(r.Context(), userIDFrom(r.Context()))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	writeJSON(w, http.StatusOK, pushPrefsDTO{Arrivals: p.Arrivals, Pings: p.Pings, Battery: p.Battery})
}

func (s *Server) handlePutPushPrefs(w http.ResponseWriter, r *http.Request) {
	var req pushPrefsDTO
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.store.SetPushPrefs(r.Context(), userIDFrom(r.Context()),
		store.PushPrefs{Arrivals: req.Arrivals, Pings: req.Pings, Battery: req.Battery}); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	writeJSON(w, http.StatusOK, req)
}

type pingResultDTO struct {
	// accepted | fresh (location under 2 min old, nothing sent) | paused (member paused sharing)
	Status        string `json:"status"`
	PingID        *int64 `json:"ping_id,omitempty"`
	ExpiresAt     *int64 `json:"expires_at,omitempty"`
	TargetHasPush bool   `json:"target_has_push"`
}

type pingInfoDTO struct {
	ID          int64  `json:"id"`
	Status      string `json:"status"` // pending | fulfilled | expired
	RequestedBy struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"requested_by"`
	CreatedAt   int64  `json:"created_at"`
	ExpiresAt   int64  `json:"expires_at"`
	FulfilledAt *int64 `json:"fulfilled_at"`
}

// handleGetPing lets the pinged member read one ping (the share screen opened from the push).
func (s *Server) handleGetPing(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	p, err := s.store.GetPing(r.Context(), id)
	if err != nil || p.TargetUserID != userIDFrom(r.Context()) {
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusInternalServerError, "internal", "db error")
			return
		}
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	out := pingInfoDTO{ID: p.ID, Status: "pending", CreatedAt: p.CreatedAt, ExpiresAt: p.ExpiresAt, FulfilledAt: p.FulfilledAt}
	out.RequestedBy.ID = p.RequestedBy
	if u, err := s.store.GetUser(r.Context(), p.RequestedBy); err == nil {
		out.RequestedBy.DisplayName = u.DisplayName
	}
	switch {
	case p.FulfilledAt != nil:
		out.Status = "fulfilled"
	case p.ExpiresAt <= s.now().Unix():
		out.Status = "expired"
	}
	writeJSON(w, http.StatusOK, out)
}
