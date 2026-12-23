package api

import (
	"context"
	"math"
	"time"

	"github.com/JungeJ/hearth/server/internal/store"
)

// iPhone GPS bursts and GPS while moving (docs/owntracks-notes.md §7b).
//
// OwnTracks on iOS has no GPS in its normal, significant-changes mode: every fix comes from cell
// towers and Wi-Fi (65 m to several km off), and both the follow-region exit ("C") and the ping's
// reportLocation ("r") publish that cached fix. Move mode turns GPS on, permanently, which costs
// several times the battery of the Android app. The phone applies a setConfiguration silently, so
// the server runs a burst: when a report shows the phone has moved (or a ping waits), the response
// switches it to Move mode with a 10 s report interval; the first GPS-grade fix (≤ 30 m, fresh)
// switches it back. GPS runs ~10-20 s per burst, at most one movement burst per half the preset's
// report interval, within a daily budget; bursts that find the phone where it was back off
// exponentially. The report that started a burst is hidden until the burst resolves (pending), so
// the map moves from one GPS fix to the next instead of jumping to the cell-tower guess.
// When a burst's fix shows the phone is moving, Balanced and Precise keep it in Move mode instead
// ("GPS while moving", a session): OwnTracks then reports every 50 m at walking/cycling speed
// (the preset's locatorDisplacement, 200 m Balanced, when faster) plus once a minute, at least the
// detail the Android app gives (its fused provider runs GNSS while moving). The session ends when the reports show no movement for 2 minutes (1 minute when
// Core Motion says stationary), so GPS never runs while the phone lies still. Battery saver uses
// bursts only.
// On-phone safety nets: OwnTracks "adapt" (2 min without movement in Move mode → significant) and
// "downgrade" (battery %), so a lost response cannot leave GPS on.

const (
	burstGoodAccM       = 30.0 // a fix at least this accurate is GPS-grade: it ends a burst
	burstFreshSecs      = 60   // ...and must be this recent (reportLocation sends a cached fix)
	burstReplaySecs     = 300  // an older point is an offline replay: says nothing about now
	burstMaxMoveSecs    = 45   // a movement burst without a GPS fix gives up after this
	burstMaxPingSecs    = 75   // a ping burst waits longer
	burstStaleSecs      = 150  // a burst the phone never reported from in Move mode is over after this
	burstResendSecs     = 20   // resend the Move command if the phone still reports significant mode
	burstBackoffMaxSecs = 3600 // longest back-off after bursts that found no movement
	burstPingRetrySecs  = 120  // a ping burst that found no fix is not retried sooner
	burstDisplacementM  = 50   // locatorDisplacement during a burst
	burstIntervalSecs   = 10   // locatorInterval during a burst: a report at least every 10 s
	burstAdaptMin       = 2    // OwnTracks adapt (minutes) on iPhones: the on-phone safety net
	burstUnknownAccM    = 100.0
	burstMovedMinM      = 50.0  // a burst fix this far from the last one (plus accuracies) is movement
	burstConsistMarginM = 30.0  // a fix within its accuracy + this of the last GPS fix is "still there"
	burstElsewhereM     = 500.0 // ...and beyond accuracies + this it is clearly elsewhere: no back-off
	burstIgnoredMax     = 3     // bursts in a row the phone never switched for before pausing them
	burstIgnoredPause   = 86400 // how long (remote configuration off on the phone, or cmd refused)
	pendingRevealSecs   = 120   // pending points of a burst that went quiet are shown after this

	sessionIntervalSecs  = 60    // locatorInterval in a session: a report at least once a minute
	sessionMinMoveM      = 50.0  // a fix this far (plus accuracies) from the last confirmed position is movement
	sessionStopSecs      = 120   // no movement for this long ends a session
	sessionStillStopSecs = 60    // ...or this long when Core Motion says stationary
	sessionPoorAccM      = 60.0  // a session fix worse than this is hidden (a GPS fix follows)
	sessionMaxInterval   = 300   // sessions only for presets reporting at least every 5 min (not Battery saver)
	sessionBudgetSecs    = 14400 // daily safety cap: 4 h of GPS while moving
	sessionSlowDispM     = 50    // locatorDisplacement in a session at walking/cycling speed
	sessionFastMps       = 10.0  // from this speed (36 km/h) the preset's distance is used...
	sessionSlowMps       = 7.0   // ...until the speed drops below this (25 km/h)
	sessionGapSecs       = 900   // no report for this long: the session was over (lost connection)
)

