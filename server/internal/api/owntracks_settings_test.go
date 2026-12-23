package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"testing"
	"time"
)

type otStatusResp struct {
	Preset    string         `json:"preset"`
	Settings  map[string]int `json:"settings"`
	Defaults  map[string]int `json:"defaults"`
	LiveUntil *int64         `json:"live_until"`
	Platform  string         `json:"platform"`
	Status    struct {
		State       string `json:"state"`
		SentAt      *int64 `json:"sent_at"`
		ActiveSince *int64 `json:"active_since"`
	} `json:"status"`
}

func (e *testEnv) otSettingsGet(access, id string) otStatusResp {
	e.t.Helper()
	return decode[otStatusResp](e.t, e.expect(http.StatusOK, "GET", "/api/v1/me/device-tokens/"+id+"/settings", access, nil))
}

func (e *testEnv) otSettingsPut(access, id string, want int, body any) []byte {
	e.t.Helper()
	return e.expect(want, "PUT", "/api/v1/me/device-tokens/"+id+"/settings", access, body)
}

func setConfig(msgs []map[string]any) map[string]any {
	for _, m := range ofType(msgs, "cmd") {
		if m["action"] == "setConfiguration" {
			c, _ := m["configuration"].(map[string]any)
			return c
		}
	}
	return nil
}

func (e *testEnv) otLoc() map[string]any {
	l := fixture(e.t, "location-android.json")
	l["tst"] = e.now.Unix()
	return l
}

func TestOTSettingsSetupPayloadAndUntouchedPhone(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ph := e.connectPhone(alice.AccessToken, "android")
	if ph.Config["reverseGeocodeProvider"] != "None" {
		t.Fatalf("setup payload must switch reverse geocoding off: %v", ph.Config)
	}
	if ph.Config["ignoreInaccurateLocations"] != float64(250) {
		t.Fatalf("ignoreInaccurateLocations default: %v", ph.Config)
	}
	if ph.Config["locatorDisplacement"] != float64(200) || ph.Config["locatorInterval"] != float64(300) {
		t.Fatalf("setup defaults changed: %v", ph.Config)
	}
	// An untouched phone never receives a setConfiguration (also right after an upgrade).
	for i := 0; i < 2; i++ {
		_, out := e.otPost("alice", ph.Token, e.otLoc())
		if cmds(out, "setConfiguration") != 0 {
			t.Fatalf("untouched phone got a config: %v", out)
		}
	}
	got := e.otSettingsGet(alice.AccessToken, ph.DeviceToken.ID)
	if got.Preset != "balanced" || got.Platform != "android" || got.Status.State != "active" || got.Settings["ping"] != 15 {
		t.Fatalf("unexpected: %+v", got)
	}
}

