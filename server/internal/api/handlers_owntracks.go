package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode"

	"github.com/JungeJ/hearth/server/internal/auth"
	"github.com/JungeJ/hearth/server/internal/store"
)

// ---------------------------------------------------------------- device tokens

type deviceTokenCreateDTO struct {
	Label    string `json:"label"`
	Platform string `json:"platform"`
}

type deviceTokenDTO struct {
	ID             string  `json:"id"`
	DeviceID       string  `json:"device_id"`
	Platform       string  `json:"platform"`
	Label          string  `json:"label"`
	CreatedAt      int64   `json:"created_at"`
	LastUsedAt     *int64  `json:"last_used_at"`
	RevokedAt      *int64  `json:"revoked_at"`
	LastBatteryPct *int64  `json:"last_battery_pct"`
	LastTrigger    *string `json:"last_trigger"`
	LastConn       *string `json:"last_conn"`
	LastWifiSSID   *string `json:"last_wifi_ssid"`
	LastWifiAt     *int64  `json:"last_wifi_at"`
	// iPhone GPS bursts (ios_bursts.go), for Settings → Phones; nil for Android.
	GPSBursts *gpsBurstsDTO `json:"gps_bursts,omitempty"`
}

type gpsBurstsDTO struct {
	Enabled      bool   `json:"enabled"` // significant-mode settings (Live already has GPS on)
	Mode         *int   `json:"mode"`    // OwnTracks monitoring mode of the latest report
	Active       bool   `json:"active"`  // a burst is running
	Today        int    `json:"today"`
	GPSSecsToday int64  `json:"gps_secs_today"`
	BudgetSecs   int64  `json:"budget_secs"`
	LastResult   string `json:"last_result"` // moved | still | no_fix | ""
	LastAt       *int64 `json:"last_at"`
	LastSecs     *int64 `json:"last_secs"`
	BackoffUntil *int64 `json:"backoff_until"` // no burst on weak evidence before this
	// GPS while moving (sessions).
	MovingEnabled    bool  `json:"moving_enabled"`
	InSession        bool  `json:"in_session"`
	TripsToday       int   `json:"trips_today"`
	MovingSecsToday  int64 `json:"moving_secs_today"`
	MovingBudgetSecs int64 `json:"moving_budget_secs"`
}

func (s *Server) gpsBurstsDiag(ctx context.Context, deviceID string, now int64) *gpsBurstsDTO {
	row, err := s.store.GetOwnTracksSettingsByDevice(ctx, deviceID)
	if err != nil || row.Platform != otIOSPlatform {
		return nil
	}
	st, err := s.store.GetBurstState(ctx, deviceID)
	if err != nil {
		return nil
	}
	eff := s.loadOTSettings(ctx, row, now).effective
	d := &gpsBurstsDTO{
		Enabled: burstWanted(row.Platform, eff), Mode: st.LastMode, Active: st.StartedAt != nil,
		BudgetSecs: burstBudget(eff), LastResult: st.LastResult, LastAt: st.LastAt, LastSecs: st.LastSecs,
	}
	d.MovingEnabled, d.InSession, d.MovingBudgetSecs = d.Enabled && sessionsWanted(eff), st.SessionSince != nil, sessionBudgetSecs
	if st.Day == now/86400 {
		d.Today, d.GPSSecsToday = st.Count, st.GPSSecs
		d.TripsToday, d.MovingSecsToday = st.SessCount, st.SessSecs
	}
	if st.SessionSince != nil {
		d.MovingSecsToday += max(st.SessLastAt-*st.SessionSince, 0)
	}
	if st.NextAt > now {
		v := st.NextAt
		d.BackoffUntil = &v
	}
	return d
}

type deviceTokenCreatedDTO struct {
	Token       string         `json:"token"`
	DeviceToken deviceTokenDTO `json:"device_token"`
	Username    string         `json:"username"`
	URL         string         `json:"url"`
	Config      map[string]any `json:"config"`
	ConfigURL   string         `json:"config_url"`
}

