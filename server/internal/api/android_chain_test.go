package api

import (
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/store"
)

func cIn(sec int64, acc float64, lat float64, mut func(*chainIn)) chainIn {
	in := chainIn{now: bt0 + sec, recordedAt: bt0 + sec, acc: acc, lat: lat, lon: 5.0, chainOK: true}
	if mut != nil {
		mut(&in)
	}
	return in
}

func spd(v float64) *float64 { return &v }

func TestChainStartsOnMovementAndStopsWhenStill(t *testing.T) {
	st := &store.BurstState{}
	// Near the last GPS fix, no speed: nothing.
	if decideChain(cIn(0, 20, 52.0001, func(in *chainIn) { in.good = goodFix(52.0, 5.0, 5) }), st) || st.SessionSince != nil {
		t.Fatal("started without movement")
	}
	// A Wi-Fi/cell report 300 m away: the chain starts.
	if !decideChain(cIn(10, 40, 52.003, func(in *chainIn) { in.good = goodFix(52.0, 5.0, 5) }), st) || st.SessionSince == nil || st.SessCount != 1 {
		t.Fatalf("start: %+v", st)
	}
	// Walking: GPS fixes with speed keep it going (the first one becomes the anchor).
	lat := 52.003
	for i := int64(1); i <= 20; i++ {
		lat += 0.0001 // ~11 m per 7 s, 220 m in all
		if !decideChain(cIn(10+7*i, 5, lat, func(in *chainIn) { in.speed = spd(1.5) }), st) {
			t.Fatalf("walking stopped at %d: %+v", i, st)
		}
	}
	moving := st.SessMovingAt
	// Standing still at a place: continues until 120 s after the last movement, then ends and counts the time.
	atPlace := func(in *chainIn) { in.speed = spd(0); in.atPlace = true }
	sec := int64(150)
	for ; bt0+sec-moving < sessionStopSecs; sec += 7 {
		if !decideChain(cIn(sec, 5, lat, atPlace), st) {
			t.Fatalf("stopped early at %d", sec)
		}
	}
	if decideChain(cIn(sec, 5, lat, func(in *chainIn) { in.atPlace = true }), st) || st.SessionSince != nil || st.SessSecs != sec-10 || st.Still != 0 || st.SessFar < chainTripM {
		t.Fatalf("stop: %+v", st)
	}
}

func TestChainFalseStartBacksOff(t *testing.T) {
	st := &store.BurstState{}
	decideChain(cIn(0, 80, 52.003, nil), st) // no GPS fix known: starts
	for sec := int64(7); sec < 130; sec += 7 {
		decideChain(cIn(sec, 5, 52.003, func(in *chainIn) { in.speed = spd(0) }), st)
	}
	if st.SessionSince != nil || st.Still != 1 || st.NextAt < bt0+120+chainBackoffBase {
		t.Fatalf("no back-off: %+v", st)
	}
	// During the back-off a moving-looking report does not start a chain; a GPS fix with speed does.
	if decideChain(cIn(140, 80, 52.01, func(in *chainIn) { in.good = goodFix(52.003, 5.0, 5) }), st) {
		t.Fatal("started during back-off")
	}
	if !decideChain(cIn(141, 5, 52.01, func(in *chainIn) { in.speed = spd(4); in.good = goodFix(52.003, 5.0, 5) }), st) {
		t.Fatal("GPS fix with speed")
	}
}

func TestChainLimitsAndBrokenChain(t *testing.T) {
	start := func() *store.BurstState {
		st := &store.BurstState{}
		if !decideChain(cIn(0, 5, 52.0, func(in *chainIn) { in.speed = spd(4) }), st) {
			t.Fatal("start")
		}
		return st
	}
	// Home Wi-Fi: ends a minute after the last movement; no start on it.
	st := start()
	if !decideChain(cIn(30, 100, 52.0, func(in *chainIn) { in.anchored = true }), st) {
		t.Fatal("anchored early")
	}
	if decideChain(cIn(61, 100, 52.0, func(in *chainIn) { in.anchored = true }), st) {
		t.Fatal("anchored")
	}
	if decideChain(cIn(400, 5, 52.01, func(in *chainIn) { in.anchored = true; in.speed = spd(4) }), &store.BurstState{}) {
		t.Fatal("started on home Wi-Fi")
	}
	// Low battery ends it; the daily cap ends it and prevents a start.
	st = start()
	if decideChain(cIn(7, 5, 52.001, func(in *chainIn) { in.batteryLow = true; in.speed = spd(4) }), st) {
		t.Fatal("low battery")
	}
	st = start()
	st.SessSecs = sessionBudgetSecs - 5
	if decideChain(cIn(7, 5, 52.001, func(in *chainIn) { in.speed = spd(4) }), st) {
		t.Fatal("cap")
	}
	if decideChain(cIn(30, 5, 52.002, func(in *chainIn) { in.speed = spd(4) }), st) {
		t.Fatal("cap start")
	}
	// The connection was lost: no chain answer for > 2 min. The chain is over (time counted up to
	// its last answer); a replayed old answer does not restart anything; a fresh moving report does.
	st = start()
	decideChain(cIn(7, 5, 52.001, func(in *chainIn) { in.speed = spd(4) }), st)
	if decideChain(cIn(600, 5, 52.002, func(in *chainIn) { in.recordedAt = bt0 + 14; in.speed = spd(4) }), st) ||
		st.SessionSince != nil || st.SessSecs != 7 {
		t.Fatalf("broken chain: %+v", st)
	}
	if !decideChain(cIn(610, 5, 52.02, func(in *chainIn) { in.speed = spd(4) }), st) {
		t.Fatal("restart")
	}
}