func TestOTSettingsPresetsDeliveredOnceAndStatus(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ph := e.connectPhone(alice.AccessToken, "ios")
	id := ph.DeviceToken.ID

	e.otSettingsPut(alice.AccessToken, id, http.StatusOK, map[string]any{"preset": "battery"})
	if st := e.otSettingsGet(alice.AccessToken, id); st.Preset != "battery" || st.Status.State != "pending" || st.Platform != "ios" {
		t.Fatalf("pending expected: %+v", st)
	}
	_, out := e.otPost("alice", ph.Token, e.otLoc())
	c := setConfig(out)
	if c == nil || c["_type"] != "configuration" || c["locatorDisplacement"] != float64(500) || c["locatorInterval"] != float64(900) ||
		c["ping"] != float64(30) || c["monitoring"] != float64(1) || c["reverseGeocodeProvider"] != "None" {
		t.Fatalf("battery config: %v", out)
	}
	// The switches Hearth depends on are repaired with every delivery.
	if c["extendedData"] != true || c["autostartOnBoot"] != true || c["ignoreStaleLocations"] != float64(1) || c["pegLocatorFastestIntervalToInterval"] != true {
		t.Fatalf("pinned switches missing: %v", c)
	}
	for _, k := range []string{"mode", "url", "auth", "username", "password", "deviceId", "tid", "cmd", "remoteConfiguration", "allowRemoteLocation"} {
		if _, ok := c[k]; ok {
			t.Fatalf("connection key %s must never be sent", k)
		}
	}
	if st := e.otSettingsGet(alice.AccessToken, id); st.Status.State != "sent" || st.Status.SentAt == nil {
		t.Fatalf("sent expected: %+v", st)
	}
	// Not repeated while unchanged; the next post proves the phone is alive.
	e.now = e.now.Add(time.Minute)
	_, out = e.otPost("alice", ph.Token, e.otLoc())
	if setConfig(out) != nil {
		t.Fatalf("config repeated: %v", out)
	}
	st := e.otSettingsGet(alice.AccessToken, id)
	if st.Status.State != "active" || st.Status.ActiveSince == nil || *st.Status.ActiveSince != e.now.Unix() {
		t.Fatalf("active expected: %+v", st)
	}
	// Back to Balanced sends the full balanced set once.
	e.otSettingsPut(alice.AccessToken, id, http.StatusOK, map[string]any{"preset": "balanced"})
	_, out = e.otPost("alice", ph.Token, e.otLoc())
	if c := setConfig(out); c == nil || c["locatorDisplacement"] != float64(200) {
		t.Fatalf("balanced config: %v", out)
	}
	_, out = e.otPost("alice", ph.Token, e.otLoc())
	if setConfig(out) != nil {
		t.Fatalf("repeated: %v", out)
	}
}

func TestOTSettingsLiveExpiryRevertsOnce(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ph := e.connectPhone(alice.AccessToken, "android")
	id := ph.DeviceToken.ID
	e.otSettingsPut(alice.AccessToken, id, http.StatusBadRequest, map[string]any{"preset": "live"})
	e.otSettingsPut(alice.AccessToken, id, http.StatusBadRequest, map[string]any{"preset": "live", "live_hours": 3})
	e.otSettingsPut(alice.AccessToken, id, http.StatusBadRequest, map[string]any{"preset": "battery", "live_hours": 1})
	raw := e.otSettingsPut(alice.AccessToken, id, http.StatusOK, map[string]any{"preset": "live", "live_hours": 2})
	st := decode[otStatusResp](t, raw)
	if st.LiveUntil == nil || *st.LiveUntil != e.now.Unix()+7200 || st.Settings["monitoring"] != 2 {
		t.Fatalf("live: %+v", st)
	}
	_, out := e.otPost("alice", ph.Token, e.otLoc())
	if c := setConfig(out); c == nil || c["monitoring"] != float64(2) || c["downgrade"] != float64(20) || c["moveModeLocatorInterval"] != float64(10) {
		t.Fatalf("live config: %v", out)
	}
	e.now = e.now.Add(2*time.Hour + time.Second)
	_, out = e.otPost("alice", ph.Token, e.otLoc())
	if c := setConfig(out); c == nil || c["monitoring"] != float64(1) {
		t.Fatalf("expected revert to balanced: %v", out)
	}
	_, out = e.otPost("alice", ph.Token, e.otLoc())
	if setConfig(out) != nil {
		t.Fatalf("revert sent twice: %v", out)
	}
	if st := e.otSettingsGet(alice.AccessToken, id); st.Preset != "balanced" || st.LiveUntil != nil {
		t.Fatalf("after expiry: %+v", st)
	}
}

func TestOTSettingsLiveExpiryWhileViewing(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ph := e.connectPhone(alice.AccessToken, "android")
	id := ph.DeviceToken.ID
	e.otSettingsPut(alice.AccessToken, id, http.StatusOK, map[string]any{"preset": "live", "live_hours": 1})
	e.otPost("alice", ph.Token, e.otLoc())
	e.now = e.now.Add(2 * time.Hour)
	st := e.otSettingsGet(alice.AccessToken, id)
	if st.Preset != "balanced" || st.Status.State != "pending" {
		t.Fatalf("expired live should be pending balanced: %+v", st)
	}
}