func toDeviceTokenDTO(t *store.DeviceToken) deviceTokenDTO {
	return deviceTokenDTO{
		ID: t.ID, DeviceID: t.DeviceID, Platform: t.Platform, Label: t.Label, CreatedAt: t.CreatedAt,
		LastUsedAt: t.LastUsedAt, RevokedAt: t.RevokedAt, LastBatteryPct: t.LastBatteryPct, LastTrigger: t.LastTrigger,
		LastConn: t.LastConn, LastWifiSSID: t.LastWifiSSID, LastWifiAt: t.LastWifiAt,
	}
}

func (s *Server) handleCreateDeviceToken(w http.ResponseWriter, r *http.Request) {
	uid := userIDFrom(r.Context())
	var req deviceTokenCreateDTO
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Platform != "ios" && req.Platform != "android" {
		writeErr(w, http.StatusBadRequest, "bad_request", "platform must be ios or android")
		return
	}
	req.Label = strings.TrimSpace(req.Label)
	if len(req.Label) > 60 {
		writeErr(w, http.StatusBadRequest, "bad_request", "label too long")
		return
	}
	u, err := s.store.GetUser(r.Context(), uid)
	if storeErr(w, err) {
		return
	}
	if req.Label == "" {
		req.Label = u.DisplayName + "'s phone"
	}
	raw, hash, err := auth.NewOpaqueToken()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "token failure")
		return
	}
	platform := "owntracks-" + req.Platform
	t, err := s.store.CreateOwnTracksToken(r.Context(), newID(), newID(), uid, platform, req.Label, hash, s.now().Unix())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	cfg := s.ownTracksConfig(u, t.DeviceID, s.ownTID(r.Context(), u), raw)
	s.otApplyToSetup(r.Context(), cfg, t.DeviceID, s.now().Unix())
	writeJSON(w, http.StatusCreated, deviceTokenCreatedDTO{
		Token: raw, DeviceToken: toDeviceTokenDTO(t), Username: u.Username,
		URL: cfg["url"].(string), Config: cfg, ConfigURL: ownTracksConfigURL(cfg),
	})
}

