package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/store"
)

// ---------------------------------------------------------------- controller (pure)

const bt0 = int64(1_800_000_000)

func bIn(mode int, acc float64, mut func(*burstIn)) burstIn {
	in := burstIn{now: bt0, recordedAt: bt0, mode: mode, acc: acc, lat: 52.0, lon: 5.0,
		eff: otPresetSettings("balanced", nil)}
	if mut != nil {
		mut(&in)
	}
	return in
}

func goodFix(lat, lon, acc float64) *store.Location {
	return &store.Location{Lat: lat, Lon: lon, AccuracyM: &acc}
}

func i64(v int64) *int64 { return &v }

func isCmd(t *testing.T, cmd map[string]any, monitoring int) {
	t.Helper()
	if cmd == nil {
		t.Fatalf("want setConfiguration monitoring %d, got none", monitoring)
	}
	c := cmd["configuration"].(map[string]any)
	got := -1.0
	switch v := c["monitoring"].(type) { // int from decideBurst, float64 after JSON
	case int:
		got = float64(v)
	case float64:
		got = v
	}
	if cmd["action"] != "setConfiguration" || c["_type"] != "configuration" || got != float64(monitoring) {
		t.Fatalf("cmd: %v", cmd)
	}
}

func TestBurstStartsOnMovementAndEndsOnGPSFix(t *testing.T) {
	// Battery saver: bursts only (no GPS while moving).
	battery := func(f func(*burstIn)) func(*burstIn) {
		return func(in *burstIn) {
			in.eff = otPresetSettings("battery", nil)
			if f != nil {
				f(in)
			}
		}
	}
	st := &store.BurstState{}
	// No GPS fix known: any coarse report is strong evidence.
	out := decideBurst(bIn(1, 65, battery(func(in *burstIn) { in.trigger = "C" })), st)
	isCmd(t, out.cmd, 2)
	if !out.pending || st.StartedAt == nil || st.Reason != "move" || st.Count != 1 {
		t.Fatalf("start: %+v %+v", out, st)
	}
	c := out.cmd["configuration"].(map[string]any)
	if c["locatorInterval"] != burstIntervalSecs || c["locatorDisplacement"] != burstDisplacementM {
		t.Fatalf("burst cadence: %v", c)
	}
	// Move-mode report 8 s later, still Wi-Fi grade: keep waiting, no command.
	out = decideBurst(bIn(2, 65, battery(func(in *burstIn) { in.now, in.recordedAt = bt0+8, bt0+8 })), st)
	if out.cmd != nil || !out.pending {
		t.Fatalf("waiting: %+v", out)
	}
	// GPS fix at 12 s: back to significant with the preset's values, pending points replaced.
	out = decideBurst(bIn(2, 6, battery(func(in *burstIn) { in.now, in.recordedAt = bt0+12, bt0+12 })), st)
	isCmd(t, out.cmd, 1)
	c = out.cmd["configuration"].(map[string]any)
	if c["locatorInterval"] != 900 || c["locatorDisplacement"] != 500 {
		t.Fatalf("end restores preset: %v", c)
	}
	if out.pending || out.resolve != resolveSupersede || st.StartedAt != nil || st.LastResult != "moved" ||
		st.GPSSecs != 12 || st.NextAt != bt0+12+450 || st.Still != 0 || st.SessionSince != nil {
		t.Fatalf("end: %+v %+v", out, st)
	}
}

