package api

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

type coarseEnv struct {
	*testEnv
	alice, bob tokenResp
	fam        string
	ap, bp     deviceTokenCreatedResp
}

func newCoarseEnv(t *testing.T, bobPlatform string) *coarseEnv {
	e := newEnv(t)
	alice, bob := e.register("alice"), e.register("bob")
	c := &coarseEnv{testEnv: e, alice: alice, bob: bob}
	c.fam = e.family(alice, bob)
	c.ap = e.connectPhone(alice.AccessToken, "android")
	c.bp = e.connectPhone(bob.AccessToken, bobPlatform)
	return c
}

var coarseSeq int64

// bobPost posts one OwnTracks location for bob.
func (c *coarseEnv) bobPost(lat, lon, acc float64, batt int, extra map[string]any) []map[string]any {
	c.t.Helper()
	coarseSeq++
	msg := map[string]any{"_type": "location", "t": "u", "lat": lat, "lon": lon, "acc": acc, "batt": batt, "bs": 1,
		"tst": c.now.Unix() - 3000 + coarseSeq*10}
	for k, v := range extra {
		msg[k] = v
	}
	st, out := c.otPost("bob", c.bp.Token, msg)
	if st != http.StatusOK {
		c.t.Fatalf("post: %d", st)
	}
	return out
}

func (c *coarseEnv) count(where string) int {
	c.t.Helper()
	var n int
	if err := c.st.DB.QueryRow(`SELECT COUNT(1) FROM locations WHERE ` + where).Scan(&n); err != nil {
		c.t.Fatal(err)
	}
	return n
}

func (c *coarseEnv) summary() map[string]any {
	c.t.Helper()
	return decode[map[string]any](c.t, c.expect(http.StatusOK, "GET", "/api/v1/members/"+c.bob.User.ID+"/location", c.alice.AccessToken, nil))
}

func (c *coarseEnv) history() []any {
	c.t.Helper()
	h := decode[map[string]any](c.t, c.expect(http.StatusOK, "GET",
		"/api/v1/members/"+c.bob.User.ID+"/history?from=1&to="+strconv.FormatInt(c.now.Unix()+10, 10), c.alice.AccessToken, nil))
	return h["points"].([]any)
}

func friendLoc(c *coarseEnv) map[string]any {
	c.t.Helper()
	_, out := c.otPost("alice", c.ap.Token, map[string]any{"_type": "lwt"})
	for _, m := range ofType(out, "location") {
		if m["tid"] == "BO" {
			return m
		}
	}
	return nil
}

func TestCoarsePointStoredButInert(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.expect(http.StatusCreated, "POST", "/api/v1/families/"+c.fam+"/places", c.alice.AccessToken,
		map[string]any{"name": "Home", "lat": 52.37, "lon": 4.89, "radius_m": 100, "icon": "home"})

	// A normal fix inside Home, then a coarse fix far away (acc 600 > default 250).
	c.bobPost(52.37, 4.89, 20, 80, map[string]any{"conn": "w"})
	before := c.summary()
	if before["current_place"] == nil {
		t.Fatalf("expected at Home: %v", before)
	}
	histBefore := len(c.history())
	feedBefore := string(c.expect(http.StatusOK, "GET", "/api/v1/families/"+c.fam+"/events", c.alice.AccessToken, nil))

	c.now = c.now.Add(2 * time.Minute)
	c.bobPost(52.45, 4.99, 600, 41, map[string]any{"trigger": "x", "t": "c", "conn": "m"})

	if c.count("coarse = 1") != 1 || c.count("coarse = 0") != 1 {
		t.Fatalf("rows: coarse %d fine %d", c.count("coarse = 1"), c.count("coarse = 0"))
	}
	after := c.summary()
	ll, bl := after["last_location"].(map[string]any), before["last_location"].(map[string]any)
	if ll["lat"] != bl["lat"] || ll["recorded_at"] != bl["recorded_at"] {
		t.Fatalf("last location moved: %v -> %v", bl, ll)
	}
	if after["current_place"] == nil || after["state"] != before["state"] {
		t.Fatalf("place/state changed: %v", after)
	}
	if after["battery_pct"] != float64(41) {
		t.Fatalf("battery should update: %v", after["battery_pct"])
	}
	if after["last_seen_at"].(float64) <= before["last_seen_at"].(float64) {
		t.Fatalf("last_seen should advance: %v -> %v", before["last_seen_at"], after["last_seen_at"])
	}
	if len(c.history()) != histBefore {
		t.Fatalf("coarse point in history")
	}
	if feed := string(c.expect(http.StatusOK, "GET", "/api/v1/families/"+c.fam+"/events", c.alice.AccessToken, nil)); feed != feedBefore {
		t.Fatalf("feed changed: %s", feed)
	}
	if f := friendLoc(c); f == nil || f["lat"] != 52.37 {
		t.Fatalf("friend card moved: %v", f)
	}
	var trig string
	if err := c.st.DB.QueryRow(`SELECT last_trigger FROM devices WHERE id = ?`, c.bp.DeviceToken.DeviceID).Scan(&trig); err != nil || trig != "c" {
		t.Fatalf("last_trigger %q %v", trig, err)
	}
	var ssidConn string
	_ = c.st.DB.QueryRow(`SELECT COALESCE(last_conn,'') FROM devices WHERE id = ?`, c.bp.DeviceToken.DeviceID).Scan(&ssidConn)
	if ssidConn != "m" {
		t.Fatalf("wifi diagnostics conn %q", ssidConn)
	}

	// GPX / member JSON follow the history (no coarse); the account export keeps everything.
	gpx := string(c.expect(http.StatusOK, "GET", "/api/v1/members/"+c.bob.User.ID+"/export", c.alice.AccessToken, nil))
	if strings.Count(gpx, "<trkpt") != 1 {
		t.Fatalf("gpx: %s", gpx)
	}
	exp := decode[struct {
		Locations []struct {
			Lat    float64 `json:"lat"`
			Coarse bool    `json:"coarse"`
		} `json:"locations"`
	}](t, c.expect(http.StatusOK, "GET", "/api/v1/me/export", c.bob.AccessToken, nil))
	if len(exp.Locations) != 2 || exp.Locations[0].Coarse || !exp.Locations[1].Coarse || exp.Locations[1].Lat != 52.45 {
		t.Fatalf("export: %+v", exp.Locations)
	}
}

