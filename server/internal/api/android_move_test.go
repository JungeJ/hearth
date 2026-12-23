package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/store"
)

func mode(m int) *int { return &m }

func cfgOf(cmd map[string]any) map[string]any {
	if cmd == nil {
		return nil
	}
	c, _ := cmd["configuration"].(map[string]any)
	return c
}

// startMove starts a chain and drives (GPS with speed, Significant mode) until Move mode is
// requested; returns the second of that request.
func startMove(t *testing.T, st *store.BurstState, lat *float64) int64 {
	t.Helper()
	decideAndroid(cIn(0, 80, *lat, func(in *chainIn) { in.mode = mode(1); in.eff = otDefaults }), st)
	for sec := int64(9); sec < 200; sec += 9 {
		*lat += 0.0003
		out := decideAndroid(cIn(sec, 6, *lat, func(in *chainIn) { in.speed = spd(6); in.mode = mode(1); in.eff = otDefaults }), st)
		if out.cmd != nil {
			return sec
		}
	}
	t.Fatalf("no Move mode request: %+v", st)
	return 0
}

// drive runs a confirmed trip: a chain start, then GPS fixes with speed every step seconds going
// north ~33 m per fix, the phone reporting monitoring mode m. Returns the last verdict.
func drive(t *testing.T, st *store.BurstState, from, n, step int64, m int, lat *float64) chainOut {
	t.Helper()
	var out chainOut
	for i := int64(0); i < n; i++ {
		sec := from + i*step
		*lat += 0.0003
		out = decideAndroid(cIn(sec, 6, *lat, func(in *chainIn) {
			in.speed = spd(6)
			in.mode = mode(m)
			in.eff = otDefaults
		}), st)
	}
	return out
}

func TestMovePhaseStartsConfirmsAndEnds(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	// Chain start (no GPS fix known yet), significant mode.
	if out := decideAndroid(cIn(0, 80, lat, func(in *chainIn) { in.mode = mode(1); in.eff = otDefaults }), st); !out.ask || out.cmd != nil {
		t.Fatalf("chain start: %+v", out)
	}
	// Driving: until 150 m from the start nothing changes; then Move mode is requested, the chain
	// keeps asking for fixes until the phone confirms.
	var start chainOut
	for i := int64(1); i <= 10 && start.cmd == nil; i++ {
		lat += 0.0003
		start = decideAndroid(cIn(9*i, 6, lat, func(in *chainIn) { in.speed = spd(6); in.mode = mode(1); in.eff = otDefaults }), st)
	}
	if c := cfgOf(start.cmd); c == nil || c["monitoring"] != 2 || c["moveModeLocatorInterval"] != moveFastSecs || !start.ask {
		t.Fatalf("move start: %+v", start)
	}
	if st.MoveSince == nil || st.MoveOK || st.SessFar < chainTripM {
		t.Fatalf("state after start: %+v", st)
	}
	t0 := *st.MoveSince - bt0
	// The phone's own posts (m = 2) confirm it: no more reportLocation, no command.
	out := drive(t, st, t0+3, 20, 3, 2, &lat)
	if out.ask || out.cmd != nil || !st.MoveOK || out.moveIv != moveFastSecs {
		t.Fatalf("in move phase: %+v / %+v", out, st)
	}
	// Stopping: after 2 min without movement Significant mode is sent; away from places the chain
	// lingers (reportLocation again, slow hold decided by the caller).
	end := bt0 + t0 + 3 + 19*3
	var stop chainOut
	for sec := end + 3; stop.cmd == nil && sec < end+200; sec += 3 {
		stop = decideAndroid(cIn(sec-bt0, 5, lat, func(in *chainIn) { in.speed = spd(0); in.mode = mode(2); in.eff = otDefaults }), st)
	}
	if c := cfgOf(stop.cmd); c == nil || c["monitoring"] != 1 || c["moveModeLocatorInterval"] != otDefaults["moveModeLocatorInterval"] || !stop.ask {
		t.Fatalf("move end: %+v", stop)
	}
	if st.MoveSince != nil || st.MoveRevertAt == nil || st.SessionSince == nil {
		t.Fatalf("state after end: %+v", st)
	}
	// The answer got lost: newer posts still show m = 2. Significant mode is sent again with each.
	at := *st.MoveRevertAt - bt0
	if out := decideAndroid(cIn(at+3, 5, lat, func(in *chainIn) { in.mode = mode(2); in.eff = otDefaults }), st); cfgOf(out.cmd)["monitoring"] != 1 {
		t.Fatalf("revert not resent: %+v", out)
	}
	// A queued post (recorded before the command) changes nothing.
	if out := decideAndroid(cIn(at+5, 5, lat, func(in *chainIn) { in.recordedAt = bt0 + at - 400; in.mode = mode(1); in.eff = otDefaults }), st); out.cmd != nil || st.MoveRevertAt == nil {
		t.Fatalf("stale post confirmed the revert: %+v / %+v", out, st)
	}
	// Confirmed (m = 1 in a newer post): nothing more to send.
	decideAndroid(cIn(at+10, 5, lat, func(in *chainIn) { in.mode = mode(1); in.eff = otDefaults }), st)
	if st.MoveRevertAt != nil {
		t.Fatalf("revert not confirmed: %+v", st)
	}
	if out := decideAndroid(cIn(at+20, 5, lat, func(in *chainIn) { in.mode = mode(1); in.eff = otDefaults }), st); out.cmd != nil {
		t.Fatalf("command after confirmation: %+v", out)
	}
	// Driving off again within the linger: Move mode again (not before moveRestartSecs).
	var again chainOut
	var ag int64
	for i := int64(1); i <= 15 && again.cmd == nil; i++ {
		lat += 0.0005
		ag = at + 20 + 9*i
		again = decideAndroid(cIn(ag, 6, lat, func(in *chainIn) { in.speed = spd(7); in.mode = mode(1); in.eff = otDefaults }), st)
	}
	if ag-at < moveRestartSecs {
		t.Fatalf("Move mode restarted %d s after it ended", ag-at)
	}
	if cfgOf(again.cmd)["monitoring"] != 2 {
		t.Fatalf("no move phase after the stop: %+v", again)
	}
}