func TestBurstStillBacksOffAndSnaps(t *testing.T) {
	home := goodFix(52.0, 5.0, 8)
	st := &store.BurstState{}
	at := func(sec int64, mode int, acc float64, mut func(*burstIn)) burstOut {
		return decideBurst(bIn(mode, acc, func(in *burstIn) {
			in.now, in.recordedAt, in.good = bt0+sec, bt0+sec, home
			in.lat, in.lon = 52.0004, 5.0 // ~45 m from home: consistent with a 65 m fix
			if mut != nil {
				mut(in)
			}
		}), st)
	}
	// A follow-region exit with a consistent fix is weak evidence: one burst.
	out := at(0, 1, 65, func(in *burstIn) { in.trigger = "C" })
	isCmd(t, out.cmd, 2)
	// The GPS fix is where the phone was: "still", back-off gap<<1.
	out = at(10, 2, 5, func(in *burstIn) { in.lat, in.lon = 52.00005, 5.0 })
	isCmd(t, out.cmd, 1)
	if st.LastResult != "still" || st.Still != 1 || st.NextAt != bt0+10+300 {
		t.Fatalf("still: %+v", st)
	}
	// Another noisy exit inside the back-off: pinned to the fix, no burst.
	out = at(200, 1, 65, func(in *burstIn) { in.trigger = "C" })
	if out.cmd != nil || !out.snap || out.pending {
		t.Fatalf("snap in back-off: %+v", out)
	}
	// After the back-off a weak exit bursts again, unless Core Motion says stationary.
	out = at(400, 1, 65, func(in *burstIn) { in.trigger = "C"; in.motion = []string{"stationary"} })
	if out.cmd != nil || !out.snap {
		t.Fatalf("stationary motion must not burst: %+v", out)
	}
	out = at(401, 1, 65, func(in *burstIn) { in.trigger = "C" })
	isCmd(t, out.cmd, 2)
	// Walking per Core Motion counts as movement even when the GPS fix is close.
	out = at(410, 2, 5, func(in *burstIn) { in.motion = []string{"walking"} })
	if st.LastResult != "moved" || st.Still != 0 {
		t.Fatalf("walking: %+v %+v", out, st)
	}
}

func TestBurstStrongEvidenceIgnoresBackoffButNotGap(t *testing.T) {
	home := goodFix(52.0, 5.0, 8)
	last := bt0 - 100
	st := &store.BurstState{LastAt: &last, LastResult: "still", Still: 3, NextAt: bt0 + 1000}
	far := func(sec int64) burstOut {
		return decideBurst(bIn(1, 65, func(in *burstIn) {
			in.now, in.recordedAt, in.good = bt0+sec, bt0+sec, home
			in.lat = 52.01 // 1.1 km away: inconsistent with home
		}), st)
	}
	// Within the 150 s gap: hidden, no burst (the next report after the gap brings a fix).
	if out := far(0); out.cmd != nil || !out.hide {
		t.Fatalf("within gap: %+v", out)
	}
	// After the gap the back-off does not hold strong evidence back.
	out := far(60)
	isCmd(t, out.cmd, 2)
}

func TestBurstGivesUpWithoutFixAndReveals(t *testing.T) {
	st := &store.BurstState{}
	decideBurst(bIn(1, 65, nil), st)
	out := decideBurst(bIn(2, 65, func(in *burstIn) { in.now, in.recordedAt = bt0+30, bt0+30 }), st)
	if !out.pending || out.cmd != nil {
		t.Fatalf("30 s: %+v", out)
	}
	out = decideBurst(bIn(2, 70, func(in *burstIn) { in.now, in.recordedAt = bt0+46, bt0+46 }), st)
	isCmd(t, out.cmd, 1)
	if out.pending || out.resolve != resolveReveal || st.LastResult != "no_fix" || st.Still != 1 {
		t.Fatalf("give up: %+v %+v", out, st)
	}
}

func TestBurstResendAndStale(t *testing.T) {
	st := &store.BurstState{}
	decideBurst(bIn(1, 65, nil), st)
	// The phone still reports significant mode 25 s later: resend the Move command.
	out := decideBurst(bIn(1, 65, func(in *burstIn) { in.now, in.recordedAt = bt0+25, bt0+25 }), st)
	isCmd(t, out.cmd, 2)
	if !out.pending {
		t.Fatalf("resend: %+v", out)
	}
	// Never in Move mode for > 150 s: over, pending shown; this report may start a new one.
	out = decideBurst(bIn(1, 65, func(in *burstIn) { in.now, in.recordedAt = bt0+200, bt0+200 }), st)
	if out.resolve != resolveReveal || st.LastResult != "ignored" || st.Ignored != 1 {
		t.Fatalf("stale: %+v %+v", out, st)
	}
}