func hasRL(out []map[string]any) int {
	n := 0
	for _, m := range out {
		if m["_type"] == "cmd" && m["action"] == "reportLocation" {
			n++
		}
	}
	return n
}

func TestChainEndToEnd(t *testing.T) {
	c := newCoarseEnv(t, "android")
	// First report: no GPS fix known yet, so a chain starts; standing still, it ends after 2 min.
	if out := c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0}); hasRL(out) != 1 {
		t.Fatalf("first report: %v", out)
	}
	var out []map[string]any
	for i := 0; i < 20; i++ {
		c.now = c.now.Add(7 * time.Second)
		out = c.bobNow(52.10, 5.10, 5, map[string]any{"t": "r", "vel": 0})
	}
	if hasRL(out) != 0 {
		t.Fatalf("still chain did not stop: %v", out)
	}
	// Walking off: a Wi-Fi/cell report 300 m away starts the chain.
	c.now = c.now.Add(5 * time.Minute)
	if out = c.bobNow(52.1027, 5.10, 40, nil); hasRL(out) != 1 {
		t.Fatalf("no chain: %v", out)
	}
	// Each answer (t:"r", GPS with speed) asks for the next; stored as ordinary points.
	lat := 52.1027
	for i := 0; i < 5; i++ {
		c.now = c.now.Add(7 * time.Second)
		lat += 0.0001
		if out := c.bobNow(lat, 5.10, 4, map[string]any{"t": "r", "vel": 5}); hasRL(out) != 1 {
			t.Fatalf("chain broke at %d: %v", i, out)
		}
	}
	if n := c.count("source = 'one_shot'"); n != 0 {
		t.Fatalf("chain points labelled as ping answers: %d", n)
	}
	// A pending ping: its own reportLocation, no second one; the answer fulfils it.
	ping := c.expect(200, "POST", "/api/v1/members/"+c.bob.User.ID+"/ping", c.alice.AccessToken, nil)
	_ = ping
	c.now = c.now.Add(7 * time.Second)
	lat += 0.0001
	if out := c.bobNow(lat, 5.10, 4, map[string]any{"t": "r", "vel": 5}); hasRL(out) != 1 {
		t.Fatalf("ping + chain: %v", out)
	}
	// Standing still for 2 minutes: the chain ends.
	var last []map[string]any
	for i := 0; i < 20; i++ {
		c.now = c.now.Add(7 * time.Second)
		last = c.bobNow(lat, 5.10, 4, map[string]any{"t": "r", "vel": 0})
	}
	if hasRL(last) != 0 {
		t.Fatalf("chain did not stop: %v", last)
	}
}

// Standing still indoors: GPS drifts tens of metres with spurious speed. That must neither keep a
// chain going for long nor count as a trip: it ends after 2 min and backs off like a false start.
func TestChainIndoorDriftIsNotATrip(t *testing.T) {
	st := &store.BurstState{}
	if !decideChain(cIn(0, 60, 52.0, nil), st) { // no GPS fix known yet: starts
		t.Fatal("start")
	}
	jit := []float64{0, 0.0004, -0.0003, 0.0005, -0.0002, 0.0004, -0.0004, 0.0003} // ±50 m
	sec := int64(7)
	for i := 0; i < 60 && st.SessionSince != nil; i++ {
		decideChain(cIn(sec, 12, 52.0+jit[i%len(jit)], func(in *chainIn) { in.speed = spd(1.2) }), st)
		sec += 7
	}
	if st.SessionSince != nil {
		t.Fatalf("drift kept the chain alive for %d s", sec)
	}
	if st.Still != 1 || st.NextAt <= bt0+sec {
		t.Fatalf("drift counted as a trip (no back-off): %+v", st)
	}
	// A significant-mode report 100 m from the last GPS fix (Wi-Fi/cell jitter) does not start one.
	st2 := &store.BurstState{}
	if decideChain(cIn(0, 20, 52.0009, func(in *chainIn) { in.good = goodFix(52.0, 5.0, 10) }), st2) {
		t.Fatal("100 m jitter started a chain")
	}
}