// The phone never switches (remote configuration off): the start is repeated with each answer; after
// 30 s the trip stays a chain, Significant mode is sent for safety and Move mode is not tried again in
// this trip.
func TestMovePhaseNotConfirmedFallsBackToChain(t *testing.T) {
	for _, m := range []*int{mode(1)} {
		st := &store.BurstState{}
		lat := 52.0
		decideAndroid(cIn(0, 80, lat, func(in *chainIn) { in.eff = otDefaults }), st)
		var out chainOut
		var sec int64
		for sec = 9; sec < 400; sec += 9 {
			lat += 0.0003
			out = decideAndroid(cIn(sec, 6, lat, func(in *chainIn) { in.speed = spd(6); in.mode = m; in.eff = otDefaults }), st)
			if !out.ask {
				t.Fatalf("chain stopped at %d (m %v): %+v", sec, m, out)
			}
			if st.MoveIv < 0 {
				break
			}
		}
		if st.MoveIv != -1 || st.MoveSince != nil || cfgOf(out.cmd)["monitoring"] != 1 {
			t.Fatalf("no fall-back (m %v): %+v / %+v", m, out, st)
		}
		for i := 0; i < 10; i++ {
			sec += 9
			lat += 0.0003
			out = decideAndroid(cIn(sec, 6, lat, func(in *chainIn) { in.speed = spd(6); in.mode = m; in.eff = otDefaults }), st)
			if out.cmd != nil || !out.ask {
				t.Fatalf("retried Move mode in the same trip (m %v): %+v", m, out)
			}
		}
	}
}

// Lost connection in Move mode: the first post that gets through (a queued replay) ends the trip and
// switches the phone back.
func TestMovePhaseLostConnection(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	t0 := startMove(t, st, &lat)
	out := drive(t, st, t0+3, 5, 3, 2, &lat)
	if !st.MoveOK || out.ask {
		t.Fatalf("not in move phase: %+v", st)
	}
	last := t0 + 3 + 4*3
	// 10 minutes later a replayed point (recorded just after the last one) arrives.
	replay := cIn(last+600, 6, lat, func(in *chainIn) {
		in.recordedAt = bt0 + last + 3
		in.speed = spd(6)
		in.mode = mode(2)
		in.eff = otDefaults
	})
	out = decideAndroid(replay, st)
	// Significant mode plus one fix that confirms it.
	if cfgOf(out.cmd)["monitoring"] != 1 || !out.ask || st.SessionSince != nil || st.MoveSince != nil {
		t.Fatalf("lost trip not ended: %+v / %+v", out, st)
	}
	// A short gap with a replay (less than chainLostSecs) changes nothing.
	st2 := &store.BurstState{}
	lat = 52.0
	t0 = startMove(t, st2, &lat)
	drive(t, st2, t0+3, 5, 3, 2, &lat)
	last = t0 + 3 + 4*3
	out = decideAndroid(cIn(last+60, 6, lat, func(in *chainIn) {
		in.recordedAt = bt0 + last
		in.mode = mode(2)
		in.eff = otDefaults
	}), st2)
	if out.cmd != nil || out.ask || st2.MoveSince == nil {
		t.Fatalf("replay within the trip disturbed it: %+v / %+v", out, st2)
	}
}

// The member (or a settings delivery) takes the phone out of Move mode: Hearth does not fight it.
func TestMovePhaseRespectsPhoneLeavingMove(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	t0 := startMove(t, st, &lat)
	drive(t, st, t0+3, 5, 3, 2, &lat)
	out := drive(t, st, t0+18, 1, 3, 1, &lat)
	if out.cmd != nil || !out.ask || st.MoveSince != nil || st.MoveIv != -1 {
		t.Fatalf("fought the phone: %+v / %+v", out, st)
	}
	out = drive(t, st, t0+30, 5, 9, 1, &lat)
	if out.cmd != nil || !out.ask {
		t.Fatalf("Move mode retried: %+v", out)
	}
}