// sessionDisp picks the session's locatorDisplacement from the speed. GPS runs continuously in
// Move mode whatever the distance (OwnTracks only drops fixes closer than it), so a short distance
// costs uploads, not GPS: 50 m while slow, where streets turn every few dozen metres, the preset's
// distance when fast (a point every few seconds already). Unknown speed keeps the current choice.
func sessionDisp(eff map[string]int, cur int, speed *float64) int {
	fast, slow := eff["locatorDisplacement"], min(eff["locatorDisplacement"], sessionSlowDispM)
	switch {
	case speed != nil && *speed >= sessionFastMps:
		return fast
	case speed != nil && *speed < sessionSlowMps, cur == 0:
		return slow
	}
	return cur
}

// sessionsWanted: Balanced, Precise and custom settings with a report interval up to 5 min.
func sessionsWanted(eff map[string]int) bool {
	return eff["locatorInterval"] <= sessionMaxInterval
}

func sessionCmd(disp int) map[string]any {
	return map[string]any{"_type": "cmd", "action": "setConfiguration", "configuration": map[string]any{
		"_type": "configuration", "monitoring": 2,
		"locatorDisplacement": disp, "locatorInterval": sessionIntervalSecs,
	}}
}

func startSession(st *store.BurstState, now int64, lat, lon, acc float64) {
	st.SessionSince = &now
	st.SessLat, st.SessLon, st.SessAcc = lat, lon, acc
	st.SessStartLat, st.SessStartLon, st.SessFar = lat, lon, 0
	if acc < 0 || acc > burstGoodAccM {
		st.SessFar = -1 // started from a Wi-Fi/cell fix: the first GPS fix becomes the start
	}
	st.SessMovingAt, st.SessLastAt = now, now
	st.SessCount++
}

// endSession closes a session, counting GPS time up to its last Move-mode report.
func endSession(st *store.BurstState, now int64, gap int64) {
	if st.SessionSince == nil {
		return
	}
	st.SessSecs += max(st.SessLastAt-*st.SessionSince, 0)
	st.SessionSince, st.SessDisp = nil, 0
	st.LastAt = &now
	st.Still, st.NextAt = 0, now+gap
}

// burstGap is the minimum time between movement bursts: half the preset's report interval
// (Balanced 300 s → 150 s), 60 s to 15 min.
func burstGap(eff map[string]int) int64 {
	return int64(min(max(eff["locatorInterval"]/2, 60), 900))
}

// burstBudget is the daily GPS allowance in seconds: Balanced 20 min, Precise 40, Battery saver 10.
func burstBudget(eff map[string]int) int64 {
	iv := max(eff["locatorInterval"], 1)
	return int64(min(max(360000/iv, 600), 2400))
}

func burstBackoff(gap int64, still int) int64 {
	if still > 6 {
		still = 6
	}
	return min(gap<<still, burstBackoffMaxSecs)
}

// burstWanted reports whether the controller runs for this phone: an iPhone whose settings keep it
// in significant-changes mode (Live and custom Move settings already have GPS on).
func burstWanted(platform string, eff map[string]int) bool {
	return platform == otIOSPlatform && eff["monitoring"] == 1
}

func burstMaxSecs(reason string) int64 {
	if reason == "ping" {
		return burstMaxPingSecs
	}
	return burstMaxMoveSecs
}

