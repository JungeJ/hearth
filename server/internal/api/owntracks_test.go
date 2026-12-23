package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/store"
)

type deviceTokenCreatedResp struct {
	Token       string `json:"token"`
	Username    string `json:"username"`
	URL         string `json:"url"`
	ConfigURL   string `json:"config_url"`
	Config      map[string]any
	DeviceToken struct {
		ID       string `json:"id"`
		DeviceID string `json:"device_id"`
		Platform string `json:"platform"`
	} `json:"device_token"`
}

func (e *testEnv) connectPhone(access, platform string) deviceTokenCreatedResp {
	e.t.Helper()
	raw := e.expect(http.StatusCreated, "POST", "/api/v1/me/device-tokens", access, map[string]string{"platform": platform})
	out := decode[deviceTokenCreatedResp](e.t, raw)
	var full struct {
		Config map[string]any `json:"config"`
	}
	_ = json.Unmarshal(raw, &full)
	out.Config = full.Config
	return out
}

func basic(user, pass string) map[string]string {
	return map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))}
}

// otPost posts one OwnTracks message and returns status + decoded response array.
func (e *testEnv) otPost(user, token string, body any) (int, []map[string]any) {
	e.t.Helper()
	resp, raw := e.do("POST", "/api/v1/owntracks", "", body, basic(user, token))
	var out []map[string]any
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, &out); err != nil {
			e.t.Fatalf("owntracks response not an array: %s", raw)
		}
	}
	return resp.StatusCode, out
}

func fixture(t *testing.T, name string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "protocol", "fixtures", "owntracks", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return m
}

func ofType(msgs []map[string]any, typ string) []map[string]any {
	var out []map[string]any
	for _, m := range msgs {
		if m["_type"] == typ {
			out = append(out, m)
		}
	}
	return out
}

func cmds(msgs []map[string]any, action string) int {
	n := 0
	for _, m := range ofType(msgs, "cmd") {
		if m["action"] == action {
			n++
		}
	}
	return n
}