// Battery saver level, Wi-Fi anchoring at a place and the slow (walking) interval.
func TestMovePhaseLimitsAndWalking(t *testing.T) {
	setup := func() (*store.BurstState, float64, int64) {
		st := &store.BurstState{}
		lat := 52.0
		t0 := startMove(t, st, &lat)
		drive(t, st, t0+3, 5, 3, 2, &lat)
		return st, lat, t0 + 18
	}
	st, lat, sec := setup()
	out := decideAndroid(cIn(sec, 6, lat+0.0003, func(in *chainIn) {
		in.speed = spd(6)
		in.mode = mode(2)
		in.batteryLow = true
		in.eff = otDefaults
	}), st)
	if cfgOf(out.cmd)["monitoring"] != 1 || st.SessionSince != nil {
		t.Fatalf("battery low: %+v", out)
	}
	// Arriving on a place's Wi-Fi: no flapping while it flickers; Significant mode once the phone has
	// been still on it for a minute.
	st, lat, sec = setup()
	var modes []any
	for i := int64(0); i < 40 && st.SessionSince != nil; i++ {
		anch := i%2 == 0 || i > 8
		if i < 8 {
			lat += 0.0001
		}
		out = decideAndroid(cIn(sec+3*i, 6, lat, func(in *chainIn) {
			in.speed, in.mode, in.eff = spd(4), mode(2), otDefaults
			if i >= 8 {
				in.speed = spd(0)
			}
			if anch {
				in.anchored, in.acc = true, 80
			}
		}), st)
		if c := cfgOf(out.cmd); c != nil {
			modes = append(modes, c["monitoring"])
		}
	}
	if len(modes) != 1 || modes[0] != 1 {
		t.Fatalf("arriving on Wi-Fi: modes %v, state %+v", modes, st)
	}
	// Walking pace: the slow interval; speeding up switches to the fast one, never back.
	st = &store.BurstState{}
	lat = 52.0
	decideAndroid(cIn(0, 80, lat, func(in *chainIn) { in.eff = otDefaults }), st)
	var w chainOut
	var s int64
	for s = 7; w.cmd == nil && s < 2000; s += 7 {
		lat += 0.0001
		w = decideAndroid(cIn(s, 5, lat, func(in *chainIn) { in.speed = spd(1.4); in.mode = mode(1); in.eff = otDefaults }), st)
	}
	if cfgOf(w.cmd)["moveModeLocatorInterval"] != moveSlowSecs {
		t.Fatalf("walking interval: %+v", w)
	}
	decideAndroid(cIn(s+5, 5, lat+0.00005, func(in *chainIn) { in.speed = spd(1.4); in.mode = mode(2); in.eff = otDefaults }), st)
	f := decideAndroid(cIn(s+10, 5, lat+0.0002, func(in *chainIn) { in.speed = spd(5); in.mode = mode(2); in.eff = otDefaults }), st)
	if cfgOf(f.cmd)["moveModeLocatorInterval"] != moveFastSecs {
		t.Fatalf("no fast interval: %+v", f)
	}
	sl := decideAndroid(cIn(s+15, 5, lat+0.00025, func(in *chainIn) { in.speed = spd(1.2); in.mode = mode(2); in.eff = otDefaults }), st)
	if sl.cmd != nil {
		t.Fatalf("slowed down within the trip: %+v", sl)
	}
}

// HTTP flow: a drive through the OwnTracks endpoint switches the phone to Move mode and back.
func TestMovePhaseEndToEnd(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	for i := 0; i < 20; i++ {
		c.now = c.now.Add(7 * time.Second)
		c.bobNow(52.10, 5.10, 5, map[string]any{"t": "r", "vel": 0, "m": 1})
	}
	c.now = c.now.Add(5 * time.Minute)
	lat := 52.1027
	c.bobNow(lat, 5.10, 40, map[string]any{"m": 1})
	var start map[string]any
	for i := 0; i < 12 && start == nil; i++ {
		c.now = c.now.Add(9 * time.Second)
		lat += 0.0003
		for _, m := range c.bobNow(lat, 5.10, 6, map[string]any{"t": "r", "vel": 22, "m": 1}) {
			if m["action"] == "setConfiguration" {
				start = m
			}
		}
	}
	if cfgOf(start)["monitoring"] != float64(2) {
		t.Fatalf("no Move mode request: %v", start)
	}
	// Confirmed by the phone's own posts (no t, m = 2): no reportLocation any more.
	var out []map[string]any
	for i := 0; i < 10; i++ {
		c.now = c.now.Add(3 * time.Second)
		lat += 0.0001
		out = c.bobNow(lat, 5.10, 4, map[string]any{"vel": 22, "m": 2})
	}
	if hasRL(out) != 0 {
		t.Fatalf("chain still running in Move mode: %v", out)
	}
	// Parked: after 2 min Significant mode, sent last.
	var end map[string]any
	for i := 0; i < 60 && end == nil; i++ {
		c.now = c.now.Add(3 * time.Second)
		out = c.bobNow(lat, 5.10, 4, map[string]any{"vel": 0, "m": 2})
		for _, m := range out {
			if m["action"] == "setConfiguration" {
				end = m
			}
		}
	}
	if cfgOf(end)["monitoring"] != float64(1) {
		t.Fatalf("no Significant mode after parking: %v", out)
	}
}