func TestBurstPausedWhenPhoneIgnoresCommands(t *testing.T) {
	st := &store.BurstState{}
	sec := int64(0)
	post := func(dt int64) burstOut {
		sec += dt
		return decideBurst(bIn(1, 65, func(in *burstIn) {
			in.now, in.recordedAt = bt0+sec, bt0+sec
			in.good = goodFix(52.0, 5.0, 8)
			in.lat = 52.05 // 5.5 km: clearly elsewhere, bursts regardless of back-off
		}), st)
	}
	isCmd(t, post(0).cmd, 2)
	for i := 1; i < burstIgnoredMax; i++ {
		if out := post(200); out.cmd != nil || st.Ignored != i || st.LastResult != "ignored" { // never switched
			t.Fatalf("ignored %d: %+v %+v", i, out, st)
		}
		isCmd(t, post(200).cmd, 2) // after the gap the next report tries again
	}
	out := post(200)
	if out.cmd != nil || out.pending || st.Ignored != burstIgnoredMax || st.NextAt != bt0+sec+burstIgnoredPause {
		t.Fatalf("paused: %+v %+v", out, st)
	}
	if out := post(3600); out.cmd != nil || out.pending {
		t.Fatalf("still paused: %+v", out)
	}
	// A day later it tries again; a Move-mode report resets the count.
	isCmd(t, post(burstIgnoredPause).cmd, 2)
	decideBurst(bIn(2, 6, func(in *burstIn) { in.now, in.recordedAt = bt0+sec+5, bt0+sec+5 }), st)
	if st.Ignored != 0 {
		t.Fatalf("reset: %+v", st)
	}
}

func TestBurstModerateInconsistencyRespectsBackoff(t *testing.T) {
	last := bt0 - 1000
	st := &store.BurstState{LastAt: &last, LastResult: "still", Still: 2, NextAt: bt0 + 500}
	// 250 m off with a 65 m fix: outside the circle, not clearly elsewhere: waits for the back-off.
	in := func(sec int64) burstIn {
		return bIn(1, 65, func(in *burstIn) {
			in.now, in.recordedAt, in.good, in.lat = bt0+sec, bt0+sec, goodFix(52.0, 5.0, 8), 52.00225
		})
	}
	if out := decideBurst(in(0), st); out.cmd != nil || out.snap || out.hide || out.pending {
		t.Fatalf("in back-off: %+v", out)
	}
	isCmd(t, decideBurst(in(600), st).cmd, 2)
}

func TestBurstPingAndReplay(t *testing.T) {
	st := &store.BurstState{}
	// A cached reportLocation fix (10 min old, accurate) does not answer a ping: it starts a burst.
	out := decideBurst(bIn(1, 9, func(in *burstIn) {
		in.trigger, in.recordedAt, in.pingPending = "r", bt0-600, true
		in.good = goodFix(52.0, 5.0, 9)
	}), st)
	isCmd(t, out.cmd, 2)
	if st.Reason != "ping" || !out.pending {
		t.Fatalf("ping burst: %+v %+v", out, st)
	}
	out = decideBurst(bIn(2, 7, func(in *burstIn) { in.now, in.recordedAt, in.pingPending = bt0+9, bt0+9, true }), st)
	if !out.oneShot || out.resolve != resolveSupersede {
		t.Fatalf("ping answered by the burst fix: %+v", out)
	}
	// An offline replay (not "r") says nothing about now.
	st2 := &store.BurstState{}
	if out := decideBurst(bIn(1, 65, func(in *burstIn) { in.recordedAt = bt0 - 900 }), st2); out.cmd != nil || out.pending {
		t.Fatalf("replay: %+v", out)
	}
}

