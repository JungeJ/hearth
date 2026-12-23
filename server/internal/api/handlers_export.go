package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"github.com/JungeJ/hearth/server/internal/store"
)

// GET /api/v1/me/export: everything Hearth stores about the caller, as one JSON download.
// Secrets (password hash, token hashes, push keys, Wi-Fi hashes) are never included. Locations are
// streamed row by row, so a large history does not sit in memory.

type exportProfile struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	DisplayName   string `json:"display_name"`
	AvatarColor   string `json:"avatar_color"`
	HasAvatar     bool   `json:"has_avatar"`
	AvatarVersion int64  `json:"avatar_version"`
	TZ            string `json:"tz"`
	IsAdmin       bool   `json:"is_admin"`
	CreatedAt     int64  `json:"created_at"`
}

type exportLocation struct {
	Lat             float64  `json:"lat"`
	Lon             float64  `json:"lon"`
	AccuracyM       *float64 `json:"accuracy_m"`
	SpeedMps        *float64 `json:"speed_mps"`
	HeadingDeg      *float64 `json:"heading_deg"`
	AltitudeM       *float64 `json:"altitude_m"`
	BatteryPct      *int64   `json:"battery_pct"`
	BatteryCharging *bool    `json:"battery_charging"`
	RecordedAt      int64    `json:"recorded_at"`
	ReceivedAt      int64    `json:"received_at"`
	Source          string   `json:"source"`
	Stationary      bool     `json:"stationary"`
	RawLat          *float64 `json:"raw_lat"` // the phone's own fix when the stored point was pinned to a place
	RawLon          *float64 `json:"raw_lon"`
	Coarse          bool     `json:"coarse"` // too inaccurate to place you: kept here, never shown on the map
}

type exportPlaceEvent struct {
	PlaceID    string  `json:"place_id"`
	PlaceName  string  `json:"place_name"`
	Kind       string  `json:"kind"`
	OccurredAt int64   `json:"occurred_at"`
	Lat        float64 `json:"lat"`
	Lon        float64 `json:"lon"`
}

type exportNotification struct {
	FamilyID  string         `json:"family_id"`
	Kind      string         `json:"kind"`
	Message   string         `json:"message"`
	Payload   map[string]any `json:"payload"`
	CreatedAt int64          `json:"created_at"`
}

type exportDevice struct {
	ID                  string          `json:"id"`
	Platform            string          `json:"platform"`
	Model               string          `json:"model"`
	AppVersion          string          `json:"app_version"`
	EngineProfile       string          `json:"engine_profile"`
	LastSeenAt          int64           `json:"last_seen_at"`
	LastBatteryPct      *int64          `json:"last_battery_pct"`
	LastBatteryCharging bool            `json:"last_battery_charging"`
	LastConn            *string         `json:"last_conn"`
	LastWifiSSID        *string         `json:"last_wifi_ssid"`
	LastWifiAt          *int64          `json:"last_wifi_at"`
	OwnTracksSettings   json.RawMessage `json:"owntracks_settings"`
}

type exportPush struct {
	EndpointHost string `json:"endpoint_host"`
	UserAgent    string `json:"user_agent"`
	CreatedAt    int64  `json:"created_at"`
	LastOKAt     *int64 `json:"last_ok_at"`
}

type exportSighting struct {
	PlaceID string `json:"place_id"`
	SSID    string `json:"ssid"`
	SeenAt  int64  `json:"seen_at"`
}

