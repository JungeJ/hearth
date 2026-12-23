package api

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/JungeJ/hearth/server/internal/auth"
	"github.com/JungeJ/hearth/server/internal/geo"
	"github.com/JungeJ/hearth/server/internal/state"
	"github.com/JungeJ/hearth/server/internal/store"
)

type ctxKey int

const userIDKey ctxKey = 1

func userIDFrom(ctx context.Context) string {
	v, _ := ctx.Value(userIDKey).(string)
	return v
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController (used by coder/websocket) reach Hijack/Flush.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("hijack not supported")
	}
	return h.Hijack()
}

func (s *Server) withMiddleware(next http.Handler) http.Handler {
	return s.recoverMW(s.logMW(s.requestIDMW(s.deadlineMW(next))))
}

func (s *Server) recoverMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "err", rec, "path", r.URL.Path)
				writeErr(w, http.StatusInternalServerError, "internal", "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requestIDMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		id := hex.EncodeToString(b)
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status == http.StatusTooManyRequests {
			s.audit("rate limited", "method", r.Method, "path", r.URL.Path, "ip", s.clientIP(r))
		}
		if s.log.Enabled(r.Context(), slog.LevelDebug) || sw.status >= 400 {
			s.log.Debug("http", "method", r.Method, "path", r.URL.Path, "status", sw.status, "ms", time.Since(start).Milliseconds())
		}
	})
}

// requireAuth wraps a handler with bearer JWT validation.
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Bearer ") {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "missing bearer token")
			return
		}
		uid, err := s.auth.ParseAccess(strings.TrimPrefix(h, "Bearer "))
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token")
			return
		}
		ok, err := s.store.UserExists(r.Context(), uid)
		if err != nil || !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "unknown user")
			return
		}
		ctx := context.WithValue(r.Context(), userIDKey, uid)
		next(w, r.WithContext(ctx))
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errorEnvelope{Error: errorBody{Code: code, Message: msg}})
}

func storeErr(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return true
	case errors.Is(err, store.ErrConflict):
		writeErr(w, http.StatusConflict, "conflict", "already exists")
		return true
	}
	return false
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 256*1024)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return false
	}
	return true
}

func nowUnix() int64 { return time.Now().Unix() }

// rateLimiter is a fixed-window limiter keyed by string (bounded memory; see auth.LoginLimiter).
type rateLimiter struct{ *auth.LoginLimiter }

func newRateLimiter(max int, period time.Duration) *rateLimiter {
	return &rateLimiter{auth.NewLoginLimiter(max, period)}
}

func (l *rateLimiter) allow(key string, now time.Time) bool { return l.Allow(key, now) }

// buildMemberSummary assembles a member card as seen by viewerID ("" = every other member, used for
// broadcasts). While a member has paused sharing nobody but themselves gets their location, place,
// stationary time or distance; the card still says "paused" with battery and last-seen.
func (s *Server) buildMemberSummary(ctx context.Context, viewerID, familyID string, u *store.User, m *store.Membership, requesterLast *store.Location) *memberSummaryDTO {
	hide := m.SharingPaused && viewerID != u.ID
	sum := &memberSummaryDTO{
		User:          toUserDTO(u),
		Role:          m.Role,
		SharingPaused: m.SharingPaused,
		PausedAt:      m.PausedAt,
		State:         "stale",
	}
	var lastSeen int64
	offlineAfter := state.OfflineAfterDefault
	if dev, err := s.store.GetLatestDevice(ctx, u.ID); err == nil {
		offlineAfter = state.OfflineAfter(dev.Platform)
		sum.BatteryPct = dev.LastBatteryPct
		sum.BatteryCharging = dev.LastBatteryCharging
		lastSeen = dev.LastSeenAt
		sum.Device = &deviceInfoDTO{Platform: dev.Platform, Model: dev.Model, AppVersion: dev.AppVersion}
	}
	sum.LastSeenAt = lastSeen
	var last *store.Location
	if l, err := s.store.GetLastLocation(ctx, u.ID); err == nil {
		last = l
		if !hide {
			sum.LastLocation = toLocationDTO(l)
		}
		// Fall back to point data when no device row exists yet (engine-only installs).
		if sum.BatteryPct == nil {
			sum.BatteryPct = l.BatteryPct
		}
		if !sum.BatteryCharging && l.BatteryCharging != nil {
			sum.BatteryCharging = *l.BatteryCharging
		}
		if lastSeen == 0 {
			lastSeen = l.ServerAt
		}
		if requesterLast != nil && !hide {
			d := geoDistance(requesterLast.Lat, requesterLast.Lon, l.Lat, l.Lon)
			sum.DistanceM = &d
		}
	}
	sum.LastSeenAt = lastSeen
	if ms, err := s.store.GetMemberState(ctx, u.ID); err == nil && !hide {
		sum.StationarySince = ms.StationarySince
		if ms.CurrentPlaceID != nil {
			if p, err := s.store.GetPlace(ctx, *ms.CurrentPlaceID); err == nil {
				sum.CurrentPlace = &placeLiteDTO{ID: p.ID, Name: p.Name, Icon: p.Icon}
			}
		}
	}
	var lastPointAt int64
	moving := false
	if last != nil {
		lastPointAt = last.RecordedAt
		moving = !last.Stationary
	}
	sum.State = state.DeriveWithin(m.SharingPaused, lastSeen, lastPointAt, moving, nowUnix(), offlineAfter)
	return sum
}

