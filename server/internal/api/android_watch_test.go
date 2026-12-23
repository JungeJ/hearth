package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/store"
)

// intervals lists the locatorInterval values in a response's setConfiguration commands, in order.
func intervals(out []map[string]any) []float64 {
	var v []float64
	for _, m := range out {
		if c, ok := m["configuration"].(map[string]any); ok {
			if iv, ok := c["locatorInterval"].(float64); ok {
				v = append(v, iv)
			}
		}
	}
	return v
}

func lastIv(out []map[string]any) float64 {
	if v := intervals(out); len(v) > 0 {
		return v[len(v)-1]
	}
	return 0
}

// The motion feature must be a string (OwnTracks ignores JSON arrays here), only for Android and
// only with settings that record trips.
func TestMotionFeaturePayload(t *testing.T) {
	for _, tc := range []struct {
		preset, platform string
		want             any
	}{
		{"balanced", otAndroidPlatform, otMotionFeature}, {"precise", otAndroidPlatform, otMotionFeature},
		{"battery", otAndroidPlatform, ""}, {"live", otAndroidPlatform, ""}, {"balanced", otIOSPlatform, nil},
	} {
		if got := otConfiguration(otPresetSettings(tc.preset, nil), tc.platform)["experimentalFeatures"]; got != tc.want {
			t.Errorf("%s/%s: %#v, want %#v", tc.preset, tc.platform, got, tc.want)
		}
	}
}

// Parked somewhere without known Wi-Fi: the motion report starts a chain at once, although its fix
// is near the last one and has no speed. The same fix without the motion trigger does not.
func TestMotionReportStartsChain(t *testing.T) {
	at := func(motion bool) *store.BurstState {
		st := &store.BurstState{}
		decideAndroid(cIn(0, 10, 52.0, func(in *chainIn) { in.good, in.motion, in.eff = goodFix(52.0, 5.0, 5), motion, otDefaults }), st)
		return st
	}
	if at(true).SessionSince == nil {
		t.Error("motion report started no chain")
	}
	if at(false).SessionSince != nil {
		t.Error("a plain report nearby started a chain")
	}
	for name, mut := range map[string]func(*chainIn){
		"on the place's Wi-Fi": func(in *chainIn) { in.anchored = true },
		"battery low":          func(in *chainIn) { in.batteryLow = true },
		"queued":               func(in *chainIn) { in.recordedAt -= 300 },
		"paused":               func(in *chainIn) { in.chainOK = false },
	} {
		st := &store.BurstState{}
		decideAndroid(cIn(0, 10, 52.0, func(in *chainIn) {
			in.good, in.motion, in.eff = goodFix(52.0, 5.0, 5), true, otDefaults
			mut(in)
		}), st)
		if st.SessionSince != nil {
			t.Errorf("%s: chain started", name)
		}
	}
	// Walking about in a shop: false starts back off, but a real departure still gets through.
	st := &store.BurstState{NextAt: bt0 + 3600, Still: 6}
	in := func(lat float64, v *float64) chainIn {
		return cIn(0, 10, lat, func(in *chainIn) { in.good, in.motion, in.eff, in.speed = goodFix(52.0, 5.0, 5), true, otDefaults, v })
	}
	if decideAndroid(in(52.0, nil), st); st.SessionSince != nil {
		t.Error("back-off ignored")
	}
	if decideAndroid(in(52.003, nil), st); st.SessionSince == nil {
		t.Error("a fix 330 m away did not break the back-off")
	}
}