func burstStartCmd() map[string]any {
	return map[string]any{"_type": "cmd", "action": "setConfiguration", "configuration": map[string]any{
		"_type": "configuration", "monitoring": 2,
		"locatorDisplacement": burstDisplacementM, "locatorInterval": burstIntervalSecs,
	}}
}

func burstEndCmd(eff map[string]int) map[string]any {
	return map[string]any{"_type": "cmd", "action": "setConfiguration", "configuration": map[string]any{
		"_type": "configuration", "monitoring": 1,
		"locatorDisplacement": eff["locatorDisplacement"], "locatorInterval": eff["locatorInterval"],
	}}
}

type burstResolve int

const (
	resolveNone      burstResolve = iota
	resolveSupersede              // a GPS fix arrived: pending points stay hidden
	resolveReveal                 // no fix: pending points are shown
)

// burstIn is what the controller knows about one report.
type burstIn struct {
	now, recordedAt int64
	mode            int     // OwnTracks "m": 1 significant, 2 move
	acc             float64 // < 0 = unknown
	speed           *float64
	trigger         string
	motion          []string // OwnTracks "motionactivities"
	anchored        bool     // pinned to a place by Wi-Fi
	pingPending     bool
	batteryLow      bool
	eff             map[string]int
	lat, lon        float64
	good            *store.Location // newest shown GPS-grade fix (nil = none)
}

// burstOut is what to do with the report and what to answer.
type burstOut struct {
	cmd     map[string]any
	pending bool // hide until the burst resolves
	snap    bool // pin to the last GPS fix (consistent with it, nothing better coming)
	hide    bool // hide for good (a GPS fix follows at the next report)
	oneShot bool // the fix answers the pending ping
	resolve burstResolve
}

// motionMoving / motionStill read OwnTracks' motionactivities (Core Motion, no GPS cost).
func motionMoving(m []string) bool {
	for _, a := range m {
		switch a {
		case "walking", "running", "cycling", "automotive":
			return true
		}
	}
	return false
}

func motionStill(m []string) bool {
	for _, a := range m {
		if a == "stationary" {
			return !motionMoving(m)
		}
	}
	return false
}

func endBurst(st *store.BurstState, now int64, result string) {
	elapsed := int64(0)
	if st.StartedAt != nil {
		elapsed = max(now-*st.StartedAt, 0)
	}
	st.StartedAt, st.Reason = nil, ""
	st.LastResult, st.LastAt, st.LastSecs = result, &now, &elapsed
	st.GPSSecs += elapsed
}

func startBurst(st *store.BurstState, now int64, reason string) {
	st.StartedAt, st.Reason = &now, reason
	st.Count++
}