func toUserDTO(u *store.User) userDTO {
	return userDTO{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, AvatarColor: u.AvatarColor,
		AvatarVersion: u.AvatarVersion, TZ: u.TZ, IsAdmin: u.IsAdmin, CreatedAt: u.CreatedAt}
}

func toFamilyDTO(f *store.Family) familyDTO {
	return familyDTO{ID: f.ID, Name: f.Name, RetentionDays: f.RetentionDays, BatteryAlertPct: f.BatteryAlertPct, CreatedAt: f.CreatedAt}
}

func toMembershipDTO(m *store.Membership, f *store.Family) membershipDTO {
	return membershipDTO{Family: toFamilyDTO(f), Role: m.Role, SharingPaused: m.SharingPaused, PausedAt: m.PausedAt, JoinedAt: m.JoinedAt}
}

func toDeviceDTO(d *store.Device) deviceDTO {
	return deviceDTO{ID: d.ID, Platform: d.Platform, Model: d.Model, AppVersion: d.AppVersion, EngineProfile: d.EngineProfile, LastSeenAt: d.LastSeenAt}
}

func toLocationDTO(l *store.Location) *locationDTO {
	return &locationDTO{
		Lat: l.Lat, Lon: l.Lon, AccuracyM: l.AccuracyM, SpeedMps: l.SpeedMps, HeadingDeg: l.HeadingDeg,
		AltitudeM: l.AltitudeM, BatteryPct: l.BatteryPct, BatteryCharging: l.BatteryCharging,
		RecordedAt: l.RecordedAt, Source: l.Source, Stationary: l.Stationary,
	}
}

func toPlaceDTO(p *store.Place) placeDTO {
	ids := []string{}
	aud := "all"
	if p.Audience == "some" {
		aud = "some"
		ids = append(ids, p.MemberIDs...)
	}
	return placeDTO{ID: p.ID, FamilyID: p.FamilyID, Name: p.Name, Lat: p.Lat, Lon: p.Lon, RadiusM: p.RadiusM, Icon: p.Icon, CreatedAt: p.CreatedAt, CreatedBy: p.CreatedBy,
		Audience: aud, MemberIDs: ids}
}

// placeAppliesTo reports whether place p applies to the member: every member for audience "all", only
// the chosen ones for "some" (no ids = nobody). Every place evaluation, Wi-Fi anchor, phone waypoint and
// member list goes through it.
func placeAppliesTo(p *store.Place, userID string) bool { return p.AppliesTo(userID) }

// placesFor returns the places that apply to the member.
func placesFor(places []*store.Place, userID string) []*store.Place {
	out := make([]*store.Place, 0, len(places))
	for _, p := range places {
		if placeAppliesTo(p, userID) {
			out = append(out, p)
		}
	}
	return out
}

func toFeedDTO(r *store.FeedRow) *feedEntryDTO {
	payload := map[string]any{}
	_ = json.Unmarshal([]byte(r.Payload), &payload)
	var actorName *string
	if r.ActorName != "" {
		n := r.ActorName
		actorName = &n
	}
	return &feedEntryDTO{ID: r.ID, Kind: r.Kind, ActorUserID: r.ActorUserID, ActorName: actorName,
		Message: r.Message, Payload: payload, CreatedAt: r.CreatedAt}
}

// geoDistance is a thin helper to avoid importing geo in DTO conversion spots.
func geoDistance(aLat, aLon, bLat, bLon float64) float64 {
	return geo.Haversine(aLat, aLon, bLat, bLon)
}

// tokenBucket is a keyed token bucket: burst tokens, refilled at refill per minute.
type tokenBucket struct {
	mu     sync.Mutex
	burst  float64
	perSec float64
	m      map[string]*bucket
}

type bucket struct {
	tokens float64
	at     time.Time
}

func newTokenBucket(burst int, refillPerMinute int) *tokenBucket {
	return &tokenBucket{burst: float64(burst), perSec: float64(refillPerMinute) / 60, m: map[string]*bucket{}}
}

func (t *tokenBucket) allow(key string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	b, ok := t.m[key]
	if !ok {
		b = &bucket{tokens: t.burst, at: now}
		t.m[key] = b
	}
	if el := now.Sub(b.at).Seconds(); el > 0 {
		b.tokens = min(t.burst, b.tokens+el*t.perSec)
		b.at = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