// family sets up alice (owner) + bob in one family and returns the family id.
func (e *testEnv) family(alice, bob tokenResp) string {
	fam := decode[familyResp](e.t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Fam"}))
	inv := decode[inviteResp](e.t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": inv.Code})
	return fam.ID
}

func TestDeviceTokenLifecycleAndSetupPayload(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	e.family(alice, bob)

	ph := e.connectPhone(alice.AccessToken, "ios")
	if ph.Token == "" || ph.Username != "alice" || ph.DeviceToken.Platform != "owntracks-ios" {
		t.Fatalf("bad create response: %+v", ph)
	}
	if !strings.HasSuffix(ph.URL, "/api/v1/owntracks") {
		t.Fatalf("url %q", ph.URL)
	}
	for _, k := range []string{"cmd", "remoteConfiguration", "auth"} {
		if ph.Config[k] != true {
			t.Fatalf("config %s must be true: %v", k, ph.Config)
		}
	}
	if ph.Config["mode"] != float64(3) || ph.Config["password"] != ph.Token || ph.Config["tid"] != "AL" {
		t.Fatalf("config: %v", ph.Config)
	}
	// One-tap link: standard padded base64, percent-encoded (Android turns '+' into a space).
	const prefix = "owntracks:///config?inline="
	if !strings.HasPrefix(ph.ConfigURL, prefix) || strings.ContainsAny(ph.ConfigURL[len(prefix):], "+/=") {
		t.Fatalf("config url not percent-encoded: %s", ph.ConfigURL)
	}
	unesc, _ := url.QueryUnescape(ph.ConfigURL[len(prefix):])
	dec, err := base64.StdEncoding.DecodeString(unesc)
	if err != nil || !strings.Contains(string(dec), `"_type":"configuration"`) {
		t.Fatalf("config url does not decode: %v %s", err, dec)
	}

	// Listing never returns the secret.
	list := e.expect(http.StatusOK, "GET", "/api/v1/me/device-tokens", alice.AccessToken, nil)
	if strings.Contains(string(list), ph.Token) || !strings.Contains(string(list), ph.DeviceToken.ID) {
		t.Fatalf("list: %s", list)
	}

	// Token works on /owntracks only; JWT and account password do not.
	if st, _ := e.otPost("alice", ph.Token, fixture(t, "location-ios.json")); st != http.StatusOK {
		t.Fatalf("token post: %d", st)
	}
	if st, _ := e.otPost("alice", "correct horse battery", fixture(t, "location-ios.json")); st != http.StatusUnauthorized {
		t.Fatalf("password accepted at /owntracks: %d", st)
	}
	if st, _ := e.otPost("bob", ph.Token, fixture(t, "location-ios.json")); st != http.StatusUnauthorized {
		t.Fatalf("token accepted for another username: %d", st)
	}
	if resp, _ := e.do("POST", "/api/v1/owntracks", alice.AccessToken, fixture(t, "location-ios.json"), nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("JWT accepted at /owntracks: %d", resp.StatusCode)
	}
	if resp, _ := e.do("GET", "/api/v1/me", ph.Token, nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("device token accepted as bearer: %d", resp.StatusCode)
	}

	// Other users cannot revoke it; the owner can, after which it is dead.
	e.expect(http.StatusNotFound, "DELETE", "/api/v1/me/device-tokens/"+ph.DeviceToken.ID, bob.AccessToken, nil)
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me/device-tokens/"+ph.DeviceToken.ID, alice.AccessToken, nil)
	if st, _ := e.otPost("alice", ph.Token, fixture(t, "location-ios.json")); st != http.StatusUnauthorized {
		t.Fatalf("revoked token still works: %d", st)
	}

	// Connecting a new phone of the same platform replaces the old one.
	a := e.connectPhone(alice.AccessToken, "android")
	b := e.connectPhone(alice.AccessToken, "android")
	if a.DeviceToken.DeviceID != b.DeviceToken.DeviceID {
		t.Fatal("same-platform reconnect should reuse the device")
	}
	if st, _ := e.otPost("alice", a.Token, fixture(t, "location-android.json")); st != http.StatusUnauthorized {
		t.Fatalf("replaced token still works: %d", st)
	}
	if st, _ := e.otPost("alice", b.Token, fixture(t, "location-android.json")); st != http.StatusOK {
		t.Fatalf("new token: %d", st)
	}

	e.expect(http.StatusBadRequest, "POST", "/api/v1/me/device-tokens", alice.AccessToken, map[string]string{"platform": "web"})
}

func TestOwnTracksLockout(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ph := e.connectPhone(alice.AccessToken, "ios")
	for i := 0; i < 10; i++ {
		if st, _ := e.otPost("alice", "wrong", map[string]any{"_type": "lwt"}); st != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, st)
		}
	}
	if st, _ := e.otPost("alice", "wrong", map[string]any{"_type": "lwt"}); st != http.StatusTooManyRequests {
		t.Fatalf("lockout not applied: %d", st)
	}
	// A3: failures by someone else must not lock the real phone out (its token is still valid).
	if st, _ := e.otPost("alice", ph.Token, map[string]any{"_type": "lwt"}); st != http.StatusOK {
		t.Fatalf("valid token blocked by failures: %d", st)
	}
	if resp, _ := e.do("POST", "/api/v1/owntracks", "", map[string]any{"_type": "lwt"}, nil); resp.StatusCode != http.StatusUnauthorized ||
		resp.Header.Get("WWW-Authenticate") == "" {
		t.Fatalf("no basic challenge: %d", resp.StatusCode)
	}
}