// decideBurst is the controller (pure: reads in, updates st, returns what to do).
func decideBurst(in burstIn, st *store.BurstState) burstOut {
	var out burstOut
	now := in.now
	if day := now / 86400; st.Day != day {
		st.Day, st.Count, st.GPSSecs, st.SessSecs, st.SessCount = day, 0, 0, 0, 0
	}
	mode := in.mode
	st.LastMode = &mode
	if now-in.recordedAt > burstReplaySecs && in.trigger != "r" { // "r" answers now, with a cached fix
		return out
	}
	gap := burstGap(in.eff)
	acc := in.acc
	if acc < 0 {
		acc = burstUnknownAccM
	}
	good := in.acc >= 0 && in.acc <= burstGoodAccM && now-in.recordedAt <= burstFreshSecs
	dist := math.Inf(1)
	goodAcc := burstGoodAccM
	if in.good != nil {
		dist = geoDistance(in.good.Lat, in.good.Lon, in.lat, in.lon)
		if in.good.AccuracyM != nil {
			goodAcc = *in.good.AccuracyM
		}
	}

	// A burst the phone never switched for: the response was lost, or the phone refuses remote
	// configuration. A Move-mode report ends every burst within burstMaxSecs, so a burst still open
	// this long never saw one. After burstIgnoredMax in a row bursts pause for a day (pending
	// points would only be delayed); any Move-mode report resets the count.
	if st.StartedAt != nil && mode != 2 && !good && !in.anchored && now-*st.StartedAt > burstStaleSecs {
		endBurst(st, now, "ignored")
		st.Ignored++
		st.NextAt = now + burstBackoff(gap, st.Ignored)
		if st.Ignored >= burstIgnoredMax {
			st.NextAt = now + burstIgnoredPause
		}
		out.resolve = resolveReveal
	}
	if mode == 2 {
		st.Ignored = 0
	}
	paused := st.Ignored >= burstIgnoredMax && now < st.NextAt
	sessionOK := sessionsWanted(in.eff) && !in.batteryLow && !in.anchored

	if st.SessionSince != nil && now-st.SessLastAt > sessionGapSecs {
		// The connection was lost. Only the time up to the last report counts as GPS time, or the gap
		// (hours) would use up the day's allowance.
		endSession(st, now, 0)
	}
	if st.SessionSince != nil {
		if mode != 2 {
			// The phone left Move mode by itself (adapt after 2 min still, downgrade, or by hand): the
			// session is over; this report is handled like any other below.
			endSession(st, now, gap)
		} else {
			return sessionReport(in, st, gap, good, acc, sessionOK)
		}
	}

	// On the place's Wi-Fi the phone is known to be at the place: as good as a GPS fix for a burst.
	located := good || in.anchored
	if mode == 2 || (st.StartedAt != nil && located) {
		if st.StartedAt == nil {
			// Move mode without a burst: the on-phone fall-back flipped back, or it was set by hand.
			// Hearth manages the mode (Live keeps GPS on): treat it as a burst and end it.
			startBurst(st, now, "move")
		}
		reason := st.Reason
		switch {
		case located:
			moved := in.good == nil || dist > max(burstMovedMinM, in.acc+goodAcc) ||
				(in.speed != nil && *in.speed >= 1) || motionMoving(in.motion)
			if moved {
				endBurst(st, now, "moved")
				st.Still, st.NextAt = 0, now+gap
				out.oneShot = in.pingPending
				out.resolve = resolveSupersede
				if sessionOK && st.SessSecs < sessionBudgetSecs {
					// Moving: keep GPS on, reporting like the Android app, until the phone stops.
					startSession(st, now, in.lat, in.lon, in.acc)
					st.SessDisp = sessionDisp(in.eff, 0, in.speed)
					out.cmd = sessionCmd(st.SessDisp)
					return out
				}
			} else {
				endBurst(st, now, "still")
				st.Still++
				st.NextAt = now + burstBackoff(gap, st.Still)
			}
			out.oneShot = in.pingPending
			out.resolve = resolveSupersede
			out.cmd = burstEndCmd(in.eff)
		case now-*st.StartedAt >= burstMaxSecs(reason):
			endBurst(st, now, "no_fix")
			st.Still++
			st.NextAt = now + burstBackoff(gap, st.Still)
			out.resolve = resolveReveal // this report is shown normally: it is the best there is
			out.cmd = burstEndCmd(in.eff)
		default:
			out.pending = true
			if mode != 2 && now-*st.StartedAt >= burstResendSecs {
				out.cmd = burstStartCmd()
			}
		}
		return out
	}
	if st.StartedAt != nil { // requested, the phone has not switched yet
		out.pending = true
		if now-*st.StartedAt >= burstResendSecs {
			out.cmd = burstStartCmd()
		}
		return out
	}
	// A GPS-grade fix in significant mode (iOS shares GPS that another app has on) that shows
	// movement: no burst needed, keep GPS on while moving straight away. Without this a phone whose
	// reports are all accurate never gets the session's distance and reports only on iOS's sparse
	// region and significant-change events.
	if mode == 1 && good && !in.anchored && !paused && sessionOK && st.SessSecs < sessionBudgetSecs &&
		(in.good == nil || dist > max(burstMovedMinM, in.acc+goodAcc) || (in.speed != nil && *in.speed >= 1) || motionMoving(in.motion)) {
		startSession(st, now, in.lat, in.lon, in.acc)
		st.Still = 0
		st.SessDisp = sessionDisp(in.eff, 0, in.speed)
		out.cmd = sessionCmd(st.SessDisp)
		out.oneShot = in.pingPending
		return out
	}
	if mode != 1 || good || in.anchored {
		return out
	}

	// Evidence of movement. Clearly elsewhere (or Core Motion moving, or no GPS fix known) bursts
	// regardless of the back-off; a fix that is merely outside the last one's circle, or a region
	// event (C follow-region exit, c place region, v visit), waits for it: indoor noise backs off.
	consistent := in.good != nil && dist <= acc+goodAcc+burstConsistMarginM
	elsewhere := in.good == nil || dist > acc+goodAcc+burstElsewhereM || motionMoving(in.motion)
	weak := !consistent || ((in.trigger == "C" || in.trigger == "c" || in.trigger == "v") && !motionStill(in.motion))
	gapOK := st.LastAt == nil || now-*st.LastAt >= gap
	budgetOK := st.GPSSecs < burstBudget(in.eff)
	pingOK := st.LastAt == nil || st.LastResult != "no_fix" || now-*st.LastAt >= burstPingRetrySecs
	switch {
	case paused:
		// the phone does not act on commands: show reports as they are (pinned when consistent)
		out.snap = consistent
		return out
	case in.pingPending && pingOK:
		startBurst(st, now, "ping")
	case !in.batteryLow && budgetOK && gapOK && (elsewhere || (weak && now >= st.NextAt)):
		startBurst(st, now, "move")
	default:
		switch {
		case consistent:
			out.snap = true
		case !gapOK && budgetOK && !in.batteryLow:
			out.hide = true // moving between bursts: the next report after the gap brings a GPS fix
		}
		return out
	}
	out.pending = true
	out.cmd = burstStartCmd()
	return out
}