func TestOTSettingsCustomValidation(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ph := e.connectPhone(alice.AccessToken, "android")
	id := ph.DeviceToken.ID
	bad := []map[string]any{
		{"preset": "nope"},
		{"preset": ""},
		{"preset": "custom", "settings": map[string]any{"url": "https://evil"}},
		{"preset": "custom", "settings": map[string]any{"password": "x"}},
		{"preset": "custom", "settings": map[string]any{"cmd": false}},
		{"preset": "custom", "settings": map[string]any{"remoteConfiguration": false}},
		{"preset": "custom", "settings": map[string]any{"mode": 0}},
		{"preset": "custom", "settings": map[string]any{"deviceId": "x"}},
		{"preset": "custom", "settings": map[string]any{"locatorDisplacement": 10}},
		{"preset": "custom", "settings": map[string]any{"locatorDisplacement": 1001}},
		{"preset": "custom", "settings": map[string]any{"locatorInterval": 29}},
		{"preset": "custom", "settings": map[string]any{"monitoring": 3}},
		{"preset": "custom", "settings": map[string]any{"monitoring": 0}},
		{"preset": "custom", "settings": map[string]any{"ping": 14}},
		{"preset": "custom", "settings": map[string]any{"ping": 12.5}},
		{"preset": "custom", "settings": map[string]any{"ping": "30"}},
		{"preset": "battery", "settings": map[string]any{"ping": 30}},
		{"preset": "custom", "bogus": 1},
	}
	for _, b := range bad {
		e.otSettingsPut(alice.AccessToken, id, http.StatusBadRequest, b)
	}
	good := map[string]any{"preset": "custom", "settings": map[string]any{
		"locatorDisplacement": 75, "locatorInterval": 60, "ping": 20, "ignoreInaccurateLocations": 100, "monitoring": 2, "adapt": 10, "downgrade": 30, "moveModeLocatorInterval": 20,
	}}
	e.otSettingsPut(alice.AccessToken, id, http.StatusOK, good)
	st := e.otSettingsGet(alice.AccessToken, id)
	if st.Preset != "custom" || st.Settings["locatorDisplacement"] != 75 || st.Settings["adapt"] != 10 {
		t.Fatalf("custom: %+v", st)
	}
	_, out := e.otPost("alice", ph.Token, e.otLoc())
	c := setConfig(out)
	if c == nil || c["locatorDisplacement"] != float64(75) || c["ignoreInaccurateLocations"] != float64(100) {
		t.Fatalf("custom config: %v", out)
	}
	// A partial custom map fills the rest with the Balanced defaults.
	e.otSettingsPut(alice.AccessToken, id, http.StatusOK, map[string]any{"preset": "custom", "settings": map[string]any{"ping": 45}})
	st = e.otSettingsGet(alice.AccessToken, id)
	if st.Settings["ping"] != 45 || st.Settings["locatorDisplacement"] != 200 {
		t.Fatalf("partial custom: %+v", st)
	}
}

func TestOTSettingsOwnershipAndRevoked(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	ph := e.connectPhone(alice.AccessToken, "android")
	id := ph.DeviceToken.ID
	e.expect(http.StatusNotFound, "GET", "/api/v1/me/device-tokens/"+id+"/settings", bob.AccessToken, nil)
	e.otSettingsPut(bob.AccessToken, id, http.StatusNotFound, map[string]any{"preset": "battery"})
	e.expect(http.StatusNotFound, "GET", "/api/v1/me/device-tokens/nope/settings", alice.AccessToken, nil)
	e.expect(http.StatusUnauthorized, "GET", "/api/v1/me/device-tokens/"+id+"/settings", "", nil)
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me/device-tokens/"+id, alice.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/api/v1/me/device-tokens/"+id+"/settings", alice.AccessToken, nil)
	e.otSettingsPut(alice.AccessToken, id, http.StatusNotFound, map[string]any{"preset": "battery"})
}

