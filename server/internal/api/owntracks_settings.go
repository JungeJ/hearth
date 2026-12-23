package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"

	"github.com/JungeJ/hearth/server/internal/store"
)

// OwnTracks settings editable from the PWA. Only the keys below can ever be sent
// as a setConfiguration; connection keys (mode, url, auth, username, password, deviceId, tid,
// cmd, remoteConfiguration, allowRemoteLocation) are deliberately impossible to set.

type otLimit struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// otKeys lists the allow-listed keys in a stable order with their valid ranges.
var otKeys = []string{
	"monitoring", "locatorDisplacement", "locatorInterval", "moveModeLocatorInterval",
	"ping", "ignoreInaccurateLocations", "downgrade", "adapt",
}

var otLimits = map[string]otLimit{
	"monitoring":                {1, 2},     // 1 significant, 2 move
	"locatorDisplacement":       {50, 1000}, // metres
	"locatorInterval":           {30, 3600}, // seconds
	"moveModeLocatorInterval":   {5, 300},   // seconds
	"ping":                      {15, 120},  // minutes (Android heartbeat)
	"ignoreInaccurateLocations": {0, 1000},  // metres, 0 = off
	"downgrade":                 {0, 100},   // iOS: battery % that ends Move mode, 0 = off
	"adapt":                     {0, 120},   // iOS: minutes still before Move falls back, 0 = off
}

// otDefaults are the Balanced settings (= the setup payload).
var otDefaults = map[string]int{
	"monitoring": 1, "locatorDisplacement": 200, "locatorInterval": 300, "moveModeLocatorInterval": 10,
	"ping": 15, "ignoreInaccurateLocations": 250, "downgrade": 20, "adapt": 0,
}

// otLegacyHash is the baseline for phones that never received a setConfiguration: they were set
// up before ignoreInaccurateLocations (default 0) existed, so they get the new default once.
func otLegacyHash() string {
	m := make(map[string]int, len(otDefaults))
	for k, v := range otDefaults {
		m[k] = v
	}
	m["ignoreInaccurateLocations"] = 0
	return otHashVersion(m, 1) // payload version 1: the version before anything newer was sent
}

var otPresets = map[string]map[string]int{
	"battery":  {"locatorDisplacement": 500, "locatorInterval": 900, "ping": 30, "monitoring": 1},
	"balanced": {},
	"precise":  {"locatorDisplacement": 100, "locatorInterval": 120, "ping": 15, "monitoring": 1},
	"live":     {"monitoring": 2, "moveModeLocatorInterval": 10, "downgrade": 20},
	"custom":   nil,
}

var otLiveHours = map[int]bool{1: true, 2: true, 4: true, 8: true}

// otGeocodeProvider keeps Android from sending coordinates to Google's geocoder. Not user-editable.
const otGeocodeProvider = "None"

// otPinned are setup-payload switches Hearth depends on, resent with every setConfiguration so a
// phone where one was switched off (by hand, a reset or an app update) is repaired without
// reconnecting. Not user-editable, never connection keys: extendedData gives conn/SSID/BSSID
// (Wi-Fi anchoring), autostartOnBoot restarts tracking after a reboot, ignoreStaleLocations hides
// friends older than a day in OwnTracks (paused/left members), pegLocatorFastestIntervalToInterval
// (Android) stops OwnTracks taking every position other apps request (a location access every
// minute or two in Android's history while still; Hearth's GPS chain uses separate single fixes).
// Unknown keys are ignored per platform.
var otPinned = map[string]any{"extendedData": true, "autostartOnBoot": true, "ignoreStaleLocations": 1,
	"pegLocatorFastestIntervalToInterval": true}

// otPayloadVersion is part of every settings hash. Bump it when the setConfiguration payload gains
// keys or changes what a platform is sent, so every phone receives the new payload once.
// 2: otPinned added. 3: iOS is always sent ignoreInaccurateLocations 0 (Hearth filters on the
// server, see otSent). 4: iOS in significant mode gets adapt ≥ 2 (GPS-burst safety net).
// 5: pegLocatorFastestIntervalToInterval added to otPinned.
// 6: Android experimentalFeatures (motion sensor, otMotionFeature).
const otPayloadVersion = 6

