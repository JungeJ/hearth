package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/config"
	"github.com/JungeJ/hearth/server/internal/store"
	"github.com/coder/websocket"
)

type testEnv struct {
	t   *testing.T
	srv *httptest.Server
	st  *store.Store
	api *Server
	now time.Time
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"), dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	cfg := &config.Config{
		ListenAddr: ":0", DBPath: filepath.Join(dir, "test.db"), DataDir: dir,
		JWTSecret: "test-secret-test-secret-test-secret-1234", RetentionDays: 30,
		MinAppVersion: "1.0.0", Version: "test",
		AccessTTL: 15 * time.Minute, RefreshTTL: 30 * 24 * time.Hour,
	}
	env := &testEnv{t: t, st: st, now: time.Now()}
	env.api = New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	env.api.now = func() time.Time { return env.now }
	env.api.chainHold = 0 // the Android GPS chain holds its reply 5 s in production
	env.api.wsPingEvery = 50 * time.Millisecond
	env.api.registerLimiter = newRateLimiter(100000, time.Hour) // tests create many users from one address
	env.srv = httptest.NewServer(env.api.Handler())
	t.Cleanup(env.srv.Close)
	t.Cleanup(env.api.Close)
	t.Cleanup(func() { _ = st.Close() })
	return env
}

func (e *testEnv) do(method, path, token string, body any, extraHeaders map[string]string) (*http.Response, []byte) {
	e.t.Helper()
	var rdr io.Reader
	if body != nil {
		switch b := body.(type) {
		case []byte:
			rdr = bytes.NewReader(b)
		case string:
			rdr = strings.NewReader(b)
		default:
			raw, err := json.Marshal(body)
			if err != nil {
				e.t.Fatalf("marshal: %v", err)
			}
			rdr = bytes.NewReader(raw)
		}
	}
	req, err := http.NewRequest(method, e.srv.URL+path, rdr)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, raw
}

func (e *testEnv) expect(want int, method, path, token string, body any) []byte {
	e.t.Helper()
	resp, raw := e.do(method, path, token, body, nil)
	if resp.StatusCode != want {
		e.t.Fatalf("%s %s: status %d want %d body=%s", method, path, resp.StatusCode, want, string(raw))
	}
	return raw
}

type tokenResp struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	User         struct {
		ID      string `json:"id"`
		IsAdmin bool   `json:"is_admin"`
	} `json:"user"`
}

func (e *testEnv) register(username string) tokenResp {
	e.t.Helper()
	raw := e.expect(http.StatusCreated, "POST", "/api/v1/auth/register", "", map[string]string{
		"username": username, "password": "correct horse battery", "display_name": strings.Title(username),
	})
	var tr tokenResp
	if err := json.Unmarshal(raw, &tr); err != nil {
		e.t.Fatalf("tokens: %v", err)
	}
	return tr
}

func decode[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode: %v body=%s", err, string(raw))
	}
	return v
}

type familyResp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type inviteResp struct {
	Code string `json:"invite_code"`
}

type placeResp struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Family  string `json:"family_id"`
	RadiusM int    `json:"radius_m"`
	Icon    string `json:"icon"`
}