func TestOTSettingsReconnectCarriesSettings(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ph := e.connectPhone(alice.AccessToken, "android")
	e.otSettingsPut(alice.AccessToken, ph.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "precise"})
	e.otPost("alice", ph.Token, e.otLoc())
	// Connecting the phone again: the setup payload carries the effective settings and the
	// delivery state restarts.
	ph2 := e.connectPhone(alice.AccessToken, "android")
	if ph2.Config["locatorDisplacement"] != float64(100) || ph2.Config["locatorInterval"] != float64(120) {
		t.Fatalf("setup should carry precise: %v", ph2.Config)
	}
	st := e.otSettingsGet(alice.AccessToken, ph2.DeviceToken.ID)
	if st.Preset != "precise" || st.Status.SentAt != nil || st.Status.State != "active" {
		t.Fatalf("reset expected (setup payload carries the settings): %+v", st)
	}
	_, out := e.otPost("alice", ph2.Token, e.otLoc())
	if setConfig(out) != nil {
		t.Fatalf("setup already carried the settings: %v", out)
	}
}

func TestOTSettingsParseCorruptStored(t *testing.T) {
	if got := parseOTStored("{not json"); got.Preset != "balanced" {
		t.Fatalf("corrupt: %+v", got)
	}
	if got := parseOTStored(`{"preset":"zzz"}`); got.Preset != "balanced" {
		t.Fatalf("unknown preset: %+v", got)
	}
}

// A phone set up before ignoreInaccurateLocations became a default (stored hash ”) receives the
// new default exactly once after the upgrade.
func TestOTSettingsLegacyPhoneGetsNewDefaultOnce(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ph := e.connectPhone(alice.AccessToken, "android")
	if _, err := e.st.DB.Exec(`UPDATE devices SET owntracks_settings_hash = ''`); err != nil {
		t.Fatal(err)
	}
	_, out := e.otPost("alice", ph.Token, e.otLoc())
	if c := setConfig(out); c == nil || c["ignoreInaccurateLocations"] != float64(250) || c["locatorDisplacement"] != float64(200) {
		t.Fatalf("legacy phone should get the new default: %v", out)
	}
	_, out = e.otPost("alice", ph.Token, e.otLoc())
	if setConfig(out) != nil {
		t.Fatalf("sent twice: %v", out)
	}
}

// A phone whose stored hash predates the current payload version (here: payload 1, before the pinned
// switches) receives the full payload exactly once, with the pinned switches and its own preset.
func TestOTSettingsOlderPayloadVersionResentOnce(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ph := e.connectPhone(alice.AccessToken, "android")
	// Setup carries the pinned switches, so a fresh phone gets nothing.
	for _, k := range []string{"extendedData", "autostartOnBoot", "ignoreStaleLocations", "pegLocatorFastestIntervalToInterval"} {
		if _, ok := ph.Config[k]; !ok {
			t.Fatalf("setup payload lacks %s: %v", k, ph.Config)
		}
	}
	_, out := e.otPost("alice", ph.Token, e.otLoc())
	if setConfig(out) != nil {
		t.Fatalf("fresh phone got a config: %v", out)
	}
	// Simulate the hash stored by the previous release (no payload line).
	old := sha256.New()
	eff := otPresetSettings("balanced", nil)
	keys := make([]string, 0, len(eff))
	for k := range eff {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(old, "%s=%d\n", k, eff[k])
	}
	if _, err := e.st.DB.Exec(`UPDATE devices SET owntracks_settings_hash = ?`, hex.EncodeToString(old.Sum(nil))[:16]); err != nil {
		t.Fatal(err)
	}
	_, out = e.otPost("alice", ph.Token, e.otLoc())
	c := setConfig(out)
	if c == nil || c["extendedData"] != true || c["autostartOnBoot"] != true || c["locatorDisplacement"] != float64(200) {
		t.Fatalf("upgraded phone should get the pinned switches once: %v", out)
	}
	_, out = e.otPost("alice", ph.Token, e.otLoc())
	if setConfig(out) != nil {
		t.Fatalf("sent twice: %v", out)
	}
}