// A phone in Move mode that stops posting: one push alert to its own member (not the family), then
// the first post that gets through switches it back and a new trip can alert again.
func TestMoveLostContactAlert(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.enablePush(t)
	fs := &fakeSender{}
	c.api.push = fs
	c.subscribe(t, c.bob, "http://push.invalid/bob")
	c.subscribe(t, c.alice, "http://push.invalid/alice")
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	for i := 0; i < 20; i++ {
		c.now = c.now.Add(7 * time.Second)
		c.bobNow(52.10, 5.10, 5, map[string]any{"t": "r", "vel": 0, "m": 1})
	}
	c.now = c.now.Add(5 * time.Minute)
	lat := 52.1027
	c.bobNow(lat, 5.10, 40, map[string]any{"m": 1})
	for i := 0; i < 8; i++ {
		c.now = c.now.Add(9 * time.Second)
		lat += 0.0003
		c.bobNow(lat, 5.10, 6, map[string]any{"t": "r", "vel": 22, "m": 1})
	}
	for i := 0; i < 5; i++ {
		c.now = c.now.Add(3 * time.Second)
		lat += 0.0001
		c.bobNow(lat, 5.10, 4, map[string]any{"vel": 22, "m": 2})
	}
	st, _ := c.api.store.GetBurstState(context.Background(), c.bp.DeviceToken.DeviceID)
	if st.MoveSince == nil || !st.MoveOK {
		t.Fatalf("not in the move phase: %+v", st)
	}
	// Silent for 4 minutes: nothing yet; after 5: one alert, to bob only; never twice.
	c.now = c.now.Add(4 * time.Minute)
	c.api.checkLostMove(context.Background())
	c.api.pushWG.Wait()
	if len(fs.payload) != 0 {
		t.Fatalf("alert too early: %v", fs.payload)
	}
	c.now = c.now.Add(2 * time.Minute)
	c.api.checkLostMove(context.Background())
	c.api.checkLostMove(context.Background())
	c.api.pushWG.Wait()
	if len(fs.payload) != 1 || !strings.Contains(fs.payload[0], moveLostTitle) {
		t.Fatalf("alerts: %v", fs.payload)
	}
	// Back online: the first (queued) post ends the trip and switches the phone back.
	out := c.bobNow(lat, 5.10, 4, map[string]any{"vel": 22, "m": 2, "tst": c.now.Unix() - 350})
	var end map[string]any
	for _, m := range out {
		if m["action"] == "setConfiguration" {
			end = m
		}
	}
	if cfgOf(end)["monitoring"] != float64(1) || hasRL(out) != 1 {
		t.Fatalf("not switched back (with one confirming fix): %v", out)
	}
	st, _ = c.api.store.GetBurstState(context.Background(), c.bp.DeviceToken.DeviceID)
	if st.MoveSince != nil || st.MoveRevertAt == nil || st.MoveAlertAt == nil || st.SessionSince != nil {
		t.Fatalf("state after reconnect: %+v", st)
	}
	// A newer post in Significant mode confirms it: alert state cleared, a later episode can alert again.
	c.now = c.now.Add(10 * time.Second)
	c.bobNow(lat, 5.10, 4, map[string]any{"vel": 0, "m": 1})
	st, _ = c.api.store.GetBurstState(context.Background(), c.bp.DeviceToken.DeviceID)
	if st.MoveRevertAt != nil || st.MoveAlertAt != nil {
		t.Fatalf("not confirmed: %+v", st)
	}
}

// Paused sharing during the move phase: Significant mode at once.
func TestMovePausedSwitchesBack(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	startMove(t, st, &lat)
	if st.MoveSince == nil {
		t.Fatal("no move phase")
	}
	c := newCoarseEnv(t, "android")
	ctx := context.Background()
	if err := c.api.store.SaveBurstState(ctx, c.bp.DeviceToken.DeviceID, st); err != nil {
		t.Fatal(err)
	}
	c.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", c.bob.AccessToken, map[string]any{"paused": true})
	out := c.bobNow(lat, 5.0, 5, map[string]any{"vel": 22, "m": 2})
	var end map[string]any
	for _, m := range out {
		if m["action"] == "setConfiguration" {
			end = m
		}
	}
	if cfgOf(end)["monitoring"] != float64(1) {
		t.Fatalf("paused: %v", out)
	}
}

// A settings change during the move phase: the full settings (monitoring 1) and then Move mode again,
// in that order, so the phone stays in Move mode for the trip.
func TestMovePhaseSurvivesSettingsDelivery(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	c.now = c.now.Add(5 * time.Minute)
	lat := 52.1027
	c.bobNow(lat, 5.10, 40, map[string]any{"m": 1})
	for i := 0; i < 8; i++ {
		c.now = c.now.Add(9 * time.Second)
		lat += 0.0003
		c.bobNow(lat, 5.10, 6, map[string]any{"t": "r", "vel": 22, "m": 1})
	}
	for i := 0; i < 3; i++ {
		c.now = c.now.Add(3 * time.Second)
		lat += 0.0001
		c.bobNow(lat, 5.10, 4, map[string]any{"vel": 22, "m": 2})
	}
	c.otSettingsPut(c.bob.AccessToken, c.bp.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "precise"})
	c.now = c.now.Add(3 * time.Second)
	lat += 0.0001
	out := c.bobNow(lat, 5.10, 4, map[string]any{"vel": 22, "m": 2})
	var modes []any
	for _, m := range out {
		if m["action"] == "setConfiguration" {
			modes = append(modes, cfgOf(m)["monitoring"])
		}
	}
	if len(modes) != 2 || modes[0] != float64(1) || modes[1] != float64(2) {
		t.Fatalf("settings delivery vs Move mode: %v (%v)", modes, out)
	}
}

// Regression tests from the review of the first version.