func TestBurstLimits(t *testing.T) {
	far := func(in *burstIn) { in.good = goodFix(52.0, 5.0, 8); in.lat = 52.02 }
	// Battery below downgrade: no movement burst, but a ping still gets one.
	st := &store.BurstState{}
	if out := decideBurst(bIn(1, 65, func(in *burstIn) { far(in); in.batteryLow = true }), st); out.cmd != nil {
		t.Fatalf("battery low: %+v", out)
	}
	out := decideBurst(bIn(1, 65, func(in *burstIn) { far(in); in.batteryLow = true; in.pingPending = true }), st)
	isCmd(t, out.cmd, 2)
	// Daily budget spent: reports are shown as they are (no flags), counters reset the next day.
	st = &store.BurstState{Day: bt0 / 86400, GPSSecs: 1200}
	if out := decideBurst(bIn(1, 65, far), st); out.cmd != nil || out.hide || out.pending || out.snap {
		t.Fatalf("budget: %+v", out)
	}
	out = decideBurst(bIn(1, 65, func(in *burstIn) { far(in); in.now += 86400; in.recordedAt += 86400 }), st)
	isCmd(t, out.cmd, 2)
	if st.GPSSecs != 0 || st.Count != 1 {
		t.Fatalf("new day: %+v", st)
	}
	if burstBudget(otPresetSettings("precise", nil)) != 2400 || burstBudget(otPresetSettings("battery", nil)) != 600 ||
		burstGap(otPresetSettings("precise", nil)) != 60 || burstGap(otPresetSettings("battery", nil)) != 450 {
		t.Fatal("preset limits")
	}
	if burstBackoff(150, 10) != burstBackoffMaxSecs {
		t.Fatal("back-off cap")
	}
}

func TestBurstMoveModeWithoutBurstAndWifi(t *testing.T) {
	// Move mode the server did not ask for (on-phone adapt flipped back, or set by hand): ended on the fix.
	st := &store.BurstState{}
	out := decideBurst(bIn(2, 5, nil), st)
	isCmd(t, out.cmd, 2) // moving (no earlier fix): GPS while moving
	if st.Count != 1 || st.LastResult != "moved" || st.SessionSince == nil {
		t.Fatalf("unrequested move: %+v", st)
	}
	// On the place's Wi-Fi during a burst: located, ends it.
	st = &store.BurstState{}
	decideBurst(bIn(1, 65, nil), st)
	out = decideBurst(bIn(1, 100, func(in *burstIn) { in.now, in.recordedAt, in.anchored = bt0+5, bt0+5, true }), st)
	isCmd(t, out.cmd, 1)
	// Wi-Fi-pinned reports never start one.
	st = &store.BurstState{}
	if out := decideBurst(bIn(1, 100, func(in *burstIn) { in.anchored = true }), st); out.cmd != nil || out.pending {
		t.Fatalf("anchored: %+v", out)
	}
}

// ---------------------------------------------------------------- through POST /owntracks

func lastCmd(out []map[string]any) map[string]any {
	var c map[string]any
	for _, m := range out {
		if m["_type"] == "cmd" && m["action"] == "setConfiguration" {
			c = m
		}
	}
	return c
}

func (c *coarseEnv) bobNow(lat, lon, acc float64, extra map[string]any) []map[string]any {
	c.t.Helper()
	msg := map[string]any{"_type": "location", "lat": lat, "lon": lon, "acc": acc, "batt": 80, "bs": 1,
		"tst": c.now.Unix(), "m": 1}
	for k, v := range extra {
		msg[k] = v
	}
	st, out := c.otPost("bob", c.bp.Token, msg)
	if st != http.StatusOK {
		c.t.Fatalf("post: %d", st)
	}
	return out
}