// otMotionFeature makes OwnTracks Android (2.6.0) take one GPS fix and post it with t:"m" when the
// phone's significant-motion sensor (a very low-power wake-up sensor) fires, at most once per
// locatorInterval: how Hearth notices a departure within seconds (android_chain.go). Sent only with
// settings that record trips; the key replaces the app's whole list of experimental features.
const otMotionFeature = "requestLocationOnSignificantMotion"

// otIOSPlatform is the devices.platform of an OwnTracks iPhone.
const otIOSPlatform = "owntracks-ios"

// otSent returns the values that are actually sent to a phone of this platform. On iOS the
// phone-side ignoreInaccurateLocations is always 0: OwnTracks drops an inaccurate fix before it
// re-centres the follow region (docs/owntracks-notes.md 7a), which would stop the breadcrumbs.
// The user's setting stays stored and is the server-side threshold (otCoarseThreshold) for both
// platforms. An iPhone in significant mode also gets adapt of at least burstAdaptMin: Move mode
// only happens there during a GPS burst, and adapt ends it on the phone if the server's "back to
// significant" answer is lost (ios_bursts.go). The hash is computed from this map so it matches
// what the phone received.
func otSent(eff map[string]int, platform string) map[string]int {
	if platform != otIOSPlatform {
		return eff
	}
	m := make(map[string]int, len(eff))
	for k, v := range eff {
		m[k] = v
	}
	m["ignoreInaccurateLocations"] = 0
	if m["monitoring"] == 1 && m["adapt"] < burstAdaptMin {
		m["adapt"] = burstAdaptMin
	}
	return m
}

// otStored is the JSON kept in devices.owntracks_settings.
type otStored struct {
	Preset   string         `json:"preset"`
	Settings map[string]int `json:"settings,omitempty"` // custom only
}

func otPresetSettings(preset string, custom map[string]int) map[string]int {
	out := make(map[string]int, len(otDefaults))
	for k, v := range otDefaults {
		out[k] = v
	}
	src := otPresets[preset]
	if preset == "custom" {
		src = custom
	}
	for k, v := range src {
		if _, ok := otLimits[k]; ok {
			out[k] = v
		}
	}
	return out
}

func otHash(eff map[string]int) string { return otHashVersion(eff, otPayloadVersion) }