func TestCoarseThresholds(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.bobPost(52.37, 4.89, 200, 80, nil) // under the default 250
	if c.count("coarse = 1") != 0 {
		t.Fatal("acc 200 must be normal")
	}
	c.bobPost(52.37, 4.89, 250, 80, nil) // equal: not worse than
	c.bobPost(52.37, 4.89, 251, 80, nil)
	if c.count("coarse = 1") != 1 {
		t.Fatalf("251 should be coarse, got %d", c.count("coarse = 1"))
	}
	c.bobPost(52.37, 4.89, 0, 80, nil) // acc 0 = unknown
	noAcc := map[string]any{"_type": "location", "lat": 52.37, "lon": 4.89, "tst": c.now.Unix() - 100}
	if st, _ := c.otPost("bob", c.bp.Token, noAcc); st != http.StatusOK {
		t.Fatal(st)
	}
	if c.count("coarse = 1") != 1 {
		t.Fatal("unknown accuracy must not be coarse")
	}

	// Threshold 0 turns the filter off.
	id := c.bp.DeviceToken.ID
	c.otSettingsPut(c.bob.AccessToken, id, http.StatusOK, map[string]any{"preset": "custom", "settings": map[string]any{"ignoreInaccurateLocations": 0}})
	c.bobPost(52.37, 4.89, 900, 80, nil)
	if c.count("coarse = 1") != 1 {
		t.Fatal("threshold 0 must disable the filter")
	}
	// A custom threshold of 100 makes 150 coarse.
	c.otSettingsPut(c.bob.AccessToken, id, http.StatusOK, map[string]any{"preset": "custom", "settings": map[string]any{"ignoreInaccurateLocations": 100}})
	c.bobPost(52.37, 4.89, 150, 80, nil)
	if c.count("coarse = 1") != 2 {
		t.Fatalf("custom threshold: %d", c.count("coarse = 1"))
	}
}

func TestCoarseWebPointsNeverCoarse(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.expect(http.StatusOK, "POST", "/api/v1/locations", c.bob.AccessToken, map[string]any{"points": []map[string]any{
		{"lat": 52.37, "lon": 4.89, "accuracy_m": 4000, "recorded_at": c.now.Unix(), "idempotency_key": "w1", "source": "web"},
	}})
	if c.count("coarse = 1") != 0 || c.count("coarse = 0") != 1 {
		t.Fatal("web point must not be coarse")
	}
}

func TestCoarseAnchoredPointIsNotCoarse(t *testing.T) {
	w := newWifiEnv(t)
	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
	w.anchor()
	w.post(farLat, homeLon, 900, "HomeNet", wifiBSSID) // pinned at Home: fine whatever it claims
	var n int
	if err := w.st.DB.QueryRow(`SELECT COUNT(1) FROM locations WHERE coarse = 1`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("anchored point coarse: %d %v", n, err)
	}
	// The same fix without Wi-Fi is coarse.
	w.post(farLat, homeLon, 900, "", "")
	if err := w.st.DB.QueryRow(`SELECT COUNT(1) FROM locations WHERE coarse = 1`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("plain far fix: %d %v", n, err)
	}
}