func TestBurstEndToEnd(t *testing.T) {
	c := newCoarseEnv(t, "ios")
	// The iPhone's setup carries the on-phone safety net (adapt); Android's does not.
	if c.bp.Config["adapt"] != float64(burstAdaptMin) || c.ap.Config["adapt"] != float64(0) {
		t.Fatalf("adapt: ios %v android %v", c.bp.Config["adapt"], c.ap.Config["adapt"])
	}
	// No GPS fix known yet: a cell-tower report starts a burst (last in the response).
	out := c.bobNow(52.10, 5.10, 65, map[string]any{"t": "C"})
	isCmd(t, lastCmd(out), 2)
	if n := c.count("coarse = 2"); n != 1 {
		t.Fatalf("pending: %d", n)
	}
	if loc := c.summary()["last_location"]; loc != nil {
		t.Fatalf("pending point shown: %v", loc)
	}
	// Move-mode GPS fix: back to significant, the coarse report is replaced for good.
	c.now = c.now.Add(10 * time.Second)
	out = c.bobNow(52.1003, 5.1002, 6, map[string]any{"m": 2, "t": "t", "vel": 5})
	cmd := lastCmd(out)
	isCmd(t, cmd, 2) // moving slowly: GPS stays on, reporting every 50 m and once a minute
	if cf := cmd["configuration"].(map[string]any); cf["locatorDisplacement"] != float64(50) || cf["locatorInterval"] != float64(60) {
		t.Fatalf("session cadence: %v", cf)
	}
	if c.count("coarse = 2") != 0 || c.count("coarse = 1") != 1 || c.count("coarse = 0") != 1 {
		t.Fatal("pending not replaced")
	}
	loc := c.summary()["last_location"].(map[string]any)
	if loc["accuracy_m"] != float64(6) {
		t.Fatalf("shown: %v", loc)
	}
	// Driving on: every report is shown; the first fast one switches to the preset's 200 m, then no
	// commands; a poor fix is hidden.
	lat := 52.1003
	for i := 0; i < 5; i++ {
		c.now = c.now.Add(10 * time.Second)
		lat += 0.002 // ~220 m
		out := c.bobNow(lat, 5.1002, 5, map[string]any{"m": 2, "vel": 80})
		if i == 0 {
			cmd := lastCmd(out)
			isCmd(t, cmd, 2)
			if cf := cmd["configuration"].(map[string]any); cf["locatorDisplacement"] != float64(200) {
				t.Fatalf("fast cadence: %v", cf)
			}
		} else if lastCmd(out) != nil {
			t.Fatalf("session report answered with a command: %v", out)
		}
	}
	c.now = c.now.Add(10 * time.Second)
	c.bobNow(lat+0.01, 5.1002, 120, map[string]any{"m": 2})
	if c.count("coarse = 0") != 6 || c.count("coarse = 1") != 2 {
		t.Fatalf("session rows: shown %d hidden %d", c.count("coarse = 0"), c.count("coarse = 1"))
	}
	var phones []map[string]any
	phones = decode[[]map[string]any](t, c.expect(http.StatusOK, "GET", "/api/v1/me/device-tokens", c.bob.AccessToken, nil))
	gps := phones[0]["gps_bursts"].(map[string]any)
	if gps["in_session"] != true || gps["moving_enabled"] != true {
		t.Fatalf("diagnostic during the trip: %v", gps)
	}
	// Parked: reports once a minute at the same spot; after 2 min without movement GPS goes off.
	c.now = c.now.Add(time.Minute)
	if out := c.bobNow(lat, 5.1002, 5, map[string]any{"m": 2, "t": "t"}); lastCmd(out) != nil {
		t.Fatalf("ended too early: %v", out)
	}
	c.now = c.now.Add(time.Minute)
	isCmd(t, lastCmd(c.bobNow(lat, 5.1002, 5, map[string]any{"m": 2, "t": "t"})), 1)
	// Settings → Phones shows the controller state.
	phones = decode[[]map[string]any](t, c.expect(http.StatusOK, "GET", "/api/v1/me/device-tokens", c.bob.AccessToken, nil))
	gps = phones[0]["gps_bursts"].(map[string]any)
	if gps["today"] != float64(1) || gps["gps_secs_today"] != float64(10) || gps["last_result"] != "moved" ||
		gps["budget_secs"] != float64(1200) || gps["mode"] != float64(2) || gps["in_session"] != false ||
		gps["trips_today"] != float64(1) || gps["moving_secs_today"] != float64(180) || gps["moving_budget_secs"] != float64(sessionBudgetSecs) {
		t.Fatalf("diagnostic: %v", gps)
	}
}