func TestOwnTracksMappingAndReplay(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	e.family(alice, bob)
	ph := e.connectPhone(alice.AccessToken, "ios")

	now := e.now.Unix()
	msg := fixture(t, "location-android.json")
	msg["tst"] = now - 30
	msg["vel"] = 36.0 // km/h
	msg["cog"] = 90.0
	msg["acc"] = 18.0
	if st, _ := e.otPost("alice", ph.Token, msg); st != http.StatusOK {
		t.Fatalf("post: %d", st)
	}
	l, err := e.st.GetLastLocation(t.Context(), alice.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if l.Lat != msg["lat"] || l.Lon != msg["lon"] || l.RecordedAt != now-30 || l.Source != "owntracks" {
		t.Fatalf("mapping: %+v", l)
	}
	if l.SpeedMps == nil || *l.SpeedMps != 10 || l.HeadingDeg == nil || *l.HeadingDeg != 90 || l.AccuracyM == nil || *l.AccuracyM != 18 {
		t.Fatalf("units: speed=%v heading=%v acc=%v", l.SpeedMps, l.HeadingDeg, l.AccuracyM)
	}
	if l.BatteryPct == nil || *l.BatteryPct != 64 || l.BatteryCharging == nil || !*l.BatteryCharging || l.Stationary {
		t.Fatalf("battery/stationary: %+v", l)
	}
	// Replay (OwnTracks retries its queue): no duplicate.
	e.otPost("alice", ph.Token, msg)
	pts, _ := e.st.GetHistory(t.Context(), alice.User.ID, now-3600, now+3600)
	if len(pts) != 1 {
		t.Fatalf("replay stored %d points", len(pts))
	}
	// A queued point from 2 h ago is kept (only the future side is clamped).
	old := fixture(t, "location-ios.json")
	old["tst"] = now - 7200
	e.otPost("alice", ph.Token, old)
	pts, _ = e.st.GetHistory(t.Context(), alice.User.ID, now-8000, now+3600)
	if len(pts) != 2 || pts[0].RecordedAt != now-7200 {
		t.Fatalf("old queued point: %d points", len(pts))
	}
	// Future tst is clamped to now.
	fut := fixture(t, "location-ios.json")
	fut["tst"] = now + 7200
	fut["lat"] = 52.38
	e.otPost("alice", ph.Token, fut)
	if l, _ := e.st.GetLastLocation(t.Context(), alice.User.ID); l.RecordedAt != now {
		t.Fatalf("future not clamped: %d", l.RecordedAt)
	}

	// Validation, tolerated messages.
	if st, _ := e.otPost("alice", ph.Token, map[string]any{"_type": "location", "tst": now}); st != http.StatusBadRequest {
		t.Fatalf("missing lat/lon: %d", st)
	}
	if st, out := e.otPost("alice", ph.Token, ""); st != http.StatusOK || out == nil {
		t.Fatalf("empty body: %d", st)
	}
	for _, f := range []string{"transition.json", "lwt.json"} {
		if st, _ := e.otPost("alice", ph.Token, fixture(t, f)); st != http.StatusOK {
			t.Fatalf("%s: %d", f, st)
		}
	}
	if st, _ := e.otPost("alice", ph.Token, map[string]any{"_type": "somethingNew"}); st != http.StatusOK {
		t.Fatalf("unknown type: %d", st)
	}
	pts, _ = e.st.GetHistory(t.Context(), alice.User.ID, now-8000, now+3600)
	if len(pts) != 3 {
		t.Fatalf("non-location messages stored points: %d", len(pts))
	}

	// The device heartbeat and status are visible in the token list.
	var list []struct {
		LastUsedAt     *int64  `json:"last_used_at"`
		LastBatteryPct *int64  `json:"last_battery_pct"`
		LastTrigger    *string `json:"last_trigger"`
	}
	list = decode[[]struct {
		LastUsedAt     *int64  `json:"last_used_at"`
		LastBatteryPct *int64  `json:"last_battery_pct"`
		LastTrigger    *string `json:"last_trigger"`
	}](t, e.expect(http.StatusOK, "GET", "/api/v1/me/device-tokens", alice.AccessToken, nil))
	if len(list) != 1 || list[0].LastUsedAt == nil || list[0].LastBatteryPct == nil || list[0].LastTrigger == nil || *list[0].LastTrigger != "u" {
		t.Fatalf("device status: %+v", list)
	}
}

func TestDeriveStationary(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	prev := &store.Location{Lat: 52.37, Lon: 4.89, RecordedAt: 1000}
	cases := []struct {
		name string
		vel  *float64
		prev *store.Location
		lat  float64
		at   int64
		want bool
	}{
		{"vel 0", f(0), nil, 0, 0, true},
		{"vel 1.9", f(1.9), nil, 0, 0, true},
		{"vel 2", f(2), prev, 52.37, 1001, false},
		{"vel wins over distance", f(30), prev, 52.37, 1001, false},
		{"no vel, no prev", nil, nil, 52.37, 1000, false},
		{"no vel, 11 m, 5 min", nil, prev, 52.3701, 1300, true},
		{"no vel, 111 m", nil, prev, 52.371, 1300, false},
		{"no vel, close but 16 min", nil, prev, 52.3701, 1000 + 960, false},
		{"no vel, prev newer", nil, prev, 52.3701, 900, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := deriveStationary(c.vel, c.prev, c.lat, 4.89, c.at); got != c.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestOwnTracksPausedStoresNothing(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	e.family(alice, bob)
	ph := e.connectPhone(alice.AccessToken, "ios")
	e.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", alice.AccessToken, map[string]bool{"paused": true})
	msg := fixture(t, "location-ios.json")
	msg["tst"] = e.now.Unix()
	if st, _ := e.otPost("alice", ph.Token, msg); st != http.StatusOK {
		t.Fatalf("paused post: %d", st)
	}
	if _, err := e.st.GetLastLocation(t.Context(), alice.User.ID); err == nil {
		t.Fatal("point stored while paused")
	}
	// Bob's phone does not receive paused Alice.
	bp := e.connectPhone(bob.AccessToken, "android")
	_, out := e.otPost("bob", bp.Token, map[string]any{"_type": "lwt"})
	if len(ofType(out, "location")) != 0 {
		t.Fatalf("paused member sent to friends: %v", out)
	}
}

func TestOwnTracksFriendsCardsPingAndWaypoints(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	famID := e.family(alice, bob)
	ap := e.connectPhone(alice.AccessToken, "ios")
	bp := e.connectPhone(bob.AccessToken, "android")
	now := e.now.Unix()

	// Bob has a point; Alice's first post gets Bob's card (before his location) and his location.
	b := fixture(t, "location-android.json")
	b["tst"] = now - 60
	e.otPost("bob", bp.Token, b)
	a := fixture(t, "location-ios.json")
	a["tst"] = now - 10
	_, out := e.otPost("alice", ap.Token, a)
	if len(out) < 2 || out[0]["_type"] != "card" || out[0]["tid"] != "BO" || out[0]["name"] != "Bob" {
		t.Fatalf("card first: %v", out)
	}
	locs := ofType(out, "location")
	if len(locs) != 1 || locs[0]["tid"] != "BO" || locs[0]["lat"] != b["lat"] || locs[0]["tst"] != float64(now-60) {
		t.Fatalf("friend location: %v", locs)
	}
	if cmds(out, "clearWaypoints") != 1 || cmds(out, "setWaypoints") != 1 {
		t.Fatalf("initial waypoint sync (no places: iOS gets only the follow region): %v", out)
	}

	// Second post: no card, no waypoints (nothing changed).
	_, out = e.otPost("alice", ap.Token, map[string]any{"_type": "lwt"})
	if len(ofType(out, "card")) != 0 || len(ofType(out, "cmd")) != 0 || len(ofType(out, "location")) != 1 {
		t.Fatalf("unchanged sync: %v", out)
	}

	// Rename -> cards resent. New place -> clear + full set with stable desc/tst.
	e.expect(http.StatusOK, "PUT", "/api/v1/me", bob.AccessToken, map[string]string{"display_name": "Bobby"})
	e.expect(http.StatusCreated, "POST", "/api/v1/families/"+famID+"/places", alice.AccessToken, map[string]any{
		"name": "Home", "lat": 52.37, "lon": 4.89, "radius_m": 120, "icon": "home",
	})
	_, out = e.otPost("alice", ap.Token, map[string]any{"_type": "lwt"})
	if cards := ofType(out, "card"); len(cards) != 1 || cards[0]["name"] != "Bobby" {
		t.Fatalf("cards after rename: %v", out)
	}
	if cmds(out, "clearWaypoints") != 1 || cmds(out, "setWaypoints") != 1 {
		t.Fatalf("waypoints after place change: %v", out)
	}
	for _, c := range ofType(out, "cmd") {
		if c["action"] == "setWaypoints" {
			wps := c["waypoints"].(map[string]any)["waypoints"].([]any)
			wp := wps[0].(map[string]any)
			if wp["desc"] != "Home" || wp["rad"] != float64(120) || wp["tst"] == nil {
				t.Fatalf("waypoint: %v", wp)
			}
		}
	}

	// Ping: Bob asks for Alice -> cmd on each of Alice's posts until a t:"r" point fulfils it.
	e.now = e.now.Add(3 * time.Minute) // location no longer fresh
	e.expect(http.StatusAccepted, "POST", "/api/v1/members/"+alice.User.ID+"/ping", bob.AccessToken, nil)
	_, out = e.otPost("alice", ap.Token, map[string]any{"_type": "lwt"})
	if cmds(out, "reportLocation") != 1 {
		t.Fatalf("ping cmd missing: %v", out)
	}
	r := fixture(t, "location-t-r.json")
	r["tst"] = e.now.Unix() // a fresh fix (a stale cached one starts a GPS burst: ios_bursts_test.go)
	_, out = e.otPost("alice", ap.Token, r)
	if cmds(out, "reportLocation") != 0 {
		t.Fatalf("ping not fulfilled by t:r: %v", out)
	}
	if l, _ := e.st.GetLastLocation(t.Context(), alice.User.ID); l.Source != "one_shot" {
		t.Fatalf("t:r source = %s", l.Source)
	}
	feed := decode[feedResp](t, e.expect(http.StatusOK, "GET", "/api/v1/families/"+famID+"/events", bob.AccessToken, nil))
	found := false
	for _, en := range feed.Entries {
		if en.Kind == "ping_fulfilled" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no ping_fulfilled in feed: %+v", feed.Entries)
	}
}

func TestOwnTracksPlaceEventAndFreshness(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	famID := e.family(alice, bob)
	e.expect(http.StatusCreated, "POST", "/api/v1/families/"+famID+"/places", alice.AccessToken, map[string]any{
		"name": "Home", "lat": 52.370216, "lon": 4.895168, "radius_m": 100, "icon": "home",
	})
	bp := e.connectPhone(bob.AccessToken, "android")
	now := e.now.Unix()
	m := fixture(t, "location-ios.json") // at Home
	m["tst"] = now
	e.otPost("bob", bp.Token, m)

	feed := decode[feedResp](t, e.expect(http.StatusOK, "GET", "/api/v1/families/"+famID+"/events", alice.AccessToken, nil))
	entered := false
	for _, en := range feed.Entries {
		entered = entered || en.Kind == "place_enter"
	}
	if !entered {
		t.Fatalf("OwnTracks point did not produce a place event: %+v", feed.Entries)
	}

	// The OwnTracks device counts as seen (24 h offline window: state package tests).
	mem := decode[membersResp](t, e.expect(http.StatusOK, "GET", "/api/v1/families/"+famID+"/members", alice.AccessToken, nil))
	for _, x := range mem.Members {
		if x.User.ID == bob.User.ID && x.State != "stationary" {
			t.Fatalf("OwnTracks member state = %s", x.State)
		}
	}
}

func TestFamilyTIDsUnique(t *testing.T) {
	users := []*store.User{
		{ID: "1", DisplayName: "Anna Bakker"},
		{ID: "2", DisplayName: "Arthur Bos"},
		{ID: "3", DisplayName: "Ab"},
		{ID: "4", DisplayName: "Z"},
		{ID: "5", DisplayName: "émile"},
	}
	got := familyTIDs(users)
	seen := map[string]bool{}
	for _, u := range users {
		tid := got[u.ID]
		if len([]rune(tid)) != 2 || seen[tid] {
			t.Fatalf("tid %q for %s (all: %v)", tid, u.DisplayName, got)
		}
		seen[tid] = true
	}
	if got["1"] != "AB" || got["2"] != "A2" || got["4"] != "ZX" {
		t.Fatalf("tids: %v", got)
	}
}

func TestOwnTracksCardFace(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	e.family(alice, bob)

	// A 300×200 noisy RGBA avatar: cropped to a square and shrunk under the 40 KB cap.
	src := image.NewNRGBA(image.Rect(0, 0, 300, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 300; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 7), G: uint8(y * 13), B: uint8((x * y) % 251), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	resp, raw := e.do("PUT", "/api/v1/me/avatar", bob.AccessToken, buf.Bytes(), map[string]string{"Content-Type": "image/png"})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("avatar upload: %d %s", resp.StatusCode, raw)
	}

	ap := e.connectPhone(alice.AccessToken, "ios")
	_, out := e.otPost("alice", ap.Token, map[string]any{"_type": "lwt"})
	cards := ofType(out, "card")
	if len(cards) != 1 {
		t.Fatalf("cards: %v", out)
	}
	face, _ := cards[0]["face"].(string)
	dec, err := base64.StdEncoding.DecodeString(face)
	if err != nil || len(dec) == 0 || len(dec) > cardFaceMaxBytes {
		t.Fatalf("face: %d bytes, err %v", len(dec), err)
	}
	img, err := png.Decode(bytes.NewReader(dec))
	if err != nil || img.Bounds().Dx() != img.Bounds().Dy() || img.Bounds().Dx() > cardFaceSize {
		t.Fatalf("face image: %v %v", err, img.Bounds())
	}

	// No avatar: the card has no face.
	bp := e.connectPhone(bob.AccessToken, "android")
	_, out = e.otPost("bob", bp.Token, map[string]any{"_type": "lwt"})
	if c := ofType(out, "card"); len(c) != 1 || c[0]["face"] != nil {
		t.Fatalf("card without avatar: %v", out)
	}
}

func TestPWAServedAndRootRedirect(t *testing.T) {
	e := newEnv(t)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(e.srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/app" {
		t.Fatalf("root: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	r, _ := e.do("GET", "/app", "", nil, nil)
	if r.StatusCode != 200 || !strings.Contains(r.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("/app: %d csp=%q", r.StatusCode, r.Header.Get("Content-Security-Policy"))
	}
	if r, _ := e.do("GET", "/healthz", "", nil, nil); r.StatusCode != 200 {
		t.Fatal("healthz shadowed")
	}
}