func TestCoarseDoesNotFulfilPing(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.bobPost(52.37, 4.89, 20, 80, map[string]any{"tst": c.now.Unix() - 3600})
	r := decode[map[string]any](t, c.expect(http.StatusAccepted, "POST", "/api/v1/members/"+c.bob.User.ID+"/ping", c.alice.AccessToken, nil))
	path := "/api/v1/me/pings/" + strconv.FormatInt(int64(r["ping_id"].(float64)), 10)

	out := c.bobPost(52.5, 4.9, 600, 70, map[string]any{"t": "r", "tst": c.now.Unix()})
	info := decode[map[string]any](t, c.expect(http.StatusOK, "GET", path, c.bob.AccessToken, nil))
	if info["status"] != "pending" || cmds(out, "reportLocation") != 1 {
		t.Fatalf("coarse reply fulfilled the ping: %v %v", info, out)
	}
	c.bobPost(52.37, 4.89, 30, 70, map[string]any{"t": "r", "tst": c.now.Unix() + 5})
	info = decode[map[string]any](t, c.expect(http.StatusOK, "GET", path, c.bob.AccessToken, nil))
	if info["status"] != "fulfilled" {
		t.Fatalf("good reply should fulfil: %v", info)
	}
}

func TestOTIgnoreInaccuratePerPlatform(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ios := e.connectPhone(alice.AccessToken, "ios")
	and := e.connectPhone(alice.AccessToken, "android")
	if ios.Config["ignoreInaccurateLocations"] != float64(0) || and.Config["ignoreInaccurateLocations"] != float64(250) {
		t.Fatalf("setup: ios %v android %v", ios.Config["ignoreInaccurateLocations"], and.Config["ignoreInaccurateLocations"])
	}
	// The setting the user sees is the server threshold: still 250 for the iPhone.
	if st := e.otSettingsGet(alice.AccessToken, ios.DeviceToken.ID); st.Settings["ignoreInaccurateLocations"] != 250 || st.Platform != "ios" || st.Status.State != "active" {
		t.Fatalf("ios settings: %+v", st)
	}

	// Editing the threshold of an iPhone sends nothing (the phone value stays 0); other keys resend 0.
	e.otSettingsPut(alice.AccessToken, ios.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "custom", "settings": map[string]any{"ignoreInaccurateLocations": 100}})
	if st := e.otSettingsGet(alice.AccessToken, ios.DeviceToken.ID); st.Status.State != "active" || st.Settings["ignoreInaccurateLocations"] != 100 {
		t.Fatalf("ios threshold edit: %+v", st)
	}
	e.otSettingsPut(alice.AccessToken, ios.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "custom", "settings": map[string]any{"ignoreInaccurateLocations": 100, "locatorDisplacement": 300}})
	_, out := e.otPost("alice", ios.Token, e.otLoc())
	if c := setConfig(out); c == nil || c["ignoreInaccurateLocations"] != float64(0) || c["locatorDisplacement"] != float64(300) {
		t.Fatalf("ios setConfiguration: %v", out)
	}
	e.otSettingsPut(alice.AccessToken, and.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "custom", "settings": map[string]any{"ignoreInaccurateLocations": 120}})
	_, out = e.otPost("alice", and.Token, e.otLoc())
	if c := setConfig(out); c == nil || c["ignoreInaccurateLocations"] != float64(120) {
		t.Fatalf("android setConfiguration: %v", out)
	}
}

// Every phone that last received an older payload version gets exactly one resend, iPhones with 0.
func TestOTPayloadV3ResendOnce(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	for _, platform := range []string{"ios", "android"} {
		ph := e.connectPhone(alice.AccessToken, platform)
		want := float64(250)
		if platform == "ios" {
			want = 0
		}
		// Stored hash from payload version 2 with the old per-platform-agnostic values.
		if _, err := e.st.DB.Exec(`UPDATE devices SET owntracks_settings_hash = ? WHERE id = ?`,
			otHashVersion(otPresetSettings("balanced", nil), 2), ph.DeviceToken.DeviceID); err != nil {
			t.Fatal(err)
		}
		_, out := e.otPost("alice", ph.Token, e.otLoc())
		if c := setConfig(out); c == nil || c["ignoreInaccurateLocations"] != want {
			t.Fatalf("%s resend: %v", platform, out)
		}
		_, out = e.otPost("alice", ph.Token, e.otLoc())
		if setConfig(out) != nil {
			t.Fatalf("%s resent twice: %v", platform, out)
		}
	}
	// A never-configured iPhone (empty hash) is repaired once too.
	ph := e.connectPhone(alice.AccessToken, "ios")
	if _, err := e.st.DB.Exec(`UPDATE devices SET owntracks_settings_hash = '' WHERE id = ?`, ph.DeviceToken.DeviceID); err != nil {
		t.Fatal(err)
	}
	_, out := e.otPost("alice", ph.Token, e.otLoc())
	if c := setConfig(out); c == nil || c["ignoreInaccurateLocations"] != float64(0) {
		t.Fatalf("legacy ios: %v", out)
	}
	_, out = e.otPost("alice", ph.Token, e.otLoc())
	if setConfig(out) != nil {
		t.Fatalf("legacy ios resent twice: %v", out)
	}
}