func TestBurstPendingRevealedWhenPhoneGoesQuiet(t *testing.T) {
	c := newCoarseEnv(t, "ios")
	c.bobNow(52.10, 5.10, 65, nil)
	if c.count("coarse = 2") != 1 {
		t.Fatal("not pending")
	}
	c.now = c.now.Add(time.Minute)
	c.api.sweepPending(t.Context())
	if c.count("coarse = 2") != 1 {
		t.Fatal("revealed too early")
	}
	c.now = c.now.Add(2 * time.Minute)
	c.api.sweepPending(t.Context())
	if c.count("coarse = 0") != 1 || c.summary()["last_location"] == nil {
		t.Fatal("not revealed after the phone went quiet")
	}
}

func TestBurstPausedEndsMoveAndAndroidUntouched(t *testing.T) {
	c := newCoarseEnv(t, "ios")
	c.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", c.bob.AccessToken, map[string]any{"paused": true})
	out := c.bobNow(52.10, 5.10, 6, map[string]any{"m": 2})
	isCmd(t, lastCmd(out), 1)
	if c.count("1 = 1") != 0 {
		t.Fatal("paused point stored")
	}
	// Android: no bursts, whatever it reports.
	a := newCoarseEnv(t, "android")
	out = a.bobNow(52.10, 5.10, 65, map[string]any{"t": "C"})
	for _, m := range out {
		if m["_type"] == "cmd" && m["action"] == "setConfiguration" && m["configuration"].(map[string]any)["ping"] == nil {
			t.Fatalf("android burst: %v", m)
		}
	}
}

func TestBurstPingFulfilledByGPSFix(t *testing.T) {
	c := newCoarseEnv(t, "ios")
	c.bobNow(52.10, 5.10, 6, map[string]any{"m": 1}) // a GPS-grade point, so the ping is not "fresh"
	c.now = c.now.Add(5 * time.Minute)
	c.expect(http.StatusAccepted, "POST", "/api/v1/members/"+c.bob.User.ID+"/ping", c.alice.AccessToken, nil)
	// reportLocation publishes the cached fix (5 min old): no answer yet, a ping burst starts.
	out := c.bobNow(52.10, 5.10, 6, map[string]any{"t": "r", "tst": c.now.Unix() - 300})
	isCmd(t, lastCmd(out), 2)
	if c.count("source = 'one_shot' AND coarse = 0") != 0 {
		t.Fatal("cached fix answered the ping")
	}
	c.now = c.now.Add(8 * time.Second)
	out = c.bobNow(52.1001, 5.10, 5, map[string]any{"m": 2, "t": "t"})
	isCmd(t, lastCmd(out), 1)
	if c.count("source = 'one_shot' AND coarse = 0") != 1 {
		t.Fatal("burst fix did not answer the ping")
	}
	for _, m := range out {
		if m["_type"] == "cmd" && m["action"] == "reportLocation" {
			t.Fatalf("ping still pending: %v", out)
		}
	}
}