// sessionReport handles a Move-mode report during a session: confirm movement, hide poor fixes, end
// the session when the phone has stopped (or the limits say so).
func sessionReport(in burstIn, st *store.BurstState, gap int64, good bool, acc float64, sessionOK bool) burstOut {
	var out burstOut
	now := in.now
	st.SessLastAt = now
	if good {
		d := geoDistance(st.SessLat, st.SessLon, in.lat, in.lon)
		if d > max(sessionMinMoveM, acc+st.SessAcc) || (motionMoving(in.motion) && in.speed != nil && *in.speed >= 1) {
			st.SessLat, st.SessLon, st.SessAcc, st.SessMovingAt = in.lat, in.lon, acc, now
		}
		out.oneShot = in.pingPending
	} else if acc > sessionPoorAccM && !in.anchored {
		out.hide = true
	}
	still := now - st.SessMovingAt
	stopped := still >= sessionStopSecs || (motionStill(in.motion) && still >= sessionStillStopSecs)
	overBudget := st.SessSecs+now-*st.SessionSince >= sessionBudgetSecs
	if stopped || overBudget || !sessionOK && !in.anchored || in.anchored && still >= sessionStillStopSecs {
		endSession(st, now, gap)
		out.cmd = burstEndCmd(in.eff)
	} else if d := sessionDisp(in.eff, st.SessDisp, in.speed); d != st.SessDisp {
		st.SessDisp = d
		out.cmd = sessionCmd(d)
	}
	return out
}