func (s *Server) handleExportMe(w http.ResponseWriter, r *http.Request) {
	uid := userIDFrom(r.Context())
	if !s.exportLimiter.allow(uid, s.now()) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "you can download your data 3 times per hour")
		return
	}
	ctx := r.Context()
	u, err := s.store.GetUser(ctx, uid)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "unknown user")
		return
	}
	// Everything except the locations is small: gather it first so a failure is still a clean 500.
	ms, fams, err := s.store.ListMemberships(ctx, uid)
	if err != nil {
		s.exportFailed(w, err)
		return
	}
	memberships := make([]membershipDTO, 0, len(ms))
	for i := range ms {
		memberships = append(memberships, toMembershipDTO(ms[i], fams[i]))
	}
	pe, err := s.store.ListPlaceEventsForExport(ctx, uid)
	if err != nil {
		s.exportFailed(w, err)
		return
	}
	events := make([]exportPlaceEvent, 0, len(pe))
	for _, e := range pe {
		events = append(events, exportPlaceEvent{PlaceID: e.PlaceID, PlaceName: e.PlaceName, Kind: e.Kind, OccurredAt: e.OccurredAt, Lat: e.Lat, Lon: e.Lon})
	}
	ns, err := s.store.ListNotificationsByActor(ctx, uid)
	if err != nil {
		s.exportFailed(w, err)
		return
	}
	notes := make([]exportNotification, 0, len(ns))
	for _, n := range ns {
		p := map[string]any{}
		_ = json.Unmarshal([]byte(n.Payload), &p)
		notes = append(notes, exportNotification{FamilyID: n.FamilyID, Kind: n.Kind, Message: n.Message, Payload: p, CreatedAt: n.CreatedAt})
	}
	devs, err := s.store.ListDevicesForExport(ctx, uid)
	if err != nil {
		s.exportFailed(w, err)
		return
	}
	devices := make([]exportDevice, 0, len(devs))
	for _, d := range devs {
		ed := exportDevice{ID: d.ID, Platform: d.Platform, Model: d.Model, AppVersion: d.AppVersion, EngineProfile: d.EngineProfile,
			LastSeenAt: d.LastSeenAt, LastBatteryPct: d.LastBatteryPct, LastBatteryCharging: d.LastBatteryCharging,
			LastConn: d.LastConn, LastWifiSSID: d.LastWifiSSID, LastWifiAt: d.LastWifiAt,
			OwnTracksSettings: json.RawMessage("null")}
		if d.OwnTracksSettings != "" && json.Valid([]byte(d.OwnTracksSettings)) {
			ed.OwnTracksSettings = json.RawMessage(d.OwnTracksSettings)
		}
		devices = append(devices, ed)
	}
	toks, err := s.store.ListDeviceTokens(ctx, uid)
	if err != nil {
		s.exportFailed(w, err)
		return
	}
	tokens := make([]deviceTokenDTO, 0, len(toks))
	for _, t := range toks {
		tokens = append(tokens, toDeviceTokenDTO(t)) // metadata only: the secret was never stored
	}
	pushRows, err := s.store.ListPushForExport(ctx, uid)
	if err != nil {
		s.exportFailed(w, err)
		return
	}
	pushes := make([]exportPush, 0, len(pushRows))
	for _, p := range pushRows {
		host := ""
		if pu, err := url.Parse(p.Endpoint); err == nil {
			host = pu.Host
		}
		pushes = append(pushes, exportPush{EndpointHost: host, UserAgent: p.UA, CreatedAt: p.CreatedAt, LastOKAt: p.LastOKAt})
	}
	sights, err := s.store.ListSightingsForExport(ctx, uid)
	if err != nil {
		s.exportFailed(w, err)
		return
	}
	wifi := make([]exportSighting, 0, len(sights))
	for _, x := range sights {
		wifi = append(wifi, exportSighting{PlaceID: x.PlaceID, SSID: x.SSID, SeenAt: x.SeenAt})
	}
	prefs, err := s.store.GetPushPrefs(ctx, uid)
	if err != nil {
		s.exportFailed(w, err)
		return
	}

	now := s.now().UTC()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="hearth-my-data-`+now.Format("2006-01-02")+`.json"`)
	w.Header().Set("Cache-Control", "no-store")
	bw := bufio.NewWriterSize(w, 64<<10)
	enc := func(key string, v any) {
		k, _ := json.Marshal(key)
		b, _ := json.Marshal(v)
		_, _ = bw.Write(k)
		_ = bw.WriteByte(':')
		_, _ = bw.Write(b)
		_ = bw.WriteByte(',')
	}
	_, _ = bw.WriteString(`{`)
	enc("format", "hearth-export/1")
	enc("exported_at", now.Format(time.RFC3339))
	enc("profile", exportProfile{ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, AvatarColor: u.AvatarColor,
		HasAvatar: u.AvatarPath != "", AvatarVersion: u.AvatarVersion, TZ: u.TZ, IsAdmin: u.IsAdmin, CreatedAt: u.CreatedAt})
	enc("memberships", memberships)
	enc("place_events", events)
	enc("notifications", notes)
	enc("devices", devices)
	enc("device_tokens", tokens)
	enc("push_subscriptions", pushes)
	enc("wifi_sightings", wifi)
	enc("push_prefs", map[string]bool{"arrivals": prefs.Arrivals, "pings": prefs.Pings, "battery": prefs.Battery})
	_, _ = bw.WriteString(`"locations":[`)
	first := true
	err = s.store.StreamLocations(ctx, uid, func(l *store.ExportLocation) error {
		b, merr := json.Marshal(exportLocation{Lat: l.Lat, Lon: l.Lon, AccuracyM: l.AccuracyM, SpeedMps: l.SpeedMps,
			HeadingDeg: l.HeadingDeg, AltitudeM: l.AltitudeM, BatteryPct: l.BatteryPct, BatteryCharging: l.BatteryCharging,
			RecordedAt: l.RecordedAt, ReceivedAt: l.ServerAt, Source: l.Source, Stationary: l.Stationary, RawLat: l.RawLatV, RawLon: l.RawLonV, Coarse: l.Coarse})
		if merr != nil {
			return merr
		}
		if !first {
			_ = bw.WriteByte(',')
		}
		first = false
		_, werr := bw.Write(b)
		return werr
	})
	if err != nil {
		// Headers are gone; a truncated body is invalid JSON, which tells the client it failed.
		s.log.Warn("export aborted", "err", err)
		_ = bw.Flush()
		return
	}
	_, _ = bw.WriteString(`]}`)
	_ = bw.Flush()
}

func (s *Server) exportFailed(w http.ResponseWriter, err error) {
	s.log.Warn("export", "err", err)
	writeErr(w, http.StatusInternalServerError, "internal", "db error")
}