func otHashVersion(eff map[string]int, version int) string {
	keys := make([]string, 0, len(eff))
	for k := range eff {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	fmt.Fprintf(h, "payload=%d\n", version)
	for _, k := range keys {
		fmt.Fprintf(h, "%s=%d\n", k, eff[k])
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// otConfiguration is the full setConfiguration payload for eff (both apps merge per key).
func otConfiguration(eff map[string]int, platform string) map[string]any {
	eff = otSent(eff, platform)
	c := map[string]any{"_type": "configuration", "reverseGeocodeProvider": otGeocodeProvider}
	for k, v := range otPinned {
		c[k] = v
	}
	for _, k := range otKeys {
		c[k] = eff[k]
	}
	if platform != otIOSPlatform {
		// A comma-separated string: OwnTracks drops JSON arrays in setConfiguration without a word.
		c["experimentalFeatures"] = ""
		if eff["monitoring"] == 1 && sessionsWanted(eff) {
			c["experimentalFeatures"] = otMotionFeature
		}
	}
	return c
}

// otValidate checks a user-supplied settings map: allow-listed keys, integer values in range.
func otValidate(in map[string]any) (map[string]int, string) {
	out := make(map[string]int, len(in))
	for k, raw := range in {
		lim, ok := otLimits[k]
		if !ok {
			return nil, fmt.Sprintf("setting %q cannot be changed", k)
		}
		f, ok := raw.(float64)
		if !ok || f != math.Trunc(f) {
			return nil, fmt.Sprintf("%s must be a whole number", k)
		}
		if f < float64(lim.Min) || f > float64(lim.Max) {
			return nil, fmt.Sprintf("%s must be between %d and %d", k, lim.Min, lim.Max)
		}
		out[k] = int(f)
	}
	return out, ""
}

// otState is a device's settings after applying Live expiry.
type otState struct {
	row       *store.OwnTracksSettingsRow
	stored    otStored
	effective map[string]int
}

func parseOTStored(js string) otStored {
	var st otStored
	if js != "" {
		_ = json.Unmarshal([]byte(js), &st)
	}
	if _, ok := otPresets[st.Preset]; !ok || st.Preset == "" {
		return otStored{Preset: "balanced"}
	}
	return st
}

// loadOTSettings reads the device's settings; an expired Live mode is cleared (reverts to
// Balanced) so the next delivery sends the Balanced set exactly once.
func (s *Server) loadOTSettings(ctx context.Context, row *store.OwnTracksSettingsRow, now int64) otState {
	st := parseOTStored(row.JSON)
	if row.LiveUntil != nil && now >= *row.LiveUntil {
		st = otStored{Preset: "balanced"}
		if err := s.store.SetOwnTracksSettings(ctx, row.DeviceID, "", nil); err == nil {
			row.JSON, row.LiveUntil = "", nil
		}
	}
	if st.Preset == "live" && row.LiveUntil == nil {
		st = otStored{Preset: "balanced"} // live without an end never lingers
	}
	return otState{row: row, stored: st, effective: otPresetSettings(st.Preset, st.Settings)}
}

// pending reports whether the effective settings differ from what the phone last received.
func (o otState) pending() bool {
	last := o.row.Hash
	if last == "" {
		last = otLegacyHash()
	}
	return otHash(otSent(o.effective, o.row.Platform)) != last
}

// ---------------------------------------------------------------- API

type otStatusDTO struct {
	State       string `json:"state"` // pending | sent | active
	SentAt      *int64 `json:"sent_at"`
	ActiveSince *int64 `json:"active_since"`
}

type otSettingsDTO struct {
	Preset    string             `json:"preset"`
	Settings  map[string]int     `json:"settings"`
	Defaults  map[string]int     `json:"defaults"`
	Limits    map[string]otLimit `json:"limits"`
	LiveUntil *int64             `json:"live_until"`
	Platform  string             `json:"platform"`
	Status    otStatusDTO        `json:"status"`
}

type otSettingsIn struct {
	Preset    string         `json:"preset"`
	LiveHours int            `json:"live_hours"`
	Settings  map[string]any `json:"settings"`
}

func (s *Server) otSettingsDTO(o otState) otSettingsDTO {
	d := otSettingsDTO{
		Preset: o.stored.Preset, Settings: o.effective, Defaults: otDefaults, Limits: otLimits,
		LiveUntil: o.row.LiveUntil, Platform: "android",
		Status: otStatusDTO{State: "active"},
	}
	if o.row.Platform == "owntracks-ios" {
		d.Platform = "ios"
	}
	r := o.row
	switch {
	case o.pending():
		d.Status = otStatusDTO{State: "pending", SentAt: r.SentAt}
	case r.SentAt != nil && (r.ActiveAt == nil || *r.ActiveAt < *r.SentAt):
		d.Status = otStatusDTO{State: "sent", SentAt: r.SentAt}
	case r.SentAt != nil:
		d.Status = otStatusDTO{State: "active", SentAt: r.SentAt, ActiveSince: r.ActiveAt}
	}
	return d
}

func (s *Server) handleGetOTSettings(w http.ResponseWriter, r *http.Request) {
	row, err := s.store.GetOwnTracksSettings(r.Context(), userIDFrom(r.Context()), r.PathValue("id"))
	if storeErr(w, err) {
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	writeJSON(w, http.StatusOK, s.otSettingsDTO(s.loadOTSettings(r.Context(), row, s.now().Unix())))
}

func (s *Server) handlePutOTSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	row, err := s.store.GetOwnTracksSettings(ctx, userIDFrom(ctx), r.PathValue("id"))
	if storeErr(w, err) {
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	var in otSettingsIn
	if !decodeJSON(w, r, &in) {
		return
	}
	if _, ok := otPresets[in.Preset]; !ok || in.Preset == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "preset must be one of battery, balanced, precise, live, custom")
		return
	}
	if in.Settings != nil && in.Preset != "custom" {
		writeErr(w, http.StatusBadRequest, "bad_request", "settings are only accepted with preset custom")
		return
	}
	st := otStored{Preset: in.Preset}
	var liveUntil *int64
	switch in.Preset {
	case "live":
		if !otLiveHours[in.LiveHours] {
			writeErr(w, http.StatusBadRequest, "bad_request", "live_hours must be 1, 2, 4 or 8")
			return
		}
		lu := s.now().Unix() + int64(in.LiveHours)*3600
		liveUntil = &lu
	case "custom":
		vals, msg := otValidate(in.Settings)
		if msg != "" {
			writeErr(w, http.StatusBadRequest, "bad_request", msg)
			return
		}
		st.Settings = vals
	}
	if in.LiveHours != 0 && in.Preset != "live" {
		writeErr(w, http.StatusBadRequest, "bad_request", "live_hours is only accepted with preset live")
		return
	}
	stored := ""
	if in.Preset != "balanced" {
		b, _ := json.Marshal(st)
		stored = string(b)
	}
	if err := s.store.SetOwnTracksSettings(ctx, row.DeviceID, stored, liveUntil); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	row.JSON, row.LiveUntil = stored, liveUntil
	writeJSON(w, http.StatusOK, s.otSettingsDTO(s.loadOTSettings(ctx, row, s.now().Unix())))
}

// otDeliver returns the setConfiguration command when the device's effective settings differ
// from what it last received (storing the new hash), else nil.
func (s *Server) otDeliver(ctx context.Context, deviceID string, now int64) map[string]any {
	row, err := s.store.GetOwnTracksSettingsByDevice(ctx, deviceID)
	if err != nil {
		return nil
	}
	o := s.loadOTSettings(ctx, row, now)
	if !o.pending() {
		return nil
	}
	if err := s.store.MarkOwnTracksSettingsSent(ctx, deviceID, otHash(otSent(o.effective, o.row.Platform)), now); err != nil {
		return nil
	}
	return map[string]any{"_type": "cmd", "action": "setConfiguration", "configuration": otConfiguration(o.effective, o.row.Platform)}
}

// otApplyToSetup overlays a device's effective settings on the setup payload so a newly
// connected phone starts with them.
func (s *Server) otApplyToSetup(ctx context.Context, cfg map[string]any, deviceID string, now int64) {
	row, err := s.store.GetOwnTracksSettingsByDevice(ctx, deviceID)
	if err != nil {
		return
	}
	o := s.loadOTSettings(ctx, row, now)
	for k, v := range otConfiguration(o.effective, o.row.Platform) {
		if k != "_type" {
			cfg[k] = v
		}
	}
	// The setup payload already carries these values: nothing to deliver until they change.
	_ = s.store.SetOwnTracksSettingsHash(ctx, deviceID, otHash(otSent(o.effective, o.row.Platform)))
}

// otCoarseThreshold is the device's server-side accuracy limit in metres (the user-facing
// ignoreInaccurateLocations setting, default 250); 0 means no filter. A device without settings
// uses the default.
func (s *Server) otCoarseThreshold(ctx context.Context, deviceID string, now int64) float64 {
	row, err := s.store.GetOwnTracksSettingsByDevice(ctx, deviceID)
	if err != nil {
		return float64(otDefaults["ignoreInaccurateLocations"])
	}
	return float64(s.loadOTSettings(ctx, row, now).effective["ignoreInaccurateLocations"])
}