// Phones that send no "m" never get Move mode (a lost revert could not be detected).
func TestMoveNeverWithoutModeReports(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	decideAndroid(cIn(0, 80, lat, func(in *chainIn) { in.eff = otDefaults }), st)
	for sec := int64(9); sec < 300; sec += 9 {
		lat += 0.0003
		out := decideAndroid(cIn(sec, 6, lat, func(in *chainIn) { in.speed = spd(6); in.eff = otDefaults }), st)
		if out.cmd != nil || !out.ask {
			t.Fatalf("at %d: %+v", sec, out)
		}
	}
}

// A lost start is repeated with each answer (repeating is a no-op on the phone) and then confirmed.
func TestMoveLostStartIsResent(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	t0 := startMove(t, st, &lat) // this answer is lost
	lat += 0.0003
	out := decideAndroid(cIn(t0+9, 6, lat, func(in *chainIn) { in.speed = spd(6); in.mode = mode(1); in.eff = otDefaults }), st)
	if cfgOf(out.cmd)["monitoring"] != 2 || !out.ask {
		t.Fatalf("start not resent: %+v", out)
	}
	out = drive(t, st, t0+12, 2, 3, 2, &lat)
	if !st.MoveOK || out.ask || st.MoveIv <= 0 {
		t.Fatalf("not confirmed after resend: %+v / %+v", out, st)
	}
}

// A post recorded before the start (queued, m = 2 from an earlier phase) does not confirm it.
func TestMoveNotConfirmedByOlderPost(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	t0 := startMove(t, st, &lat)
	out := decideAndroid(cIn(t0+5, 6, lat, func(in *chainIn) {
		in.recordedAt = bt0 + t0 - 1
		in.speed, in.mode, in.eff = spd(6), mode(2), otDefaults
	}), st)
	if st.MoveOK || !out.ask {
		t.Fatalf("confirmed by an older post: %+v / %+v", out, st)
	}
}

// Paused while Move mode runs, and the answer is lost: Significant mode with every newer post.
func TestMovePausedLostRevertIsResent(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	t0 := startMove(t, st, &lat)
	drive(t, st, t0+3, 5, 3, 2, &lat)
	paused := func(sec int64) chainOut {
		return decideAndroid(cIn(sec, 5, lat, func(in *chainIn) {
			in.speed, in.mode, in.eff, in.chainOK = spd(6), mode(2), otDefaults, false
		}), st)
	}
	if cfgOf(paused(t0 + 20).cmd)["monitoring"] != 1 {
		t.Fatal("no revert at pause")
	}
	for sec := t0 + 23; sec < t0+60; sec += 3 { // lost; the phone keeps posting m = 2
		if cfgOf(paused(sec).cmd)["monitoring"] != 1 {
			t.Fatalf("revert not resent at %d", sec)
		}
	}
	decideAndroid(cIn(t0+63, 5, lat, func(in *chainIn) { in.mode, in.eff, in.chainOK = mode(1), otDefaults, false }), st)
	if st.MoveRevertAt != nil || paused(t0+66).cmd == nil {
		// After confirmation a later m = 2 (the member chose Move by hand) is left alone.
		if st.MoveRevertAt == nil {
			return
		}
		t.Fatalf("pause revert not confirmed: %+v", st)
	}
}

// A Live preset (monitoring 2) never gets Significant mode from the move phase.
func TestMoveLivePresetNotReverted(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	t0 := startMove(t, st, &lat)
	drive(t, st, t0+3, 5, 3, 2, &lat)
	live := map[string]int{"monitoring": 2, "moveModeLocatorInterval": 10, "locatorInterval": 300}
	out := decideAndroid(cIn(t0+20, 5, lat, func(in *chainIn) { in.mode, in.eff, in.chainOK = mode(2), live, false }), st)
	if out.cmd != nil || st.MoveSince != nil || st.MoveRevertAt != nil {
		t.Fatalf("live: %+v / %+v", out, st)
	}
}

// Parked indoors after a trip, GPS jitter with spurious speed: Move mode still ends after ~2 min.
func TestMoveEndsDespiteIndoorJitter(t *testing.T) {
	for _, maxSpd := range []float64{0.8, 1.5, 3} {
		st := &store.BurstState{}
		lat := 52.0
		t0 := startMove(t, st, &lat)
		drive(t, st, t0+3, 5, 3, 2, &lat)
		base, seed := lat, uint32(12345)
		rnd := func() float64 { seed = seed*1664525 + 1013904223; return float64(seed>>8) / float64(1<<24) }
		endAt := int64(-1)
		for sec := t0 + 18; sec < t0+18+3600; sec += 3 {
			jl, jo := (rnd()-0.5)*30/111000, (rnd()-0.5)*30/68000
			acc, v := 8+rnd()*12, rnd()*maxSpd
			out := decideAndroid(cIn(sec, acc, base+jl, func(in *chainIn) {
				in.lon += jo
				in.speed, in.mode, in.eff, in.atPlace = spd(v), mode(2), otDefaults, true
			}), st)
			if c := cfgOf(out.cmd); c != nil && c["monitoring"] == 1 {
				endAt = sec - (t0 + 18)
				break
			}
		}
		if endAt < 0 || endAt > 300 { // 120 s still, after the last anchor (up to ~50 m behind) is passed
			t.Errorf("speed noise 0-%.1f m/s: Move ended after %d s", maxSpd, endAt)
		}
	}
}

func rvCfgModes(out []map[string]any) []any {
	var modes []any
	for _, m := range out {
		if m["action"] == "setConfiguration" {
			modes = append(modes, cfgOf(m)["monitoring"])
		}
	}
	return modes
}