// A carried phone gets the short interval; one lying still goes back to the normal one, which is
// sent twice (a lost answer must not leave it checking every minute), and then nothing more.
func TestWatchIntervalOnlyWhileCarried(t *testing.T) {
	c := newCoarseEnv(t, "android")
	still := map[string]any{"vel": 0, "m": 1, "t": "p"}
	motion := map[string]any{"vel": 0, "m": 1, "t": "m"}
	c.bobNow(52.10, 5.10, 5, still) // takes the initial settings delivery
	c.now = c.now.Add(15 * time.Minute)
	if v := intervals(c.bobNow(52.10, 5.10, 5, still)); len(v) != 0 {
		t.Fatalf("a still phone was sent %v", v)
	}
	c.now = c.now.Add(time.Minute)
	if v := lastIv(c.bobNow(52.10, 5.10, 5, motion)); v != watchIntervalSecs {
		t.Fatalf("carried: interval %v", v)
	}
	// Goes nowhere: the chain stops, the phone lies still.
	var sent []float64
	for i := 0; i < 8; i++ {
		c.now = c.now.Add(15 * time.Minute)
		sent = append(sent, intervals(c.bobNow(52.10, 5.10, 5, still))...)
	}
	if len(sent) != watchResets || sent[0] != 300 || sent[1] != 300 {
		t.Fatalf("still again: sent %v, want 300 twice", sent)
	}
}

// A full settings delivery carries the normal interval: a carried phone gets the short one after it.
func TestWatchSurvivesSettingsDelivery(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	c.now = c.now.Add(time.Minute)
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1, "t": "m"})
	c.otSettingsPut(c.bob.AccessToken, c.bp.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "precise"})
	c.now = c.now.Add(time.Minute)
	if v := intervals(c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})); len(v) != 2 || v[0] != 120 || v[1] != watchIntervalSecs {
		t.Fatalf("intervals %v", v)
	}
	// Battery saver ends it: its own long interval stands.
	c.otSettingsPut(c.bob.AccessToken, c.bp.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "battery"})
	c.now = c.now.Add(time.Minute)
	if v := lastIv(c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1, "t": "m"})); v != 900 {
		t.Fatalf("battery saver: interval %v", v)
	}
}

// Extra reports during a chain do not start a second loop of GPS fixes, but restart a broken one.
func TestChainKeepsOneFixLoop(t *testing.T) {
	st := &store.BurstState{}
	step := func(sec int64, extra bool) bool {
		return decideAndroid(cIn(sec, 10, 52.0, func(in *chainIn) {
			in.good, in.motion, in.extra, in.answer, in.eff = goodFix(52.0, 5.0, 5), extra, extra, !extra, otDefaults
		}), st).ask
	}
	if !step(0, true) {
		t.Fatal("no chain")
	}
	if step(5, true) {
		t.Error("second loop started")
	}
	if !step(9, false) {
		t.Error("the chain's own answer must continue it")
	}
	if step(12, true) {
		t.Error("second loop started after an answer")
	}
	if !step(40, true) {
		t.Error("a chain whose answer never came was not restarted")
	}
}

// Parked for hours, then off by car: the trip is followed from the first motion report and Move mode
// starts within a few hundred metres.
func TestDepartureAfterLongStop(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	for i := 0; i < 16; i++ {
		c.now = c.now.Add(15 * time.Minute)
		c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1, "t": "p"})
	}
	c.now = c.now.Add(5 * time.Minute)
	if out := c.bobNow(52.10, 5.10, 8, map[string]any{"vel": 0, "m": 1, "t": "m"}); hasRL(out) != 1 { // walking to the car
		t.Fatalf("no chain on the motion report: %v", out)
	}
	lat := 52.10
	for i := 0; i < 20; i++ {
		c.now = c.now.Add(9 * time.Second)
		lat += 0.001 // ~110 m per 9 s
		if m := rvCfgModes(c.bobNow(lat, 5.10, 8, map[string]any{"vel": 45, "m": 1, "t": "r"})); len(m) > 0 && m[len(m)-1] == float64(2) {
			if d := (lat - 52.10) * 111000; d > 500 {
				t.Fatalf("Move mode only after %.0f m", d)
			}
			return
		}
	}
	t.Fatal("Move mode never started")
}