func TestSessionStopsAndLimits(t *testing.T) {
	sess := func() *store.BurstState {
		since := bt0
		return &store.BurstState{Day: bt0 / 86400, SessionSince: &since, SessLat: 52.0, SessLon: 5.0, SessAcc: 5, SessMovingAt: bt0, SessLastAt: bt0, SessDisp: 50}
	}
	at := func(st *store.BurstState, sec int64, mode int, acc, lat float64, mut func(*burstIn)) burstOut {
		return decideBurst(bIn(mode, acc, func(in *burstIn) {
			in.now, in.recordedAt, in.lat = bt0+sec, bt0+sec, lat
			if mut != nil {
				mut(in)
			}
		}), st)
	}
	// Moving keeps it going; standing still 120 s ends it and counts the time.
	st := sess()
	if out := at(st, 60, 2, 5, 52.01, nil); out.cmd != nil || st.SessMovingAt != bt0+60 {
		t.Fatalf("moving: %+v %+v", out, st)
	}
	if out := at(st, 120, 2, 5, 52.0101, nil); out.cmd != nil {
		t.Fatalf("still 60 s: %+v", out)
	}
	out := at(st, 180, 2, 5, 52.0102, nil)
	isCmd(t, out.cmd, 1)
	if st.SessionSince != nil || st.SessSecs != 180 || st.NextAt != bt0+180+150 {
		t.Fatalf("stopped: %+v", st)
	}
	// Core Motion stationary: 60 s is enough.
	st = sess()
	isCmd(t, at(st, 60, 2, 5, 52.0, func(in *burstIn) { in.motion = []string{"stationary"} }).cmd, 1)
	// The phone left Move mode by itself: over, the report is handled normally.
	st = sess()
	at(st, 30, 1, 65, 52.0, func(in *burstIn) { in.good = goodFix(52.0, 5.0, 5) })
	if st.SessionSince != nil || st.SessSecs != 0 {
		t.Fatalf("left: %+v", st)
	}
	// Low battery or the daily cap end it.
	st = sess()
	isCmd(t, at(st, 10, 2, 5, 52.01, func(in *burstIn) { in.batteryLow = true }).cmd, 1)
	st = sess()
	st.SessSecs = sessionBudgetSecs - 5
	isCmd(t, at(st, 10, 2, 5, 52.01, nil).cmd, 1)
	// Arrived on the place's Wi-Fi: ends a minute after the last movement.
	st = sess()
	if out := at(st, 30, 2, 100, 52.0, func(in *burstIn) { in.anchored = true }); out.cmd != nil || out.hide {
		t.Fatalf("anchored early: %+v", out)
	}
	isCmd(t, at(st, 61, 2, 100, 52.0, func(in *burstIn) { in.anchored = true }).cmd, 1)
	// A poor fix in a session is hidden; a ping is answered by a GPS fix.
	st = sess()
	if out := at(st, 10, 2, 120, 52.0, nil); !out.hide {
		t.Fatalf("poor fix: %+v", out)
	}
	if out := at(st, 20, 2, 5, 52.0, func(in *burstIn) { in.pingPending = true }); !out.oneShot {
		t.Fatalf("ping: %+v", out)
	}
}

// Hours without a report in the middle of a session (connection lost) do not count as GPS time.
func TestSessionGapKeepsAllowance(t *testing.T) {
	since := bt0
	st := &store.BurstState{Day: bt0 / 86400, SessionSince: &since, SessLat: 52.0, SessLon: 5.0, SessAcc: 5, SessMovingAt: bt0, SessLastAt: bt0 + 60, SessDisp: 50}
	late := bt0 + 6*3600
	if late/86400 != bt0/86400 {
		t.Fatal("pick a start earlier in the day")
	}
	out := decideBurst(bIn(2, 5, func(in *burstIn) {
		in.now, in.recordedAt, in.lat, in.speed, in.good = late, late, 52.02, spd(5), goodFix(52.0, 5.0, 5)
	}), st)
	isCmd(t, out.cmd, 2)
	if st.SessSecs != 60 || st.SessionSince == nil || *st.SessionSince != late {
		t.Fatalf("counted %d s, session %v", st.SessSecs, st.SessionSince)
	}
}

func TestBurstNeverHidesLateAccurateFixes(t *testing.T) {
	c := newCoarseEnv(t, "ios")
	// Queued Move-mode reports uploaded 5 min late (not fresh enough to end a burst) stay visible.
	for i := 0; i < 3; i++ {
		c.bobNow(52.10+float64(i)*0.001, 5.10, 5, map[string]any{"m": 2, "vel": 7, "tst": c.now.Unix() - 290 + int64(i)})
	}
	c.now = c.now.Add(10 * time.Second)
	c.bobNow(52.104, 5.10, 6, map[string]any{"m": 2})
	if c.count("coarse != 0") != 0 || c.count("coarse = 0") != 4 {
		t.Fatalf("hidden accurate fixes: %d", c.count("coarse != 0"))
	}
}