func rvDriveToMove(t *testing.T, c *coarseEnv) float64 {
	t.Helper()
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	for i := 0; i < 20; i++ {
		c.now = c.now.Add(7 * time.Second)
		c.bobNow(52.10, 5.10, 5, map[string]any{"t": "r", "vel": 0, "m": 1})
	}
	c.now = c.now.Add(5 * time.Minute)
	lat := 52.1027
	c.bobNow(lat, 5.10, 40, map[string]any{"m": 1})
	for i := 0; i < 8; i++ {
		c.now = c.now.Add(9 * time.Second)
		lat += 0.0003
		c.bobNow(lat, 5.10, 6, map[string]any{"t": "r", "vel": 22, "m": 1})
	}
	for i := 0; i < 5; i++ {
		c.now = c.now.Add(3 * time.Second)
		lat += 0.0001
		c.bobNow(lat, 5.10, 4, map[string]any{"vel": 22, "m": 2})
	}
	st, _ := c.api.store.GetBurstState(context.Background(), c.bp.DeviceToken.DeviceID)
	if st.MoveSince == nil || !st.MoveOK {
		t.Fatalf("not in the move phase: %+v", st)
	}
	return lat
}

// Battery saver chosen during the move phase and that answer lost: every newer post still showing
// Move mode gets Significant mode again.
func TestMoveBatterySaverLostRevertIsResent(t *testing.T) {
	c := newCoarseEnv(t, "android")
	lat := rvDriveToMove(t, c)
	c.otSettingsPut(c.bob.AccessToken, c.bp.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "battery"})
	c.now = c.now.Add(3 * time.Second)
	if m := rvCfgModes(c.bobNow(lat, 5.10, 4, map[string]any{"vel": 22, "m": 2})); len(m) == 0 || m[len(m)-1] != float64(1) {
		t.Fatalf("no Significant mode after the preset change: %v", m)
	}
	for i := 0; i < 5; i++ { // lost; the phone keeps posting m = 2
		c.now = c.now.Add(3 * time.Second)
		if m := rvCfgModes(c.bobNow(lat, 5.10, 4, map[string]any{"vel": 0, "m": 2})); len(m) == 0 || m[len(m)-1] != float64(1) {
			t.Fatalf("Significant mode not resent at %d: %v", i, m)
		}
	}
}

// The trip ended, Significant mode was sent, and the phone went silent (answer lost with the
// connection): it may still be in Move mode, so the member is alerted.
func TestMoveAlertWhileRevertUnconfirmed(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.enablePush(t)
	fs := &fakeSender{}
	c.api.push = fs
	c.subscribe(t, c.bob, "http://push.invalid/bob")
	lat := rvDriveToMove(t, c)
	end := false
	for i := 0; i < 80 && !end; i++ { // parked: Significant mode after ~2 min
		c.now = c.now.Add(3 * time.Second)
		end = len(rvCfgModes(c.bobNow(lat, 5.10, 4, map[string]any{"vel": 0, "m": 2}))) > 0
	}
	if !end {
		t.Fatal("no revert")
	}
	c.now = c.now.Add(30 * time.Minute)
	c.api.checkLostMove(context.Background())
	c.api.pushWG.Wait()
	if len(fs.payload) != 1 {
		t.Fatalf("alerts: %v", fs.payload)
	}
}

// Second review: a trip that ends at a place (no linger) asks for one fix with Significant mode, so
// the phone confirms it at once: no false lost-contact alert, and a later Move mode the member picks
// by hand is left alone.
func TestMoveEndAtPlaceConfirmsWithOneFix(t *testing.T) {
	c := newCoarseEnv(t, "android")
	ctx := context.Background()
	c.enablePush(t)
	fs := &fakeSender{}
	c.api.push = fs
	c.subscribe(t, c.bob, "http://push.invalid/bob")
	lat := rvDriveToMove(t, c)
	c.expect(http.StatusCreated, "POST", "/api/v1/families/"+c.fam+"/places", c.alice.AccessToken,
		map[string]any{"name": "Work", "lat": lat, "lon": 5.10, "radius_m": 100})
	var end []map[string]any
	for i := 0; i < 80 && end == nil; i++ {
		c.now = c.now.Add(3 * time.Second)
		if out := c.bobNow(lat, 5.10, 4, map[string]any{"vel": 0, "m": 2}); len(rvCfgModes(out)) > 0 {
			end = out
		}
	}
	if m := rvCfgModes(end); len(m) != 1 || m[0] != float64(1) || hasRL(end) != 1 {
		t.Fatalf("trip end at a place: %v", end)
	}
	// The confirming fix (t:"r", m = 1), then silence.
	c.now = c.now.Add(4 * time.Second)
	c.bobNow(lat, 5.10, 4, map[string]any{"t": "r", "vel": 0, "m": 1})
	c.now = c.now.Add(6 * time.Minute)
	c.api.checkLostMove(ctx)
	c.api.pushWG.Wait()
	if len(fs.payload) > 0 {
		t.Fatalf("false alert after a normal trip end: %v", fs.payload)
	}
	for i := 0; i < 10; i++ { // the member picks Move by hand
		c.now = c.now.Add(10 * time.Second)
		if m := rvCfgModes(c.bobNow(lat, 5.10, 4, map[string]any{"vel": 0, "m": 2})); len(m) > 0 {
			t.Fatalf("member's own Move mode fought: %v", m)
		}
	}
}