// iosBurst runs the controller for one OwnTracks location report and applies its verdict to p.
// It returns the command to append to the response (nil = none) and whether to resolve pending
// points. Not called for throttled posts. While sharing is paused it only ends a running burst.
func (s *Server) iosBurst(ctx context.Context, a *store.OwnTracksAuth, in *ownTracksIn, p *store.Location, paused bool, now int64) (map[string]any, burstResolve) {
	row, err := s.store.GetOwnTracksSettingsByDevice(ctx, a.DeviceID)
	if err != nil {
		return nil, resolveNone
	}
	eff := s.loadOTSettings(ctx, row, now).effective
	if row.Platform != otIOSPlatform {
		return nil, resolveNone
	}
	defer s.lockUser(a.UserID)() // one report at a time per member: read-modify-write of the state
	st, err := s.store.GetBurstState(ctx, a.DeviceID)
	if err != nil {
		return nil, resolveNone
	}
	if !burstWanted(row.Platform, eff) || in.M == nil {
		if st.StartedAt != nil || st.SessionSince != nil { // settings changed (e.g. to Live): the full config decides
			st.StartedAt, st.Reason = nil, ""
			endSession(st, now, 0)
			_ = s.store.SaveBurstState(ctx, a.DeviceID, st)
		}
		return nil, resolveNone
	}
	if paused {
		if st.StartedAt == nil && st.SessionSince == nil && *in.M != 2 {
			return nil, resolveNone
		}
		endSession(st, now, 0)
		endBurst(st, now, "no_fix")
		m := *in.M
		st.LastMode = &m
		_ = s.store.SaveBurstState(ctx, a.DeviceID, st)
		return burstEndCmd(eff), resolveReveal
	}
	bi := burstIn{
		now: now, recordedAt: p.RecordedAt, mode: *in.M, acc: -1, speed: p.SpeedMps, trigger: in.T,
		motion: in.Motion, anchored: p.AnchorPlaceID != "", eff: eff, lat: p.Lat, lon: p.Lon,
	}
	if p.AccuracyM != nil {
		bi.acc = *p.AccuracyM
	}
	if _, err := s.store.PendingPing(ctx, a.UserID, now); err == nil {
		bi.pingPending = true
	}
	if p.BatteryPct != nil && (p.BatteryCharging == nil || !*p.BatteryCharging) && *p.BatteryPct < int64(eff["downgrade"]) {
		bi.batteryLow = true
	}
	if g, err := s.store.GetLastGoodLocation(ctx, a.UserID, burstGoodAccM); err == nil {
		bi.good = g
	}
	out := decideBurst(bi, st)
	if err := s.store.SaveBurstState(ctx, a.DeviceID, st); err != nil {
		return nil, resolveNone
	}
	// A GPS-grade fix is always shown, however late it arrives (OwnTracks uploads queued reports
	// minutes or hours later): only the freshness test for ending a burst depends on its age.
	accurate := p.AccuracyM != nil && *p.AccuracyM <= burstGoodAccM && p.AnchorPlaceID == ""
	switch {
	case p.Coarse: // too inaccurate to show whatever the burst does (the server-side threshold)
	case accurate:
	case out.pending:
		p.Pending = true
	case out.hide:
		p.Coarse = true
	case out.snap:
		lat, lon := p.Lat, p.Lon
		p.RawLat, p.RawLon = &lat, &lon
		p.Lat, p.Lon, p.AccuracyM = bi.good.Lat, bi.good.Lon, bi.good.AccuracyM
		p.Stationary = !motionMoving(in.Motion)
	}
	if out.oneShot {
		p.Source = "one_shot"
	}
	return out.cmd, out.resolve
}

// RunPendingSweeper shows points that waited for a burst whose phone went quiet (no report for
// pendingRevealSecs), once a minute until ctx ends.
func (s *Server) RunPendingSweeper(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sweepPending(ctx)
		}
	}
}

func (s *Server) sweepPending(ctx context.Context) {
	users, err := s.store.RevealStalePending(ctx, s.now().Unix()-pendingRevealSecs)
	if err != nil {
		s.log.Warn("pending sweep failed", "err", err)
		return
	}
	for _, uid := range users {
		s.broadcastMemberSummary(ctx, "", uid)
	}
}