func TestChainHoldFollowsSpeed(t *testing.T) {
	sp := func(v float64) *float64 { return &v }
	cases := []struct {
		speed *float64
		want  time.Duration
	}{
		{nil, 5 * time.Second},                // unknown speed: full hold
		{sp(0), 5 * time.Second},              // standing
		{sp(1.4), 5 * time.Second},            // walking: 7 s is ~10 m already
		{sp(2), 5 * time.Second},              // 20/2-3 = 7 s, capped at 5
		{sp(4), 2 * time.Second},              // cycling: 20/4-3
		{sp(5), 1 * time.Second},              // 20/5-3
		{sp(14), 1 * time.Second},             // driving: floor
		{sp(3), 3666666666 * time.Nanosecond}, // 20/3-3
	}
	for _, c := range cases {
		got := chainHoldFor(5*time.Second, c.speed)
		if d := got - c.want; d > time.Millisecond || d < -time.Millisecond {
			t.Errorf("speed %v: hold %v, want %v", c.speed, got, c.want)
		}
	}
	if got := chainHoldFor(0, sp(5)); got != 0 {
		t.Errorf("hold disabled (tests): got %v", got)
	}
}

// A short stop by car: after a real trip that stopped away from the member's places the
// chain keeps checking for 10 minutes, so the drive back is recorded; it then ends without back-off.
func TestChainLingersAfterTripAwayFromPlaces(t *testing.T) {
	st := &store.BurstState{}
	decideChain(cIn(0, 80, 52.0, nil), st)
	lat, sec := 52.0, int64(0)
	for i := 0; i < 30; i++ { // drive ~1 km
		sec += 9
		lat += 0.0003
		if !decideChain(cIn(sec, 8, lat, func(in *chainIn) { in.speed = spd(6) }), st) {
			t.Fatalf("drive stopped at %d", sec)
		}
	}
	stopAt := st.SessMovingAt
	for bt0+sec-stopAt < 300 { // parked 5 min: still lingering, slow hold
		sec += 16
		if !decideChain(cIn(sec, 6, lat, nil), st) {
			t.Fatalf("linger ended at %d s still", bt0+sec-stopAt)
		}
	}
	if !chainLingering(st, bt0+sec) {
		t.Fatal("not marked lingering after 2 min still")
	}
	// Driving off again: movement, normal hold, the chain carries on.
	sec += 16
	lat += 0.0008
	if !decideChain(cIn(sec, 8, lat, func(in *chainIn) { in.speed = spd(7) }), st) || chainLingering(st, bt0+sec) {
		t.Fatalf("departure not picked up: %+v", st)
	}
	// Parked again and never leaving: ends after chainLingerSecs, confirmed (no back-off).
	stopAt = st.SessMovingAt
	for decideChain(cIn(sec+16, 6, lat, nil), st) {
		sec += 16
	}
	if still := bt0 + sec + 16 - stopAt; still < chainLingerSecs || still > chainLingerSecs+16 {
		t.Fatalf("linger ended after %d s still", still)
	}
	if st.SessionSince != nil || st.Still != 0 || st.NextAt > bt0+sec+16 {
		t.Fatalf("linger end: %+v", st)
	}
}

func TestChainNoLingerForDriftOrAtPlaces(t *testing.T) {
	// Indoor drift never got 150 m from the start: no linger, ends after 2 min.
	st := &store.BurstState{}
	decideChain(cIn(0, 80, 52.0, nil), st)
	sec := int64(0)
	for ; sec <= sessionStopSecs+30; sec += 10 {
		if !decideChain(cIn(sec+10, 8, 52.0, nil), st) {
			break
		}
	}
	if st.SessionSince != nil || sec > sessionStopSecs+10 {
		t.Fatalf("drift chain lingered: %d s, %+v", sec, st)
	}
	// Wi-Fi anchored after a trip: ends after a minute as before.
	st = &store.BurstState{}
	decideChain(cIn(0, 80, 52.0, nil), st)
	for i := int64(1); i <= 30; i++ {
		decideChain(cIn(9*i, 8, 52.0+0.0003*float64(i), func(in *chainIn) { in.speed = spd(6) }), st)
	}
	moving := st.SessMovingAt
	if decideChain(cIn(moving-bt0+sessionStillStopSecs+5, 100, 52.009, func(in *chainIn) { in.anchored = true }), st) {
		t.Fatal("anchored chain lingered")
	}
}

// Leaving a place's Wi-Fi starts a chain at once (the significant-mode report was only 30 m away);
// a back-off after false starts still applies.
func TestChainStartsOnLeavingPlaceWifi(t *testing.T) {
	st := &store.BurstState{}
	leave := func(in *chainIn) { in.good = goodFix(52.0, 5.0, 5); in.atPlace = true; in.leftWifi = true }
	if !decideChain(cIn(0, 15, 52.0003, leave), st) || st.SessionSince == nil {
		t.Fatalf("no start on leaving Wi-Fi: %+v", st)
	}
	st = &store.BurstState{NextAt: bt0 + 100}
	if decideChain(cIn(0, 15, 52.0003, leave), st) {
		t.Fatal("started during back-off")
	}
}