// Slow movement (a stroll, a crawling jam) does not switch modes every few minutes: after a stop
// within a trip a new phase needs 150 m from where the last one ended.
func TestMoveSlowMovementDoesNotFlap(t *testing.T) {
	for name, v := range map[string]float64{"stroll 0.45 m/s": 0.45, "jam 0.3 m/s": 0.3, "walk 1 m/s": 1} {
		st := &store.BurstState{}
		lat := 52.0
		t0 := startMove(t, st, &lat)
		drive(t, st, t0+3, 3, 3, 2, &lat)
		phone, iv := 2, st.MoveIv
		seed := uint32(777)
		rnd := func() float64 { seed = seed*1664525 + 1013904223; return float64(seed>>8) / float64(1<<24) }
		sec, pos := t0+12, lat
		cmds := 0
		for end := sec + 1200; sec < end; {
			step := int64(iv)
			if phone != 2 {
				step = 15
			}
			sec += step
			pos += v * float64(step) / 111000
			out := decideAndroid(cIn(sec, 5+rnd()*10, pos+(rnd()-0.5)*16/111000, func(in *chainIn) {
				in.speed, in.mode, in.eff = spd(max(v+(rnd()-0.5)*0.4, 0)), mode(phone), otDefaults
			}), st)
			if c := cfgOf(out.cmd); c != nil {
				phone = c["monitoring"].(int)
				if p, ok := c["moveModeLocatorInterval"].(int); ok && phone == 2 {
					iv = p
				}
				cmds++
			}
		}
		if cmds > 4 {
			t.Errorf("%s: %d mode commands in 20 min", name, cmds)
		}
	}
}

// Live ends while the phone is in Move mode and the Balanced delivery is lost: the reconcile takes
// over (Significant mode with every newer post until confirmed).
func TestMoveLiveExpiryLostDeliveryIsCorrected(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.otSettingsPut(c.bob.AccessToken, c.bp.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "live", "live_hours": 1})
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	c.now = c.now.Add(61 * time.Minute)
	if m := rvCfgModes(c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 2})); len(m) == 0 || m[0] != float64(1) {
		t.Fatalf("no Balanced delivery: %v", m)
	} // lost
	c.now = c.now.Add(10 * time.Second)
	if m := rvCfgModes(c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 2})); len(m) == 0 || m[len(m)-1] != float64(1) {
		t.Fatalf("not corrected: %v", m)
	}
	c.now = c.now.Add(10 * time.Second)
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	c.now = c.now.Add(10 * time.Second)
	if m := rvCfgModes(c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 2})); len(m) > 0 {
		t.Fatalf("member's later Move mode fought: %v", m)
	}
}

// The phone's clock is set back mid-trip: a fresh post a minute after the last command still counts.
func TestMoveClockCorrection(t *testing.T) {
	st := &store.BurstState{}
	lat, skew := 52.0, int64(600)
	decideAndroid(cIn(0, 80, lat, func(in *chainIn) { in.mode = mode(1); in.eff = otDefaults; in.recordedAt += skew }), st)
	var t0 int64
	for sec := int64(9); sec < 200 && st.MoveSince == nil; sec += 9 {
		lat += 0.0003
		decideAndroid(cIn(sec, 6, lat, func(in *chainIn) { in.speed = spd(6); in.mode = mode(1); in.eff = otDefaults; in.recordedAt += skew }), st)
		t0 = sec
	}
	for i := int64(1); i <= 5; i++ {
		lat += 0.0001
		decideAndroid(cIn(t0+3*i, 6, lat, func(in *chainIn) { in.speed = spd(6); in.mode = mode(2); in.eff = otDefaults; in.recordedAt += skew }), st)
	}
	if !st.MoveOK {
		t.Fatal("not confirmed")
	}
	silent := 0
	for sec := t0 + 80; sec < t0+80+300; sec += 30 {
		lat += 0.002
		out := decideAndroid(cIn(sec, 6, lat, func(in *chainIn) { in.speed = spd(6); in.mode = mode(1); in.eff = otDefaults }), st)
		if !out.ask && out.cmd == nil {
			silent++
		}
	}
	if silent > 0 {
		t.Fatalf("%d posts in Significant mode got neither a fix request nor a command", silent)
	}
}

// Manual or Quiet chosen by the member is never overridden.
func TestMoveRespectsManualAndQuiet(t *testing.T) {
	for _, m := range []int{0, -1} {
		st := &store.BurstState{}
		lat := 52.0
		t0 := startMove(t, st, &lat)
		out := decideAndroid(cIn(t0+5, 6, lat+0.0003, func(in *chainIn) { in.speed, in.mode, in.eff = spd(6), mode(m), otDefaults }), st)
		if out.cmd != nil || st.MoveSince != nil || st.MoveIv != -1 {
			t.Fatalf("m=%d during the start: %+v / %+v", m, out, st)
		}
		out = decideAndroid(cIn(t0+10, 6, lat+0.0006, func(in *chainIn) { in.speed, in.mode, in.eff = spd(6), mode(m), otDefaults }), st)
		if out.cmd != nil {
			t.Fatalf("m=%d overridden: %+v", m, out)
		}
	}
}