func (s *Server) handleListDeviceTokens(w http.ResponseWriter, r *http.Request) {
	ts, err := s.store.ListDeviceTokens(r.Context(), userIDFrom(r.Context()))
	if storeErr(w, err) {
		return
	}
	out := make([]deviceTokenDTO, 0, len(ts))
	now := s.now().Unix()
	for _, t := range ts {
		d := toDeviceTokenDTO(t)
		if t.RevokedAt == nil {
			d.GPSBursts = s.gpsBurstsDiag(r.Context(), t.DeviceID, now)
		}
		out = append(out, d)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRevokeDeviceToken(w http.ResponseWriter, r *http.Request) {
	err := s.store.RevokeDeviceToken(r.Context(), userIDFrom(r.Context()), r.PathValue("id"), s.now().Unix())
	if storeErr(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ownTracksConfig is the OwnTracks remote-configuration document for one phone.
// Key names and values: see docs/owntracks-notes.md.
func (s *Server) ownTracksConfig(u *store.User, deviceID, tid, token string) map[string]any {
	cfg := map[string]any{
		"_type":    "configuration",
		"mode":     3, // HTTP
		"url":      strings.TrimRight(s.cfg.BaseURL, "/") + "/api/v1/owntracks",
		"auth":     true,
		"username": u.Username,
		"password": token,
		"deviceId": shortDeviceID(deviceID),
		"tid":      tid,
		// Remote commands: reportLocation (pings) needs cmd; setWaypoints/clearWaypoints (places as
		// phone-side regions) also need remoteConfiguration on iOS. Both default off on iOS.
		"cmd":                 true,
		"remoteConfiguration": true,
		"allowRemoteLocation": true,
		"monitoring":          1, // significant changes (battery friendly)
		"extendedData":        true,
		"locatorDisplacement": 200, // metres
		"locatorInterval":     300, // seconds
		// Indoor Wi-Fi/cell fixes hundreds of metres off looked like trips: Android drops fixes worse
		// than this itself; iPhones get 0 (otApplyToSetup) and Hearth filters on the server.
		"ignoreInaccurateLocations": 250,
		"ping":                      15, // Android heartbeat, minutes
		"autostartOnBoot":           true,
		// A friend cannot be removed remotely; hide pins older than a day (paused/left members).
		"ignoreStaleLocations": 1,
		// Android: at most one position per locatorInterval, not every one another app requests.
		"pegLocatorFastestIntervalToInterval": true,
		// Android: never send coordinates to Google's geocoder (ignored by iOS).
		"reverseGeocodeProvider": otGeocodeProvider,
	}
	return cfg
}

// ownTracksConfigURL is the one-tap import link for a configuration document: standard padded
// base64, percent-encoded (Android decodes '+' as a space otherwise). iOS only opens it after the
// user enables external configuration in OwnTracks' settings (docs/owntracks-notes.md).
func ownTracksConfigURL(cfg map[string]any) string {
	raw, _ := json.Marshal(cfg)
	return "owntracks:///config?inline=" + url.QueryEscape(base64.StdEncoding.EncodeToString(raw))
}

// familyTIDs allocates OwnTracks tracker ids for a family. OwnTracks keys friends and cards by
// tid, so they must be unique per family: members in join order get their preferred id
// (trackerID), and on a collision the first letter plus a digit, then letter pairs.
func familyTIDs(users []*store.User) map[string]string {
	out := make(map[string]string, len(users))
	used := map[string]bool{}
	for _, u := range users {
		want := trackerID(u.DisplayName)
		cands := []string{want}
		for d := '2'; d <= '9'; d++ {
			cands = append(cands, want[:1]+string(d))
		}
		for a := 'A'; a <= 'Z'; a++ {
			for b := 'A'; b <= 'Z'; b++ {
				cands = append(cands, string([]rune{a, b}))
			}
		}
		for _, c := range cands {
			if !used[c] {
				used[c] = true
				out[u.ID] = c
				break
			}
		}
	}
	return out
}

// ownTID is the user's tracker id within their primary family.
func (s *Server) ownTID(ctx context.Context, u *store.User) string {
	if ms, _, err := s.store.ListMemberships(ctx, u.ID); err == nil && len(ms) > 0 {
		if _, users, err := s.store.ListMembers(ctx, ms[0].FamilyID); err == nil {
			if t, ok := familyTIDs(users)[u.ID]; ok {
				return t
			}
		}
	}
	return trackerID(u.DisplayName)
}

func shortDeviceID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// trackerID derives OwnTracks' two-character tracker id (ASCII alphanumeric) from a display name:
// initials when there are two words, otherwise the first two letters; uppercase.
func trackerID(name string) string {
	var letters []rune
	for _, w := range strings.Fields(name) {
		for _, c := range w {
			if isTIDRune(c) {
				letters = append(letters, unicode.ToUpper(c))
				break
			}
		}
	}
	if len(letters) >= 2 {
		return string(letters[:2])
	}
	var all []rune
	for _, c := range name {
		if isTIDRune(c) {
			all = append(all, unicode.ToUpper(c))
		}
		if len(all) == 2 {
			break
		}
	}
	for len(all) < 2 {
		all = append(all, 'X')
	}
	return string(all)
}

// ---------------------------------------------------------------- POST /owntracks

// ownTracksIn is the subset of an OwnTracks message that Hearth reads.
type ownTracksIn struct {
	Type string   `json:"_type"`
	Lat  *float64 `json:"lat"`
	Lon  *float64 `json:"lon"`
	Tst  int64    `json:"tst"`
	Acc  *float64 `json:"acc"`
	Vel  *float64 `json:"vel"`
	Cog  *float64 `json:"cog"`
	Alt  *float64 `json:"alt"`
	Batt *int64   `json:"batt"`
	BS   *int     `json:"bs"`
	T    string   `json:"t"`
	Conn string   `json:"conn"`
	// Connected Wi-Fi, sent with extendedData when the OS allows it (docs/owntracks-notes.md). Android
	// sends "SSID"/"BSSID", iOS lowercase "ssid"/"bssid"; encoding/json matches keys case-insensitively
	// so both land here (pinned by TestWifiIOSShapedPost).
	SSID  string `json:"SSID"`
	BSSID string `json:"BSSID"`
	// Monitoring mode at publish time (1 significant, 2 move; both apps) and the iPhone's Core Motion
	// activities: inputs of the iPhone GPS-burst controller (ios_bursts.go).
	M      *int     `json:"m"`
	Motion []string `json:"motionactivities"`
}

func (s *Server) ownTracksAuth(r *http.Request) (*store.OwnTracksAuth, int, string) {
	user, pass, ok := r.BasicAuth()
	if !ok || user == "" || pass == "" {
		return nil, http.StatusUnauthorized, "basic auth required"
	}
	if !usernameRe.MatchString(user) { // cannot be a Hearth user: no limiter state, no lookups
		return nil, http.StatusUnauthorized, "invalid credentials"
	}
	key := "ot|" + strings.ToLower(user) + "|" + s.clientIP(r)
	a, err := s.store.LookupOwnTracksToken(r.Context(), auth.HashToken(pass))
	if err == nil && subtle.ConstantTimeCompare([]byte(strings.ToLower(a.Username)), []byte(strings.ToLower(user))) == 1 {
		s.loginLimiter.Reset(key)
		return a, 0, ""
	}
	// Only a wrong token for an existing username counts (A3): unknown names create no state and a
	// correct token is never blocked by someone else's failures.
	if _, uerr := s.store.GetUserByUsername(r.Context(), user); uerr == nil {
		if !s.loginLimiter.Allow(key, s.now()) {
			return nil, http.StatusTooManyRequests, "too many attempts, try again later"
		}
		s.audit("owntracks auth failed", "username", user, "ip", s.clientIP(r))
	}
	return nil, http.StatusUnauthorized, "invalid credentials"
}

func (s *Server) handleOwnTracks(w http.ResponseWriter, r *http.Request) {
	a, status, msg := s.ownTracksAuth(r)
	if a == nil {
		if status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Basic realm="hearth-owntracks"`)
		}
		code := "unauthorized"
		if status == http.StatusTooManyRequests {
			code = "rate_limited"
		}
		writeErr(w, status, code, msg)
		return
	}
	// Accepted data is never discarded: the phone deletes a point once it gets a 200, and replays
	// its offline queue in a burst. A token bucket (burst 600, refill 90/min) decides only how much
	// SIDE work a post may cause; when it is empty the point is still stored, nothing else happens.
	throttled := !s.otBucket.allow("ot|"+a.TokenID, s.now())
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "unreadable body")
		return
	}
	var in ownTracksIn
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &in); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_request", "invalid OwnTracks message")
			return
		}
	} // an empty body (Android "clear contact") is a valid no-op post
	ctx := r.Context()
	now := s.now().Unix()

	var burstCmd map[string]any
	var chain chainOut
	var recAt int64         // recorded_at of a location post (0 = none)
	var chainSpeed *float64 // speed of the fix that continued the chain: sets the hold
	if in.Type == "location" {
		p, perr := s.ownTracksPoint(ctx, a, &in, now)
		if perr != "" {
			writeErr(w, http.StatusBadRequest, "bad_request", perr)
			return
		}
		paused := s.sharingPaused(ctx, a.UserID)
		resolve := resolveNone
		if !throttled {
			burstCmd, resolve = s.iosBurst(ctx, a, &in, p, paused, now)
			chain = s.androidChain(ctx, a, p, in.T, in.M, paused, now)
			recAt = p.RecordedAt
			if p.AccuracyM != nil && *p.AccuracyM <= burstGoodAccM {
				chainSpeed = p.SpeedMps
			}
		}
		switch resolve {
		case resolveSupersede:
			_, _ = s.store.ResolvePending(ctx, a.UserID, false)
		case resolveReveal:
			_, _ = s.store.ResolvePending(ctx, a.UserID, true)
		}
		charging := in.BS != nil && (*in.BS == 2 || *in.BS == 3)
		var prevBattery *int64
		if p.Coarse || p.Pending {
			if dev, err := s.store.GetLatestDevice(ctx, a.UserID); err == nil {
				prevBattery = dev.LastBatteryPct
			}
		}
		// Diagnostic for Settings → Phones: does this phone report its Wi-Fi? (SSID only, never the BSSID.)
		_ = s.store.SetDeviceWifiDiag(ctx, a.DeviceID, cleanConn(in.Conn), p.WifiSSID, p.WifiHash != "", in.Tst)
		_ = s.store.TouchOwnTracksDevice(ctx, a.TokenID, a.DeviceID, p.BatteryPct, charging, ownTracksAppVersion(r), in.T, in.Tst, now)
		if !paused {
			var err error
			switch {
			case p.Coarse || p.Pending:
				// Stored for the data export only (a pending point is shown later if its burst finds no
				// GPS fix): no position, place, history or ping effects. The device row (last seen,
				// battery, trigger) was updated above; a low battery still alerts.
				_, _, err = s.store.InsertLocations(ctx, a.UserID, []store.Location{*p})
				if err == nil {
					s.maybeBatteryLow(ctx, a.UserID, prevBattery, p.BatteryPct, charging)
					s.broadcastMemberSummary(ctx, "", a.UserID)
				}
			case throttled:
				_, _, err = s.store.InsertLocations(ctx, a.UserID, []store.Location{*p})
			default:
				_, _, err = s.ingestPoints(ctx, a.UserID, []store.Location{*p})
			}
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "internal", "db error")
				return
			}
		}
		if throttled {
			writeJSON(w, http.StatusOK, []any{}) // stored; no cards, commands or friends this time
			return
		}
	} else {
		// Other message types are acknowledged and ignored: the server alone decides
		// place events. The post still proves the device is alive.
		_ = s.store.TouchOwnTracksDevice(ctx, a.TokenID, a.DeviceID, nil, false, ownTracksAppVersion(r), "", 0, now)
	}
	// A post after a setConfiguration delivery shows the phone is alive and has applied it.
	_ = s.store.MarkOwnTracksSettingsActive(ctx, a.DeviceID, now)
	resp := s.ownTracksResponse(ctx, a, now)
	if burstCmd != nil { // last: it overrides the monitoring mode of a full settings delivery
		resp = append(resp, burstCmd)
	}
	// The chain's monitoring mode goes last too: a full settings delivery in the same response would
	// otherwise switch a phone in a trip's Move phase back to Significant mode (also for posts that
	// did not run the chain: transitions, or a state error).
	// A settings delivery that switches a phone reporting Move mode to Significant mode (Live ended,
	// or a custom Move preset changed): if that answer is lost, the move phase's reconcile repeats it.
	if chain.cmd == nil && deliveredMode(resp) == 1 {
		var postMode *int
		if recAt > 0 {
			postMode = in.M
		}
		s.markMoveRevert(ctx, a, postMode, recAt, now)
	}
	if chain.cmd == nil && hasSetConfiguration(resp) {
		iv := chain.moveIv
		if iv == 0 {
			iv = s.moveIvOf(ctx, a.DeviceID)
		}
		if iv > 0 {
			chain.cmd = moveStartCmd(iv)
		}
	}
	if chain.cmd != nil {
		resp = append(resp, chain.cmd)
	}
	if chain.interval > 0 { // also after a full settings delivery, which carries the normal interval
		resp = append(resp, watchCmd(chain.interval))
	}
	if chain.ask && !hasReportLocation(resp) { // a pending ping already asks for a fix: no hold then
		// A response carrying a mode command is not held: the hold sits close to OkHttp's read
		// timeout, and a timed-out response loses its command.
		if chain.cmd == nil && chain.interval == 0 {
			s.holdChain(ctx, chainSpeed, chain.linger)
		}
		resp = append(resp, map[string]any{"_type": "cmd", "action": "reportLocation"})
	}
	writeJSON(w, http.StatusOK, resp)
}

// deliveredMode is the monitoring mode of the last setConfiguration in resp (-9 = none).
func deliveredMode(resp []map[string]any) int {
	mode := -9
	for _, m := range resp {
		if m["_type"] != "cmd" || m["action"] != "setConfiguration" {
			continue
		}
		if c, ok := m["configuration"].(map[string]any); ok {
			if v, ok := c["monitoring"].(int); ok {
				mode = v
			}
		}
	}
	return mode
}

func hasSetConfiguration(resp []map[string]any) bool {
	for _, m := range resp {
		if m["_type"] == "cmd" && m["action"] == "setConfiguration" {
			return true
		}
	}
	return false
}

func hasReportLocation(resp []map[string]any) bool {
	for _, m := range resp {
		if m["_type"] == "cmd" && m["action"] == "reportLocation" {
			return true
		}
	}
	return false
}

// ownTracksPoint maps and validates an OwnTracks location.
func (s *Server) ownTracksPoint(ctx context.Context, a *store.OwnTracksAuth, in *ownTracksIn, now int64) (*store.Location, string) {
	if in.Lat == nil || in.Lon == nil || *in.Lat < -90 || *in.Lat > 90 || *in.Lon < -180 || *in.Lon > 180 {
		return nil, "lat and lon are required and must be valid"
	}
	if in.Tst < minRecordedAt {
		return nil, "tst is required (and not before 2020)"
	}
	if in.Acc != nil && (*in.Acc < 0 || *in.Acc > 5000) {
		return nil, "acc out of range"
	}
	// Clamp only the future side: OwnTracks replays its offline queue with the original tst
	// (docs/owntracks-notes.md), so older points are legitimate.
	recorded := in.Tst
	if recorded-now > 900 {
		recorded = now
	}
	p := &store.Location{
		Lat: *in.Lat, Lon: *in.Lon, AccuracyM: in.Acc,
		RecordedAt: recorded, ServerAt: now, Source: "owntracks",
		IdempotencyKey: ownTracksIdempotencyKey(a.DeviceID, in.Tst, *in.Lat, *in.Lon),
	}
	if in.T == "r" {
		p.Source = "one_shot" // answers a ping
	}
	// Optional numbers outside their physical range are unknown, not zero: a negative vel
	// (iOS "unknown") must not make the member look stationary.
	vel := in.Vel
	if vel != nil {
		v := *vel / 3.6
		if cleanSpeed(&v) == nil {
			vel = nil
		} else {
			p.SpeedMps = &v
		}
	}
	p.HeadingDeg, p.AltitudeM = cleanHeading(in.Cog), cleanAltitude(in.Alt)
	p.BatteryPct = cleanBattery(in.Batt)
	if in.BS != nil && *in.BS != 0 {
		c := *in.BS == 2 || *in.BS == 3
		p.BatteryCharging = &c
	}
	p.Conn = cleanConn(in.Conn)
	s.anchorToWifi(ctx, a.UserID, p, in.SSID, in.BSSID)
	// Coarse: worse than the device's threshold and not pinned to a place by Wi-Fi (an anchored
	// point is exactly at the place). Missing accuracy is never coarse.
	if thr := s.otCoarseThreshold(ctx, a.DeviceID, now); thr > 0 && p.AnchorPlaceID == "" && in.Acc != nil && *in.Acc > thr {
		p.Coarse = true
	}
	var prev *store.Location
	if l, err := s.store.GetLastLocation(ctx, a.UserID); err == nil {
		prev = l
	}
	p.Stationary = deriveStationary(vel, prev, p.Lat, p.Lon, p.RecordedAt)
	return p, ""
}

// deriveStationary: vel present and < 2 km/h, or < 50 m from the member's previous
// point when that point is at most 15 min older.
func deriveStationary(velKmh *float64, prev *store.Location, lat, lon float64, recordedAt int64) bool {
	if velKmh != nil {
		return *velKmh < 2
	}
	if prev == nil {
		return false
	}
	age := recordedAt - prev.RecordedAt
	if age < 0 || age > 900 {
		return false
	}
	return geoDistance(prev.Lat, prev.Lon, lat, lon) < 50
}

func ownTracksIdempotencyKey(deviceID string, tst int64, lat, lon float64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%.7f|%.7f", deviceID, tst, lat, lon)))
	return hex.EncodeToString(sum[:])[:32]
}

func ownTracksAppVersion(r *http.Request) string {
	ua := r.Header.Get("User-Agent")
	if len(ua) > 40 {
		ua = ua[:40]
	}
	return ua
}

func (s *Server) sharingPaused(ctx context.Context, uid string) bool {
	ms, _, err := s.store.ListMemberships(ctx, uid)
	if err != nil {
		return false
	}
	for _, m := range ms {
		if m.SharingPaused {
			return true
		}
	}
	return false
}

// ownTracksResponse builds the array returned to the phone (docs/owntracks-notes.md):
// cards (only when the family's card set changed since the last delivery to this device) before
// the friends' locations, a reportLocation command while a ping is pending, and the family's
// places as waypoints whenever they changed. OwnTracks keys friends and cards by tid.
func (s *Server) ownTracksResponse(ctx context.Context, a *store.OwnTracksAuth, now int64) []map[string]any {
	out := s.ownTracksFamilyResponse(ctx, a, now)
	// The phone's tracking settings: the full allow-listed set, only when changed.
	if cmd := s.otDeliver(ctx, a.DeviceID, now); cmd != nil {
		out = append(out, cmd)
	}
	return out
}

func (s *Server) ownTracksFamilyResponse(ctx context.Context, a *store.OwnTracksAuth, now int64) []map[string]any {
	out := []map[string]any{}
	ms, _, err := s.store.ListMemberships(ctx, a.UserID)
	if err != nil || len(ms) == 0 {
		return out
	}
	familyID := ms[0].FamilyID
	members, users, err := s.store.ListMembers(ctx, familyID)
	if err != nil {
		return out
	}
	tids := familyTIDs(users)
	cardsHash, placesHash, _ := s.store.OwnTracksSyncHashes(ctx, a.DeviceID)

	h := sha256.New()
	for _, u := range users {
		if u.ID != a.UserID {
			fmt.Fprintf(h, "%s|%s|%s|%d\n", u.ID, tids[u.ID], u.DisplayName, u.AvatarVersion)
		}
	}
	newCards := hex.EncodeToString(h.Sum(nil))[:16]
	if newCards != cardsHash {
		for _, u := range users {
			if u.ID == a.UserID {
				continue
			}
			card := map[string]any{"_type": "card", "name": u.DisplayName, "tid": tids[u.ID]}
			if face := s.cardFace(u); face != "" {
				card["face"] = face
			}
			out = append(out, card)
		}
	}

	for i, m := range members {
		u := users[i]
		if u.ID == a.UserID || m.SharingPaused {
			continue
		}
		l, err := s.store.GetLastLocation(ctx, u.ID)
		if err != nil {
			continue
		}
		loc := map[string]any{
			"_type": "location", "lat": l.Lat, "lon": l.Lon, "tst": l.RecordedAt, "tid": tids[u.ID],
			"topic": "hearth/" + strings.ToLower(u.Username) + "/phone", // informational only
		}
		if l.AccuracyM != nil {
			loc["acc"] = int(math.Round(*l.AccuracyM))
		}
		if l.BatteryPct != nil {
			loc["batt"] = *l.BatteryPct
		}
		out = append(out, loc)
	}

	// Delivered on every post while the ping is pending; answered by a later post with t:"r".
	if _, err := s.store.PendingPing(ctx, a.UserID, now); err == nil {
		out = append(out, map[string]any{"_type": "cmd", "action": "reportLocation"})
	}

	// Places as phone-side regions: wake-up triggers only, the server decides place events.
	// setWaypoints merges and never deletes (iOS keys by desc, Android by tst), so a
	// change is sent as clearWaypoints + the full set with a stable desc and tst per place.
	places, _ := s.store.ListPlaces(ctx, familyID)
	places = placesFor(places, a.UserID) // only the places that apply to this phone's owner
	sort.Slice(places, func(i, j int) bool { return places[i].ID < places[j].ID })
	ios := a.Platform == "owntracks-ios"
	var follow map[string]any
	var lastLoc *store.Location
	if ios {
		if l, err := s.store.GetLastLocation(ctx, a.UserID); err == nil {
			lastLoc = l
		}
		places = capPlacesForIOS(places, lastLoc)
		follow = iosFollowWaypoint(places, lastLoc)
	}
	ph := sha256.New()
	if ios {
		// Every iPhone gets the follow region once after this was introduced (and again if the
		// constants change); Android's hash input stays as it was.
		fmt.Fprintf(ph, "ios-follow|%s|%d|%d\n", iosFollowDesc, iosFollowRadiusM, iosFollowVersion)
	}
	wps := make([]map[string]any, 0, len(places)+1)
	for _, p := range places {
		fmt.Fprintf(ph, "%s|%s|%.6f|%.6f|%d|%d|%s\n", p.ID, p.Name, p.Lat, p.Lon, p.RadiusM, p.CreatedAt, p.Audience)
		wps = append(wps, map[string]any{
			"_type": "waypoint", "desc": p.Name, "lat": p.Lat, "lon": p.Lon, "rad": p.RadiusM, "tst": p.CreatedAt,
		})
	}
	if follow != nil {
		wps = append(wps, follow) // not a place: never stored, only part of this response
	}
	newPlaces := hex.EncodeToString(ph.Sum(nil))[:16]
	if newPlaces != placesHash {
		out = append(out, map[string]any{"_type": "cmd", "action": "clearWaypoints"})
		if len(wps) > 0 {
			out = append(out, map[string]any{
				"_type": "cmd", "action": "setWaypoints",
				"waypoints": map[string]any{"_type": "waypoints", "waypoints": wps},
			})
		}
	}
	if newCards != cardsHash || newPlaces != placesHash {
		_ = s.store.SetOwnTracksSyncHashes(ctx, a.DeviceID, newCards, newPlaces)
	}
	return out
}

// iOS follow region. OwnTracks on iOS in significant-changes mode only reports on Apple's coarse
// cell-tower events (often every 500 m to several km). A waypoint whose desc starts with "+" is
// OwnTracks' "follow region" (OwnTracksAppDelegate.m, Region+CoreDataClass.m in owntracks/ios): after
// every published location the app re-centres it on the new position with radius
// max(speed*N, 50) m (N = the number after "+", default 30 s; max(horizontalAccuracy, 50) when the
// speed is unknown) and restarts monitoring. When iOS reports an exit of that region (low-power
// Wi-Fi/cell region monitoring, no GPS) and the phone is not in Move mode, OwnTracks publishes its
// current location with trigger t:"C" and shows no notification. Result: a breadcrumb every few
// hundred metres while moving, similar to Android's balanced locator.
const (
	iosFollowDesc    = "+30"
	iosFollowRadiusM = 50
	// iosFollowTst is a fixed tst so the waypoint's identity stays stable across syncs.
	iosFollowTst = 1700000000
	// iosFollowVersion is part of the places hash input of iOS devices only; bump it to make every
	// iPhone receive the waypoint set again once.
	iosFollowVersion = 1
	// iOS lets an app monitor 20 regions; one is the follow region.
	iosMaxPlaces = 19
)

// capPlacesForIOS keeps at most iosMaxPlaces places, the nearest to the user's last location first
// (ID order when there is no location), and returns them in ID order so the hash stays stable.
func capPlacesForIOS(places []*store.Place, last *store.Location) []*store.Place {
	if len(places) <= iosMaxPlaces {
		return places
	}
	picked := append([]*store.Place(nil), places...)
	if last != nil {
		sort.SliceStable(picked, func(i, j int) bool {
			return geoDistance(last.Lat, last.Lon, picked[i].Lat, picked[i].Lon) <
				geoDistance(last.Lat, last.Lon, picked[j].Lat, picked[j].Lon)
		})
	}
	picked = picked[:iosMaxPlaces]
	sort.Slice(picked, func(i, j int) bool { return picked[i].ID < picked[j].ID })
	return picked
}

// iosFollowWaypoint builds the follow waypoint, centred on the last known location, else the first
// place, else 0,0 (OwnTracks re-centres it on the first published location anyway).
func iosFollowWaypoint(places []*store.Place, last *store.Location) map[string]any {
	var lat, lon float64
	switch {
	case last != nil:
		lat, lon = last.Lat, last.Lon
	case len(places) > 0:
		lat, lon = places[0].Lat, places[0].Lon
	}
	return map[string]any{
		"_type": "waypoint", "desc": iosFollowDesc, "lat": lat, "lon": lon, "rad": iosFollowRadiusM, "tst": iosFollowTst,
	}
}

func isTIDRune(c rune) bool {
	return c < 128 && (unicode.IsLetter(c) || unicode.IsDigit(c))
}

// cleanConn keeps only the OwnTracks connectivity codes: w (Wi-Fi), m (mobile), o (offline).
func cleanConn(c string) string {
	switch c {
	case "w", "m", "o":
		return c
	}
	return ""
}