type placeLite struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type memberSummary struct {
	User struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"user"`
	State         string     `json:"state"`
	CurrentPlace  *placeLite `json:"current_place"`
	SharingPaused bool       `json:"sharing_paused"`
	BatteryPct    *int64     `json:"battery_pct"`
}
type membersResp struct {
	Members []memberSummary `json:"members"`
}

type feedEntry struct {
	ID      int64          `json:"id"`
	Kind    string         `json:"kind"`
	Message string         `json:"message"`
	Payload map[string]any `json:"payload"`
}
type feedResp struct {
	Entries     []feedEntry `json:"entries"`
	UnreadCount int         `json:"unread_count"`
}

func TestAuthFlow(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	if !alice.User.IsAdmin {
		t.Fatal("first user should be admin")
	}
	bob := e.register("bob")
	if bob.User.IsAdmin {
		t.Fatal("second user should not be admin")
	}
	// duplicate username
	e.expect(http.StatusConflict, "POST", "/api/v1/auth/register", "", map[string]string{
		"username": "alice", "password": "correct horse battery", "display_name": "A",
	})
	// bad registration
	e.expect(http.StatusBadRequest, "POST", "/api/v1/auth/register", "", map[string]string{
		"username": "x", "password": "short", "display_name": "",
	})

	// login ok / wrong password
	tok := decode[tokenResp](t, e.expect(http.StatusOK, "POST", "/api/v1/auth/login", "", map[string]string{
		"username": "alice", "password": "correct horse battery",
	}))
	e.expect(http.StatusUnauthorized, "POST", "/api/v1/auth/login", "", map[string]string{
		"username": "alice", "password": "wrong password!!",
	})

	me := e.expect(http.StatusOK, "GET", "/api/v1/me", tok.AccessToken, nil)
	if !strings.Contains(string(me), alice.User.ID) {
		t.Fatalf("me: %s", me)
	}

	// refresh rotation + reuse detection
	rot := decode[tokenResp](t, e.expect(http.StatusOK, "POST", "/api/v1/auth/refresh", "", map[string]string{
		"refresh_token": tok.RefreshToken,
	}))
	if rot.RefreshToken == tok.RefreshToken || rot.AccessToken == "" {
		t.Fatal("refresh did not rotate")
	}
	e.now = e.now.Add(2 * time.Minute) // past the 60 s grace window: a replay is theft
	e.expect(http.StatusUnauthorized, "POST", "/api/v1/auth/refresh", "", map[string]string{
		"refresh_token": tok.RefreshToken, // reuse
	})
	// chain revoked: the rotated token is now invalid too
	e.expect(http.StatusUnauthorized, "POST", "/api/v1/auth/refresh", "", map[string]string{
		"refresh_token": rot.RefreshToken,
	})
}

func TestFamilyFlowAndAuthz(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	carol := e.register("carol")

	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Test Family"}))
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))

	info := e.expect(http.StatusOK, "GET", "/api/v1/join-info?code="+inv.Code, "", nil)
	if !strings.Contains(string(info), "Test Family") {
		t.Fatalf("join-info: %s", info)
	}
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": inv.Code})
	// code is single use
	e.expect(http.StatusNotFound, "POST", "/api/v1/families/join", alice.AccessToken, map[string]string{"invite_code": inv.Code})

	var members membersResp
	if err := json.Unmarshal(e.expect(http.StatusOK, "GET", "/api/v1/families/"+fam.ID+"/members", alice.AccessToken, nil), &members); err != nil {
		t.Fatal(err)
	}
	if len(members.Members) != 2 {
		t.Fatalf("members=%d", len(members.Members))
	}

	// Non-member carol must see 404 (no existence leaks).
	e.expect(http.StatusNotFound, "GET", "/api/v1/families/"+fam.ID+"/members", carol.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/api/v1/families/"+fam.ID+"/places", carol.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/api/v1/members/"+bob.User.ID+"/location", carol.AccessToken, nil)

	// /me exposes the membership (covers membership DTO conversion).
	me := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/me", bob.AccessToken, nil))
	memberships, _ := me["memberships"].([]any)
	if len(memberships) != 1 {
		t.Fatalf("memberships in /me: %+v", me["memberships"])
	}

	// A user without a family gets "memberships": [] (never null) so clients can show first-run.
	carolMe := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/me", carol.AccessToken, nil))
	if cm, ok := carolMe["memberships"].([]any); !ok || len(cm) != 0 {
		t.Fatalf("memberships for a family-less user should be [], got %#v", carolMe["memberships"])
	}

	// Non-member cannot use a used/unknown invite code.
	e.expect(http.StatusNotFound, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": "AAAAAAAA"})

	// Owner-only family update.
	e.expect(http.StatusForbidden, "PUT", "/api/v1/families/"+fam.ID, bob.AccessToken, map[string]any{"name": "Hacked"})
	updated := decode[familyResp](t, e.expect(http.StatusOK, "PUT", "/api/v1/families/"+fam.ID, alice.AccessToken, map[string]any{"name": "Renamed", "battery_alert_pct": 20}))
	if updated.Name != "Renamed" {
		t.Fatalf("update: %+v", updated)
	}
}

func TestPlacesIngestFeedAndPing(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")

	aliceCTX := alice.AccessToken
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", aliceCTX, map[string]string{"name": "Fam"}))
	_ = fam
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", aliceCTX, nil))
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": inv.Code})

	place := decode[placeResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", aliceCTX, map[string]any{
		"name": "Home", "lat": 52.3702, "lon": 4.8952, "radius_m": 100, "icon": "home",
	}))

	now := e.now.Unix()
	// Enter the place.
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{
			"lat": 52.3702, "lon": 4.8952, "accuracy_m": 8.0, "battery_pct": 90,
			"battery_charging": false, "recorded_at": now, "source": "trip",
			"stationary": true, "idempotency_key": "p1",
		}},
	})
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{
			"lat": 52.3702, "lon": 4.8952, "accuracy_m": 8.0, "battery_pct": 90,
			"battery_charging": false, "recorded_at": now, "source": "trip",
			"stationary": true, "idempotency_key": "p1", // replay
		}},
	})
	// Idempotent replay must dedupe.
	var ingest struct {
		Accepted int `json:"accepted"`
		Deduped  int `json:"deduped"`
	}
	if err := json.Unmarshal(e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{
			"lat": 52.3702, "lon": 4.8952, "accuracy_m": 8.0, "recorded_at": now,
			"source": "trip", "stationary": true, "idempotency_key": "p1",
		}},
	}), &ingest); err != nil {
		t.Fatal(err)
	}
	if ingest.Deduped != 1 {
		t.Fatalf("dedupe: %+v", ingest)
	}

	var feed feedResp
	if err := json.Unmarshal(e.expect(http.StatusOK, "GET", "/api/v1/families/"+fam.ID+"/events?since=0&limit=10", aliceCTX, nil), &feed); err != nil {
		t.Fatal(err)
	}
	var sawEnter bool
	for _, en := range feed.Entries {
		if en.Kind == "place_enter" && en.Payload["place_id"] == place.ID {
			sawEnter = true
		}
	}
	if !sawEnter {
		t.Fatalf("no place_enter in feed: %+v", feed.Entries)
	}

	// Member summary shows the place and battery.
	var summary memberSummary
	if err := json.Unmarshal(e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/location", aliceCTX, nil), &summary); err != nil {
		t.Fatal(err)
	}
	if summary.BatteryPct == nil || *summary.BatteryPct != 90 {
		t.Fatalf("battery: %+v", summary)
	}
	if summary.CurrentPlace == nil || summary.CurrentPlace.Name != "Home" {
		t.Fatalf("place: %+v", summary)
	}

	// Give alice a location so distance-from-me is computed server-side.
	e.expect(http.StatusOK, "POST", "/api/v1/locations", aliceCTX, map[string]any{
		"points": []map[string]any{{
			"lat": 52.3712, "lon": 4.8962, "accuracy_m": 10.0, "recorded_at": now,
			"source": "foreground", "idempotency_key": "alice1",
		}},
	})
	distRaw := e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/location", aliceCTX, nil)
	if !strings.Contains(string(distRaw), `"distance_m":`) {
		t.Fatalf("distance missing: %s", distRaw)
	}

	// Place stats for today include dwell > 0.
	today := e.now.UTC().Format("2006-01-02")
	stats := e.expect(http.StatusOK, "GET", "/api/v1/places/"+place.ID+"/stats?date="+today, aliceCTX, nil)
	if !strings.Contains(string(stats), bob.User.ID) {
		t.Fatalf("stats: %s", stats)
	}

	// Ping flow: alice pings bob; bob's heartbeat sees the flag; one_shot fulfils it.
	e.now = e.now.Add(3 * time.Minute) // location no longer fresh
	e.expect(http.StatusAccepted, "POST", "/api/v1/members/"+bob.User.ID+"/ping", aliceCTX, nil)
	hb := decode[map[string]any](t, e.expect(http.StatusOK, "POST", "/api/v1/me/heartbeat", bob.AccessToken, map[string]any{
		"battery_pct": 88, "battery_charging": false, "app_version": "test",
	}))
	if hb["ping_requested"] != true {
		t.Fatalf("heartbeat ping flag: %+v", hb)
	}
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{
			"lat": 52.3703, "lon": 4.8953, "accuracy_m": 5.0, "recorded_at": now + 5,
			"source": "one_shot", "idempotency_key": "p2",
		}},
	})
	hb2 := decode[map[string]any](t, e.expect(http.StatusOK, "POST", "/api/v1/me/heartbeat", bob.AccessToken, map[string]any{
		"battery_pct": 88, "battery_charging": false, "app_version": "test",
	}))
	if hb2["ping_requested"] != false {
		t.Fatalf("ping not fulfilled: %+v", hb2)
	}

	// Battery-low alert: cross the 15% threshold.
	e.expect(http.StatusOK, "PUT", "/api/v1/families/"+fam.ID, aliceCTX, map[string]any{"battery_alert_pct": 15})
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{
			"lat": 52.3710, "lon": 4.8960, "accuracy_m": 10.0, "battery_pct": 10,
			"battery_charging": false, "recorded_at": now + 20, "source": "trip", "idempotency_key": "p3",
		}},
	})
	var feed2 feedResp
	_ = json.Unmarshal(e.expect(http.StatusOK, "GET", "/api/v1/families/"+fam.ID+"/events?mark_read=true", aliceCTX, nil), &feed2)
	var sawBattery bool
	for _, en := range feed2.Entries {
		if en.Kind == "battery_low" {
			sawBattery = true
		}
	}
	if !sawBattery {
		t.Fatalf("no battery_low alert: %+v", feed2.Entries)
	}
}

func TestSharingPauseHistoryTimelineExport(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Fam"}))
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": inv.Code})
	place := decode[placeResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{
		"name": "School", "lat": 52.37, "lon": 4.89, "radius_m": 80, "icon": "school",
	}))

	now := e.now.Unix()
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{
			"lat": 52.37, "lon": 4.89, "accuracy_m": 5.0, "recorded_at": now,
			"source": "trip", "stationary": true, "idempotency_key": "h1",
			"battery_pct": 63, "battery_charging": true,
		}},
	})

	// History
	hist := e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/history?from="+str(now-60)+"&to="+str(now+60), alice.AccessToken, nil)
	if !strings.Contains(string(hist), `"lat":52.37`) {
		t.Fatalf("history: %s", hist)
	}
	// Battery rides along so Diagnostics can draw the 24 h curve.
	if !strings.Contains(string(hist), `"battery_pct":63`) || !strings.Contains(string(hist), `"battery_charging":true`) {
		t.Fatalf("history lacks battery: %s", hist)
	}
	// Timeline
	today := e.now.UTC().Format("2006-01-02")
	tl := e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/timeline?date="+today, alice.AccessToken, nil)
	if !strings.Contains(string(tl), place.ID) {
		t.Fatalf("timeline missing place: %s", tl)
	}
	// Export
	resp, raw := e.do("GET", "/api/v1/members/"+bob.User.ID+"/export?format=gpx", alice.AccessToken, nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "<gpx") {
		t.Fatalf("gpx export: %d %s", resp.StatusCode, raw)
	}
	respJSON, rawJSON := e.do("GET", "/api/v1/members/"+bob.User.ID+"/export?format=json", alice.AccessToken, nil, nil)
	if respJSON.StatusCode != 200 || !strings.Contains(string(rawJSON), `"points"`) {
		t.Fatalf("json export: %d %s", respJSON.StatusCode, rawJSON)
	}

	// Pause sharing visible to family.
	e.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", bob.AccessToken, map[string]bool{"paused": true})
	var members membersResp
	_ = json.Unmarshal(e.expect(http.StatusOK, "GET", "/api/v1/families/"+fam.ID+"/members", alice.AccessToken, nil), &members)
	for _, m := range members.Members {
		if m.User.ID == bob.User.ID {
			if !m.SharingPaused || m.State != "paused" {
				t.Fatalf("bob paused state: %+v", m)
			}
		}
	}
	e.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", bob.AccessToken, map[string]bool{"paused": false})
}

func TestAvatarFlow(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	carol := e.register("carol")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Fam"}))
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": inv.Code})

	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	resp, raw := e.do("PUT", "/api/v1/me/avatar", alice.AccessToken, png, map[string]string{"Content-Type": "image/png"})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("avatar upload: %d %s", resp.StatusCode, raw)
	}
	// Family member can fetch.
	resp, raw = e.do("GET", "/api/v1/avatars/"+alice.User.ID, bob.AccessToken, nil, nil)
	if resp.StatusCode != 200 || len(raw) == 0 {
		t.Fatalf("avatar get: %d", resp.StatusCode)
	}
	etag := resp.Header.Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	resp, _ = e.do("GET", "/api/v1/avatars/"+alice.User.ID, bob.AccessToken, nil, map[string]string{"If-None-Match": etag})
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304, got %d", resp.StatusCode)
	}
	// Outsider: 404.
	e.expect(http.StatusNotFound, "GET", "/api/v1/avatars/"+alice.User.ID, carol.AccessToken, nil)
	// Removing the photo: 204 (idempotent), then the avatar is gone for family members.
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me/avatar", alice.AccessToken, nil)
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me/avatar", alice.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/api/v1/avatars/"+alice.User.ID, bob.AccessToken, nil)
	e.expect(http.StatusNoContent, "PUT", "/api/v1/me/avatar", alice.AccessToken, png)
	// Invalid bytes: 400.
	resp, _ = e.do("PUT", "/api/v1/me/avatar", alice.AccessToken, []byte("not an image"), nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid avatar: %d", resp.StatusCode)
	}
	// Oversized: 413.
	big := make([]byte, 600*1024)
	big[0], big[1], big[2] = 0xFF, 0xD8, 0xFF
	resp, _ = e.do("PUT", "/api/v1/me/avatar", alice.AccessToken, big, nil)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized avatar: %d", resp.StatusCode)
	}
}

func TestWebSocketLiveUpdate(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Fam"}))
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": inv.Code})

	ticket := decode[struct {
		Ticket string `json:"ticket"`
	}](t, e.expect(http.StatusCreated, "POST", "/api/v1/ws-ticket", alice.AccessToken, map[string]string{"family_id": fam.ID}))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := strings.Replace(e.srv.URL, "http", "ws", 1) + "/api/v1/ws?ticket=" + ticket.Ticket
	c, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer c.Close(websocket.StatusNormalClosure, "")

	_, first, err := c.Read(ctx)
	if err != nil || !strings.Contains(string(first), `"type":"snapshot"`) {
		t.Fatalf("snapshot: %v %s", err, first)
	}

	now := e.now.Unix()
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{
			"lat": 52.37, "lon": 4.89, "accuracy_m": 8.0, "recorded_at": now,
			"source": "trip", "stationary": false, "idempotency_key": "ws1",
		}},
	})
	// Wait for member_update.
	deadline := time.Now().Add(3 * time.Second)
	gotUpdate := false
	for time.Now().Before(deadline) {
		_, msg, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("ws read: %v", err)
		}
		if strings.Contains(string(msg), `"type":"member_update"`) && strings.Contains(string(msg), bob.User.ID) {
			gotUpdate = true
			break
		}
	}
	if !gotUpdate {
		t.Fatal("no member_update received over WebSocket")
	}
	// The 50ms server ping ticker (test config) must deliver pings.
	pingDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(pingDeadline) {
		_, msg, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("ws read ping: %v", err)
		}
		if strings.Contains(string(msg), `"type":"ping"`) {
			return
		}
	}
	t.Fatal("no ws ping received")
}

func TestDeleteFlows(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Fam"}))
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": inv.Code})
	now := e.now.Unix()
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{"lat": 1, "lon": 2, "recorded_at": now, "source": "trip", "idempotency_key": "d1"}},
	})
	// Delete own range then verify empty.
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me/locations?from="+str(now-10)+"&to="+str(now+10), bob.AccessToken, nil)
	hist := decode[struct {
		Points []map[string]any `json:"points"`
	}](t, e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/history?from="+str(now-10)+"&to="+str(now+10), bob.AccessToken, nil))
	if len(hist.Points) != 0 {
		t.Fatalf("history not deleted: %d", len(hist.Points))
	}
	// Bad range.
	e.expect(http.StatusBadRequest, "DELETE", "/api/v1/me/locations?from=10&to=5", bob.AccessToken, nil)
	// Delete account (wrong password first).
	e.expect(http.StatusForbidden, "DELETE", "/api/v1/me", bob.AccessToken, map[string]string{"password": "nope"})
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me", bob.AccessToken, map[string]string{"password": "correct horse battery"})
	// Login now fails; old token rejected.
	e.expect(http.StatusUnauthorized, "POST", "/api/v1/auth/login", "", map[string]string{
		"username": "bob", "password": "correct horse battery",
	})
	e.expect(http.StatusUnauthorized, "GET", "/api/v1/me", bob.AccessToken, nil)
}

func TestOpsAndRateLimits(t *testing.T) {
	e := newEnv(t)
	health := decode[map[string]string](t, e.expect(http.StatusOK, "GET", "/healthz", "", nil))
	if health["status"] != "ok" {
		t.Fatalf("health: %+v", health)
	}
	cfg := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/config", "", nil))
	if cfg["min_app_version"] == nil {
		t.Fatalf("config: %+v", cfg)
	}
	alice := e.register("alice")
	// Ingest rate limit: 90/min -> 91st must be 429.
	status := 0
	var resp *http.Response
	for i := 0; i < 95; i++ {
		resp, _ = e.do("POST", "/api/v1/locations", alice.AccessToken, map[string]any{
			"points": []map[string]any{{"lat": 1, "lon": 2, "recorded_at": e.now.Unix(), "source": "trip", "idempotency_key": "rl" + str(int64(i))}},
		}, nil)
		status = resp.StatusCode
		if status == http.StatusTooManyRequests {
			break
		}
	}
	if status != http.StatusTooManyRequests {
		t.Fatalf("rate limit not enforced (last status %d)", status)
	}
}

func TestDeviceAndMe(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	dev := decode[map[string]any](t, e.expect(http.StatusOK, "PUT", "/api/v1/me/device", alice.AccessToken, map[string]any{
		"platform": "android", "model": "Pixel 7", "app_version": "1.0.0", "engine_profile": "battery_saver", "tz": "Europe/Amsterdam",
	}))
	if dev["platform"] != "android" {
		t.Fatalf("device: %+v", dev)
	}
	me := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/me", alice.AccessToken, nil))
	user := me["user"].(map[string]any)
	if user["tz"] != "Europe/Amsterdam" {
		t.Fatalf("tz not updated: %+v", user)
	}
	if me["device"] == nil {
		t.Fatal("device missing in /me")
	}
}

func str(v int64) string { return jsonNumber(v) }

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestUpdateFamilyRetention(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Home"}))
	inv := decode[map[string]any](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": inv["invite_code"].(string)})
	path := "/api/v1/families/" + fam.ID

	// Owner only.
	e.expect(http.StatusForbidden, "PUT", path, bob.AccessToken, map[string]any{"retention_days": 7})
	// Allowed values only.
	for _, bad := range []int{-1, 1, 14, 31, 366} {
		e.expect(http.StatusBadRequest, "PUT", path, alice.AccessToken, map[string]any{"retention_days": bad})
	}
	for _, ok := range []int{7, 90, 365, 0, 30} {
		got := decode[map[string]any](t, e.expect(http.StatusOK, "PUT", path, alice.AccessToken, map[string]any{"retention_days": ok}))
		if int(got["retention_days"].(float64)) != ok {
			t.Fatalf("retention_days = %v, want %d", got["retention_days"], ok)
		}
	}
	// Name-only update leaves retention alone.
	e.expect(http.StatusOK, "PUT", path, alice.AccessToken, map[string]any{"retention_days": 90})
	got := decode[map[string]any](t, e.expect(http.StatusOK, "PUT", path, alice.AccessToken, map[string]any{"name": "Home2"}))
	if int(got["retention_days"].(float64)) != 90 {
		t.Fatalf("retention changed: %v", got["retention_days"])
	}
}

func TestShorteningRetentionPrunesImmediately(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Home"}))
	path := "/api/v1/families/" + fam.ID
	uid := alice.User.ID

	now := e.now.Unix()
	insert := func(key string, ageDays int64) {
		at := now - ageDays*86400
		if _, _, err := e.st.InsertLocations(context.Background(), uid, []store.Location{{Lat: 1, Lon: 2, RecordedAt: at, ServerAt: at, Source: "trip", IdempotencyKey: key}}); err != nil {
			t.Fatal(err)
		}
	}
	count := func() int {
		h, err := e.st.GetHistory(context.Background(), uid, 0, now+10)
		if err != nil {
			t.Fatal(err)
		}
		return len(h)
	}
	insert("d3", 3)
	insert("d20", 20)
	insert("d60", 60)

	// 0 = keep everything: lengthening never prunes (and neither does the 30 -> 0 change).
	e.expect(http.StatusOK, "PUT", path, alice.AccessToken, map[string]any{"retention_days": 0})
	if n := count(); n != 3 {
		t.Fatalf("keep-all: %d points, want 3", n)
	}
	// 0 -> 90 is shorter: the 60-day point stays, nothing older exists.
	e.expect(http.StatusOK, "PUT", path, alice.AccessToken, map[string]any{"retention_days": 90})
	if n := count(); n != 3 {
		t.Fatalf("90 days: %d points, want 3", n)
	}
	// 90 -> 30 prunes right away.
	e.expect(http.StatusOK, "PUT", path, alice.AccessToken, map[string]any{"retention_days": 30})
	if n := count(); n != 2 {
		t.Fatalf("30 days: %d points, want 2", n)
	}
	// 30 -> 7.
	e.expect(http.StatusOK, "PUT", path, alice.AccessToken, map[string]any{"retention_days": 7})
	if n := count(); n != 1 {
		t.Fatalf("7 days: %d points, want 1", n)
	}
	// Lengthening does not bring data back nor prune further.
	e.expect(http.StatusOK, "PUT", path, alice.AccessToken, map[string]any{"retention_days": 365})
	if n := count(); n != 1 {
		t.Fatalf("365 days: %d points, want 1", n)
	}
}