// Reconnecting after a long silence (the revert answer lost with the connection): Significant mode
// is sent with every newer post that still shows Move mode, however long it took.
func TestMoveRevertAfterLongSilence(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	t0 := startMove(t, st, &lat)
	drive(t, st, t0+3, 5, 3, 2, &lat)
	sec := t0 + 18
	var endAt int64
	for ; sec < t0+400; sec += 3 {
		out := decideAndroid(cIn(sec, 5, lat, func(in *chainIn) {
			in.speed, in.mode, in.eff, in.good = spd(0), mode(2), otDefaults, goodFix(lat, 5.0, 5)
		}), st)
		if c := cfgOf(out.cmd); c != nil && c["monitoring"] == 1 {
			endAt = sec
			break
		}
	}
	if endAt == 0 {
		t.Fatal("no revert")
	}
	for sec = endAt + 660; sec < endAt+660+60; sec += 3 {
		out := decideAndroid(cIn(sec, 5, lat, func(in *chainIn) {
			in.speed, in.mode, in.eff, in.good = spd(0), mode(2), otDefaults, goodFix(lat, 5.0, 5)
		}), st)
		if cfgOf(out.cmd)["monitoring"] != 1 {
			t.Fatalf("no Significant mode at %d s after the end: %+v / %+v", sec-endAt, out, st)
		}
	}
}

// Live ends and the Balanced delivery goes out with a queued post; that answer is lost: corrected.
func TestMoveLiveExpiryDeliveredToStalePost(t *testing.T) {
	c := newCoarseEnv(t, "android")
	c.otSettingsPut(c.bob.AccessToken, c.bp.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "live", "live_hours": 1})
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 2})
	c.now = c.now.Add(61 * time.Minute)
	out := c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 2, "tst": c.now.Unix() - 120}) // queued
	if m := rvCfgModes(out); len(m) == 0 || m[0] != float64(1) {
		t.Fatalf("no Balanced delivery: %v", m)
	} // lost
	c.now = c.now.Add(10 * time.Second)
	if m := rvCfgModes(c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 2})); len(m) == 0 || m[len(m)-1] != float64(1) {
		t.Fatalf("not corrected: %v", m)
	}
}

// The fix that confirms Significant mode on arrival at a Wi-Fi place (still on mobile data) does
// not count as leaving it.
func TestMoveConfirmingFixDoesNotStartChain(t *testing.T) {
	st := &store.BurstState{}
	lat := 52.0
	t0 := startMove(t, st, &lat)
	drive(t, st, t0+3, 5, 3, 2, &lat)
	at := func(in *chainIn) {
		in.atPlace, in.leftWifi, in.good, in.eff = true, true, goodFix(lat, 5.0, 5), otDefaults
	}
	sec := t0 + 18
	for ; sec < t0+400; sec += 3 {
		if out := decideAndroid(cIn(sec, 5, lat, func(in *chainIn) { at(in); in.speed, in.mode = spd(0), mode(2) }), st); out.cmd != nil {
			break
		}
	}
	out := decideAndroid(cIn(sec+4, 5, lat, func(in *chainIn) { at(in); in.speed, in.mode, in.answer = spd(0), mode(1), true }), st)
	if st.SessionSince != nil || out.ask {
		t.Fatalf("confirming fix started a chain: %+v / %+v", out, st)
	}
}

// iPhones (their own burst commands switch Move mode off too) never get Android move-phase state.
func TestMoveStateNeverOnIPhones(t *testing.T) {
	c := newCoarseEnv(t, "ios")
	c.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", c.bob.AccessToken, map[string]any{"paused": true})
	c.bobNow(52.10, 5.10, 6, map[string]any{"m": 2})
	st, err := c.api.store.GetBurstState(context.Background(), c.bp.DeviceToken.DeviceID)
	if err != nil || st.MoveRevertAt != nil || st.MoveSince != nil {
		t.Fatalf("iPhone move-phase state: %+v %v", st, err)
	}
}

// The confirming answer after the trip end may reuse the fix of the post that
// got the command (same time). It still confirms Significant mode: no lost-contact alert.
func TestMoveConfirmingAnswerWithSameFix(t *testing.T) {
	c := newCoarseEnv(t, "android")
	ctx := context.Background()
	c.enablePush(t)
	fs := &fakeSender{}
	c.api.push = fs
	c.subscribe(t, c.bob, "http://push.invalid/bob")
	lat := rvDriveToMove(t, c)
	c.expect(http.StatusCreated, "POST", "/api/v1/families/"+c.fam+"/places", c.alice.AccessToken,
		map[string]any{"name": "Home", "lat": lat, "lon": 5.10, "radius_m": 100})
	var endTst int64
	for i := 0; i < 80 && endTst == 0; i++ {
		c.now = c.now.Add(3 * time.Second)
		if out := c.bobNow(lat, 5.10, 4, map[string]any{"vel": 0, "m": 2}); len(rvCfgModes(out)) > 0 {
			endTst = c.now.Unix()
		}
	}
	if endTst == 0 {
		t.Fatal("no trip end")
	}
	c.now = c.now.Add(2 * time.Second)
	c.bobNow(lat, 5.10, 4, map[string]any{"t": "r", "vel": 0, "m": 1, "tst": endTst})
	c.now = c.now.Add(6 * time.Minute)
	c.api.checkLostMove(ctx)
	c.api.pushWG.Wait()
	if len(fs.payload) > 0 {
		t.Fatalf("false alert: %v", fs.payload)
	}
}
