package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/JungeJ/hearth/server/internal/store"
)

// Wi-Fi anchoring for places. A phone connected to a network anchored to place P is
// inside P: its stored position is pinned to P's centre and place evaluation cannot exit P.
// Only a keyed hash of the BSSID is ever stored or logged.

var octetRE = regexp.MustCompile(`^[0-9a-f]{1,2}$`)

// normalizeBSSID returns the canonical "aa:bb:cc:dd:ee:ff" form, or "" when b is not a MAC address.
// Separators may be ':' or '-'; every octet has 1-2 hex digits and is zero-padded, because Apple's
// NEHotspotNetwork.BSSID drops leading zeros ("0:1a:2b:3:4:5") while Android sends "00:1a:2b:03:04:05".
func normalizeBSSID(bssid string) string {
	b := strings.ToLower(strings.TrimSpace(bssid))
	b = strings.ReplaceAll(b, "-", ":")
	parts := strings.Split(b, ":")
	if len(parts) != 6 {
		return ""
	}
	for i, p := range parts {
		if !octetRE.MatchString(p) {
			return ""
		}
		if len(p) == 1 {
			parts[i] = "0" + p
		}
	}
	return strings.Join(parts, ":")
}

// wifiHash returns the keyed hash for a BSSID, or "" when it is empty, malformed or one of the
// placeholder values (Android reports 02:00:00:00:00:00 when it hides the real one). The same router
// gives the same hash from Android and iOS (see normalizeBSSID).
func (s *Server) wifiHash(bssid string) string {
	b := normalizeBSSID(bssid)
	if b == "" || b == "02:00:00:00:00:00" || b == "00:00:00:00:00:00" {
		return ""
	}
	mac := hmac.New(sha256.New, s.wifiKey())
	mac.Write([]byte(b))
	return hex.EncodeToString(mac.Sum(nil))
}

// wifiKey derives the hashing key from JWT_SECRET with a fixed context string.
func (s *Server) wifiKey() []byte {
	mac := hmac.New(sha256.New, []byte(s.cfg.JWTSecret))
	mac.Write([]byte("hearth-wifi-v1"))
	return mac.Sum(nil)
}

func cleanSSID(ssid string) string {
	ssid = strings.TrimSpace(ssid)
	if !utf8.ValidString(ssid) {
		return ""
	}
	if r := []rune(ssid); len(r) > 32 {
		ssid = string(r[:32])
	}
	return ssid
}

// anchorToWifi attaches the Wi-Fi hash to p and, when the network is anchored to a place of the
// user's primary family, pins p to that place (raw fix kept in RawLat/RawLon).
func (s *Server) anchorToWifi(ctx context.Context, uid string, p *store.Location, ssid, bssid string) {
	h := s.wifiHash(bssid)
	if h == "" {
		return
	}
	p.WifiHash, p.WifiSSID = h, cleanSSID(ssid)
	ms, _, err := s.store.ListMemberships(ctx, uid)
	if err != nil || len(ms) == 0 {
		return
	}
	pid, err := s.store.FindAnchorPlace(ctx, ms[0].FamilyID, uid, h)
	if err != nil || pid == "" {
		return
	}
	pl, err := s.store.GetPlace(ctx, pid)
	if err != nil {
		return
	}
	rl, rn := p.Lat, p.Lon
	acc := float64(pl.RadiusM)
	p.RawLat, p.RawLon = &rl, &rn
	p.Lat, p.Lon, p.AccuracyM = pl.Lat, pl.Lon, &acc
	p.AnchorPlaceID = pid
}

// ---- API ----

type placeWifiDTO struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	AccessPoints int    `json:"access_points"`
	AddedBy      string `json:"added_by"`
	CreatedAt    int64  `json:"created_at"`
}

type wifiSuggestionDTO struct {
	SuggestionID string `json:"suggestion_id"`
	Label        string `json:"label"`
	AccessPoints int    `json:"access_points"`
	Points       int64  `json:"points"`
	LastSeen     int64  `json:"last_seen"`
}