func TestSessionDistanceFollowsSpeed(t *testing.T) {
	v := func(mps float64) *float64 { return &mps }
	bal, pre := otPresetSettings("balanced", nil), otPresetSettings("precise", nil)
	cases := []struct {
		eff   map[string]int
		cur   int
		speed *float64
		want  int
	}{
		{bal, 0, v(4.5), 50}, // cycling: 50 m
		{bal, 0, nil, 50},    // unknown speed at the start: slow
		{bal, 0, v(12), 200}, // driving: the preset's distance
		{bal, 50, v(8), 50},  // between the thresholds: unchanged
		{bal, 200, v(8), 200},
		{bal, 200, v(6.9), 50}, // slowed down
		{bal, 200, nil, 200},   // unknown speed keeps the choice
		{pre, 50, v(20), 100},  // Precise: 50 m / 100 m
		{map[string]int{"locatorDisplacement": 30}, 0, v(20), 30}, // custom below 50 m: never longer
	}
	for i, c := range cases {
		if got := sessionDisp(c.eff, c.cur, c.speed); got != c.want {
			t.Errorf("case %d: got %d want %d", i, got, c.want)
		}
	}
	// In a session the command is sent only when the band changes, and the state is reset at the end.
	since := bt0
	st := &store.BurstState{Day: bt0 / 86400, SessionSince: &since, SessLat: 52.0, SessLon: 5.0, SessAcc: 5,
		SessMovingAt: bt0, SessLastAt: bt0, SessDisp: 50}
	rep := func(sec int64, lat, mps float64) burstOut {
		return decideBurst(bIn(2, 5, func(in *burstIn) {
			in.now, in.recordedAt, in.lat, in.speed = bt0+sec, bt0+sec, lat, v(mps)
		}), st)
	}
	if out := rep(10, 52.001, 4); out.cmd != nil {
		t.Fatalf("same band: %v", out.cmd)
	}
	out := rep(20, 52.003, 15)
	isCmd(t, out.cmd, 2)
	if out.cmd["configuration"].(map[string]any)["locatorDisplacement"] != 200 || st.SessDisp != 200 {
		t.Fatalf("fast: %v %d", out.cmd, st.SessDisp)
	}
	if out := rep(30, 52.006, 15); out.cmd != nil {
		t.Fatalf("still fast: %v", out.cmd)
	}
	isCmd(t, rep(300, 52.006, 0).cmd, 1)
	if st.SessDisp != 0 {
		t.Fatalf("reset: %d", st.SessDisp)
	}
}

func TestSessionStartsFromAccurateSignificantFix(t *testing.T) {
	v := func(mps float64) *float64 { return &mps }
	at := func(st *store.BurstState, mut func(*burstIn)) burstOut {
		return decideBurst(bIn(1, 4, func(in *burstIn) {
			in.good = goodFix(52.0, 5.0, 5)
			in.lat = 52.003 // ~330 m from the last GPS fix
			if mut != nil {
				mut(in)
			}
		}), st)
	}
	// Accurate and moving in significant mode: GPS while moving starts at once, 50 m while slow.
	st := &store.BurstState{Day: bt0 / 86400}
	out := at(st, func(in *burstIn) { in.speed = v(8) })
	isCmd(t, out.cmd, 2)
	if out.cmd["configuration"].(map[string]any)["locatorDisplacement"] != 50 || st.SessionSince == nil || st.StartedAt != nil || out.pending || out.hide {
		t.Fatalf("start: %+v %+v", out, st)
	}
	// Accurate but where the last fix was, no speed: nothing to do.
	st = &store.BurstState{Day: bt0 / 86400}
	if out := at(st, func(in *burstIn) { in.lat = 52.0001 }); out.cmd != nil || st.SessionSince != nil {
		t.Fatalf("still: %+v", out)
	}
	// Not for Battery saver, on a place's Wi-Fi, on low battery or with the daily cap spent.
	for name, mut := range map[string]func(*burstIn){
		"battery saver": func(in *burstIn) { in.speed = v(8); in.eff = otPresetSettings("battery", nil) },
		"anchored":      func(in *burstIn) { in.speed = v(8); in.anchored = true },
		"low battery":   func(in *burstIn) { in.speed = v(8); in.batteryLow = true },
	} {
		st = &store.BurstState{Day: bt0 / 86400}
		if out := at(st, mut); out.cmd != nil || st.SessionSince != nil {
			t.Fatalf("%s: %+v", name, out)
		}
	}
	st = &store.BurstState{Day: bt0 / 86400, SessSecs: sessionBudgetSecs}
	if out := at(st, func(in *burstIn) { in.speed = v(8) }); out.cmd != nil {
		t.Fatalf("cap: %+v", out)
	}
}