// wifiNetworkLabel is what people see for a network without a (visible) name.
const wifiUnnamed = "Unnamed network"

func wifiLabel(l string) string {
	if l == "" {
		return wifiUnnamed
	}
	return l
}

func toPlaceWifiDTO(g *store.WifiAnchorGroup) placeWifiDTO {
	return placeWifiDTO{ID: g.Key, Label: wifiLabel(g.Label), AccessPoints: len(g.Hashes), AddedBy: g.AddedBy, CreatedAt: g.CreatedAt}
}

// wifiPlace loads the place and checks the caller is a member of its family. Any member may change a
// place and its Wi-Fi.
func (s *Server) wifiPlace(w http.ResponseWriter, r *http.Request) (*store.Place, bool) {
	p, err := s.store.GetPlace(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return nil, false
	}
	if _, ok := s.membership(w, r, p.FamilyID); !ok {
		return nil, false
	}
	return p, true
}

func (s *Server) handleListPlaceWifi(w http.ResponseWriter, r *http.Request) {
	p, ok := s.wifiPlace(w, r)
	if !ok {
		return
	}
	rows, err := s.store.ListPlaceWifi(r.Context(), p.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	groups := store.GroupPlaceWifi(rows)
	out := make([]placeWifiDTO, 0, len(groups))
	for _, g := range groups {
		out = append(out, toPlaceWifiDTO(g))
	}
	writeJSON(w, http.StatusOK, map[string]any{"wifi": out})
}

func (s *Server) handleWifiSuggestions(w http.ResponseWriter, r *http.Request) {
	p, ok := s.wifiPlace(w, r)
	if !ok {
		return
	}
	rows, err := s.store.ListWifiSuggestions(r.Context(), p.ID, s.now().Unix()-store.WifiSightingDays*86400)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	out := make([]wifiSuggestionDTO, 0, len(rows))
	for _, x := range rows {
		out = append(out, wifiSuggestionDTO{SuggestionID: x.Key, Label: wifiLabel(x.Label), AccessPoints: len(x.Hashes), Points: x.Points, LastSeen: x.LastSeen})
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": out})
}

// handleAddPlaceWifi anchors a suggested network: every access point of that name seen at the place.
func (s *Server) handleAddPlaceWifi(w http.ResponseWriter, r *http.Request) {
	p, ok := s.wifiPlace(w, r)
	if !ok {
		return
	}
	var req struct {
		SuggestionID string `json:"suggestion_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	sugs, err := s.store.ListWifiSuggestions(r.Context(), p.ID, s.now().Unix()-store.WifiSightingDays*86400)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	for _, x := range sugs {
		if x.Key != req.SuggestionID {
			continue
		}
		now := s.now().Unix()
		rows := make([]*store.PlaceWifi, 0, len(x.Hashes))
		for _, h := range x.Hashes {
			rows = append(rows, &store.PlaceWifi{PlaceID: p.ID, BSSIDHash: h, Label: x.Label, AddedBy: userIDFrom(r.Context()), CreatedAt: now})
		}
		if err := s.store.AddPlaceWifiAll(r.Context(), rows); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "db error")
			return
		}
		g := store.GroupPlaceWifi(rows)[0]
		writeJSON(w, http.StatusCreated, toPlaceWifiDTO(g))
		return
	}
	writeErr(w, http.StatusBadRequest, "bad_request", "unknown suggestion")
}

// handleDeletePlaceWifi removes a network (all its access points) from the place.
func (s *Server) handleDeletePlaceWifi(w http.ResponseWriter, r *http.Request) {
	p, ok := s.wifiPlace(w, r)
	if !ok {
		return
	}
	rows, err := s.store.ListPlaceWifi(r.Context(), p.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	for _, g := range store.GroupPlaceWifi(rows) {
		if g.Key != r.PathValue("wifiId") {
			continue
		}
		if err := s.store.DeletePlaceWifiAll(r.Context(), p.ID, g.Hashes); storeErr(w, err) {
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeErr(w, http.StatusNotFound, "not_found", "not found")
}
