package api

import (
	"context"
	"time"

	"github.com/JungeJ/hearth/server/internal/store"
)

// Android "GPS while moving": a reportLocation chain (docs/owntracks-notes.md §7c).
//
// OwnTracks on Android asks the fused provider for balanced-power fixes in significant mode, and
// since Android 16 that never uses GNSS (OwnTracks #2155): a walk gives a few Wi-Fi/cell-tower
// points minutes apart. Move mode would turn GNSS on, but the Android app has no on-phone fall-back
// (iOS has adapt and downgrade): if the phone lost its connection mid-trip, the server could never
// switch it back and GPS would stay on until it reconnected.
//
// So the phone stays in significant mode and the server asks for single fixes instead: when a report
// shows movement, the response carries cmd reportLocation, which OwnTracks answers with ONE
// high-accuracy fix (getCurrentLocation, at most 5 s old, then GPS is released) posted with t:"r";
// that post's response asks for the next one, held so the points come every ~7 s on foot and
// every ~4 s on a bike or in a car (chainHoldFor: shorter the faster the last fix moved). The
// chain ends when the reports show no movement for 2 minutes, or, after a real trip that stopped away
// from the member's places, lingers with a slow fix every ~15 s for up to 10 minutes (chainLinger*):
// without it the way back from a short stop is drawn as one straight line, because the phone's
// significant mode reports nothing for the first part. Leaving a place's Wi-Fi (mobile data or
// another network at a place with Wi-Fi anchors) also starts a chain, so the trip is caught at the
// door instead of hundreds of metres later. It cannot outlive the connection: a
// post that gets no response never asks for another fix, so GPS stops by itself within seconds.
// Same presets as the iPhone sessions (Balanced, Precise, custom up to 5 min; not Battery saver).

const (
	chainHoldDefault = 5 * time.Second // the reply is held at most this long (OwnTracks' OkHttp read timeout is 10 s)
	chainHoldMin     = 1 * time.Second // ...and at least this long
	chainSpacingM    = 20.0            // at speed, aim for a fix about every this many metres...
	chainFixSecs     = 3.0             // ...counting this long for the phone to get the fix and post it
	chainFreshSecs   = 60              // a chain answer older than this (an offline replay) does not continue it
	chainLostSecs    = 120             // no chain answer for this long: the chain broke (connection lost)
	chainBackoffBase = 150             // a chain that found no movement: no new one for 150 s, doubling
	chainStartM      = 150.0           // a significant-mode report this far from the last GPS fix starts a chain
	chainTripM       = 150.0           // a chain whose GPS fixes never got this far from its start was drift
	chainProgressM   = 10.0            // ...and before that, only this much farther from the start is movement
	chainLingerSecs  = 600             // after a real trip stopped away from places: keep checking this long...
	chainLingerHold  = 7 * time.Second // ...with this hold (a fix about every 15 s; with network and processing it must stay well under OkHttp's 10 s read timeout)
)

// Departures. Between trips the phone looks at most once per locatorInterval (5 min in Balanced), so
// trips would begin a kilometre late by bike and several by car. OwnTracks'
// motion sensor (otMotionFeature) posts one GPS fix with t:"m" when the phone starts to move; away
// from a place's Wi-Fi that starts a chain. The app sends at most one such report per locatorInterval,
// so walking about just before leaving would use it up: while the phone is being carried (a motion
// report in the last watchCalmSecs) it gets a locatorInterval of watchIntervalSecs, which bounds the
// gap whatever the sensor does. A phone lying still keeps the normal interval and costs nothing extra.
const (
	watchIntervalSecs = 60  // locatorInterval while the phone is being carried
	watchCalmSecs     = 600 // no motion report or trip for this long: back to the normal interval
	watchResets       = 2   // the normal interval is sent this many times (an answer may be lost)
	chainAskWaitSecs  = 25  // a chain's fix may take this long; extra reports meanwhile ask for no other
)

// Move phase. The chain's single fixes come every ~9 s at best (the phone needs most of that for a
// fresh fix) and each is a new start for the GPS, so neighbours scatter by 20-40 m: a bike route drew
// as zigzags. Once a chain has found a real trip (chainTripM from its start) and the phone is moving,
// the server switches OwnTracks to Move mode (continuous GPS, a fix every moveFast/moveSlowSecs, no
// distance filter) and back to Significant mode as soon as the trip stops or any limit applies.
// OwnTracks on Android has no fall-back of its own, so the server reconciles: every fresh post says
// which mode the phone is in (m); one recorded after the last mode command that shows the wrong mode
// gets the command again (repeating it is a no-op on the phone), until a newer post confirms it.
//   - Only phones that send m get Move mode; the switch must be confirmed within moveConfirmSecs, else
//     the trip continues as a chain (and the phone is told Significant mode, to be sure).
//   - After a Move phase the server keeps "Significant" pending (MoveRevertAt) until a newer fresh
//     post shows m != 2, whatever happens meanwhile (pause, preset change, lost answers).
//   - Queued posts (stale) and fixes recorded before the command never count as confirmation.
//   - A phone in (or maybe still in) a requested Move mode that goes silent for moveLostSecs gets one
//     push alert; the first post that gets through switches it back.
//   - Responses carrying a mode command are never held (the hold sits near OkHttp's read timeout).
const (
	moveFastSecs    = 3   // moveModeLocatorInterval on a bike or in a car (~15 m at 5 m/s)
	moveSlowSecs    = 5   // ...on foot
	moveFastMps     = 2.5 // speed from which the fast interval applies (it never slows down within a trip)
	moveConfirmSecs = 30  // a Move-mode request not confirmed by a post (m = 2) this soon: the phone did not switch
	moveRestartSecs = 60  // after a Move phase ended, the next one starts at the earliest this much later
	moveLostSecs    = 300 // no post for this long in a requested Move mode: push alert to the member
)

// chainOut is the verdict for one Android report.
type chainOut struct {
	ask      bool           // answer with reportLocation (after the hold)
	linger   bool           // ...the slow linger hold
	cmd      map[string]any // setConfiguration to append (nil = none)
	moveIv   int            // > 0: Move mode is (being) requested with this interval
	interval int            // locatorInterval to send (0 = none)
}

func moveStartCmd(iv int) map[string]any {
	return map[string]any{"_type": "cmd", "action": "setConfiguration", "configuration": map[string]any{
		"_type": "configuration", "monitoring": 2, "moveModeLocatorInterval": iv,
	}}
}

func moveEndCmd(eff map[string]int) map[string]any {
	iv := eff["moveModeLocatorInterval"]
	if iv <= 0 {
		iv = otDefaults["moveModeLocatorInterval"]
	}
	return map[string]any{"_type": "cmd", "action": "setConfiguration", "configuration": map[string]any{
		"_type": "configuration", "monitoring": 1, "moveModeLocatorInterval": iv,
	}}
}

func moveIvFor(speed *float64) int {
	if speed != nil && *speed >= moveFastMps {
		return moveFastSecs
	}
	return moveSlowSecs
}

// decideAndroid runs the chain and the move phase on top of it (pure: reads in, updates st).
// in.chainOK = false (paused, or settings without chains) only ends what runs.
func decideAndroid(in chainIn, st *store.BurstState) chainOut {
	var out chainOut
	now := in.now
	fresh := now-in.recordedAt <= chainFreshSecs
	sig := in.eff["monitoring"] == 1 // the settings want Significant mode (not Live)
	// The phone's mode counts only from fresh posts recorded after the last mode command: queued
	// posts and fixes taken before the phone applied it carry the old mode. (Phone clock against
	// phone clock; if the phone's clock was set back, a fresh post a minute after the command counts.)
	// A reportLocation answer (t:"r") may carry the very fix of the post that got the command (the
	// phone reuses its latest fix, same time), but it is built after the command ran, so its mode is
	// current. (Queued posts go out in order, and no other answer is asked for while Move mode runs.)
	newer := fresh && in.mode != nil && (in.recordedAt > st.MoveCmdRec || now-st.MoveCmdAt > chainFreshSecs ||
		(in.answer && in.recordedAt >= st.MoveCmdRec && now > st.MoveCmdAt))
	if fresh && in.mode != nil {
		m := *in.mode
		st.LastMode = &m
	}
	if !sig {
		st.MoveRevertAt = nil // a Live preset wants Move mode; its own settings decide
	}
	send := func(cmd map[string]any) {
		out.cmd = cmd
		st.MoveCmdRec, st.MoveCmdAt = max(st.MoveCmdRec, in.recordedAt), now
	}
	// endMove ends a Move phase. Significant mode is sent with a reportLocation, so the phone posts one
	// fix that confirms it at once (else a phone standing still at a place would stay silent and the
	// mode could not be told from a lost answer). The member's own Manual/Quiet mode is left alone.
	endMove := func() {
		st.MoveSince, st.MoveOK, st.MoveEndAt = nil, false, now
		if sig && (st.LastMode == nil || *st.LastMode >= 1) {
			st.MoveRevertAt = &now
			send(moveEndCmd(in.eff))
			out.ask = true
		}
	}
	if !in.chainOK {
		if st.SessionSince != nil {
			endChain(st, now)
		}
		if st.MoveSince != nil {
			endMove()
		}
	} else {
		wasMove, hadSession := st.MoveSince != nil, st.SessionSince != nil
		out.ask = decideChain(in, st)
		if st.SessionSince != nil && (!hadSession || *st.SessionSince == now) {
			st.MoveIv, st.MoveEndLat, st.MoveEndLon = 0, nil, nil // a new trip: Move mode may be tried again
		}
		switch {
		case wasMove && st.SessionSince == nil: // the trip ended (place, lost, battery, budget)
			endMove()
		case !fresh: // a replayed point says nothing about now
			if st.MoveSince != nil && st.MoveOK {
				out.ask = false
			}
		default:
			moveStep(in, st, &out, newer, endMove, send)
		}
	}
	// Reconcile: the phone shows the wrong mode in a post newer than the last command.
	if out.cmd == nil && fresh && in.mode != nil && sig {
		switch {
		case st.MoveSince != nil && !st.MoveOK && *in.mode == 1:
			send(moveStartCmd(st.MoveIv)) // the start was lost (or is still on its way)
		case st.MoveSince == nil && st.MoveRevertAt != nil && *in.mode == 2:
			// Significant mode was lost (or is still on its way). Repeated with every such post for as
			// long as it takes: a phone that ignores it costs a few bytes per answer, while giving up
			// could leave GPS on for good.
			send(moveEndCmd(in.eff))
		}
	}
	if newer && st.MoveSince == nil && *in.mode != 2 {
		st.MoveRevertAt, st.MoveAlertAt = nil, nil // confirmed out of Move mode
	}
	if fresh && in.mode == nil {
		st.MoveRevertAt = nil // cannot be checked without m (such phones never get Move mode)
	}
	if st.MoveSince != nil {
		out.moveIv = st.MoveIv
	}
	// One fix at a time: a report that is not the chain's answer, while that answer is still on its
	// way, must not start a second loop of fixes next to it.
	if out.ask && out.cmd == nil && in.extra && now-st.AskAt < chainAskWaitSecs {
		out.ask = false
	}
	if out.ask {
		st.AskAt = now
	}
	return out
}

// moveStep is the move phase for a fresh report during a running chain.
func moveStep(in chainIn, st *store.BurstState, out *chainOut, newer bool, endMove func(), send func(map[string]any)) {
	now := in.now
	if newer {
		switch {
		case st.MoveSince != nil && *in.mode == 2:
			st.MoveOK = true
		case st.MoveSince != nil && (st.MoveOK || *in.mode < 1):
			// The phone left Move mode by itself (the member chose another mode): respect it for
			// this trip; the chain carries on.
			st.MoveSince, st.MoveOK, st.MoveIv, st.MoveEndAt = nil, false, -1, now
		case st.MoveSince == nil && st.MoveRevertAt == nil && *in.mode == 2:
			// Move mode the member chose by hand: no Move phase of ours (it would change their
			// interval and switch it off at the end), and no chain fixes needed.
			st.MoveIv = -1
			out.ask = false
		}
	}
	// Wi-Fi anchoring is not checked here: at the edge of a place's Wi-Fi it flickers while the member
	// still moves; the chain ends the trip once the phone has been still on it for a minute. After a
	// stop within a trip, a new phase needs real distance from where the last one ended (slow walking
	// or a crawling jam would otherwise switch modes every few minutes).
	farFromEnd := st.MoveEndLat == nil ||
		geoDistance(*st.MoveEndLat, *st.MoveEndLon, in.lat, in.lon)-max(in.acc, 0) >= chainTripM
	want := st.SessionSince != nil && st.SessFar >= chainTripM && now-st.SessMovingAt < sessionStopSecs &&
		!in.batteryLow && st.MoveIv >= 0 && in.mode != nil && now-st.MoveEndAt >= moveRestartSecs && farFromEnd
	switch {
	case want && st.MoveSince == nil:
		st.MoveSince, st.MoveOK, st.MoveAlertAt, st.MoveRevertAt = &now, false, nil, nil
		speed := in.speed
		if speed == nil && now > *st.SessionSince { // a Wi-Fi/cell fix: the trip's own pace so far
			v := st.SessFar / float64(now-*st.SessionSince)
			speed = &v
		}
		st.MoveIv = moveIvFor(speed)
		send(moveStartCmd(st.MoveIv))
		// out.ask stays: the chain carries on until the phone's posts show Move mode.
	case st.MoveSince != nil && st.MoveOK && (want || now-st.SessMovingAt < sessionStopSecs && !in.batteryLow):
		out.ask = false // the phone reports by itself now
		if iv := moveIvFor(in.speed); iv < st.MoveIv {
			st.MoveIv = iv
			send(moveStartCmd(iv))
		}
	case st.MoveSince != nil && !st.MoveOK && now-*st.MoveSince >= moveConfirmSecs:
		// Not confirmed: the phone did not switch (remote configuration off). Make sure it is in
		// Significant mode and stay with the chain for this trip.
		endMove()
		st.MoveIv = -1
	case st.MoveSince != nil && now-st.SessMovingAt >= sessionStopSecs:
		// Stopped within the trip (the chain lingers): remember where, for the restart distance.
		lat, lon := st.SessLat, st.SessLon
		endMove()
		st.MoveEndLat, st.MoveEndLon = &lat, &lon
	case st.MoveSince != nil && in.batteryLow:
		endMove()
	}
}

const otAndroidPlatform = "owntracks-android"

// chainWanted: Android phones in significant mode with a preset reporting at least every 5 min.
func chainWanted(platform string, eff map[string]int) bool {
	return platform == otAndroidPlatform && eff["monitoring"] == 1 && sessionsWanted(eff)
}

// chainIn is what the chain controller knows about one Android report.
type chainIn struct {
	now, recordedAt int64
	acc             float64 // < 0 = unknown
	speed           *float64
	lat, lon        float64
	anchored        bool // pinned to a place by Wi-Fi
	atPlace         bool // the member is at one of the family's places (server place state)
	leftWifi        bool // at a place with Wi-Fi anchors, this report shows mobile data or another network
	motion          bool // a motion-sensor report (t:"m"): the phone started to move
	extra           bool // neither an answer nor asked for: during a chain its own fix is still coming
	answer          bool // a reportLocation answer (t:"r"): asked for by the server, not a sign of leaving
	mode            *int // OwnTracks monitoring mode of the post ("m"; nil = not sent)
	eff             map[string]int
	chainOK         bool // chains run for this phone now (not paused, settings with chains)
	batteryLow      bool
	settingsSent    bool            // this answer also carries a full settings delivery
	good            *store.Location // newest shown GPS-grade fix (nil = none)
}

// endChain closes a chain; one that never confirmed movement backs the next start off.
func endChain(st *store.BurstState, now int64) {
	if st.SessionSince == nil {
		return
	}
	// Movement counts only if the fixes really went somewhere: indoors GPS drifts by tens of metres
	// (with spurious speed), which must not keep a phone that stands still asking for fixes.
	confirmed := st.SessMovingAt > *st.SessionSince && st.SessFar >= chainTripM
	still := st.Still
	endSession(st, now, 0)
	if confirmed {
		st.Still = 0
	} else {
		st.Still = min(still+1, 6)
		st.NextAt = now + min(int64(chainBackoffBase)<<(st.Still-1), burstBackoffMaxSecs)
	}
}

// decideChain is the controller (pure: reads in, updates st). true = ask for the next fix.
func decideChain(in chainIn, st *store.BurstState) bool {
	now := in.now
	if day := now / 86400; st.Day != day {
		st.Day, st.Count, st.GPSSecs, st.SessSecs, st.SessCount = day, 0, 0, 0, 0
	}
	fresh := now-in.recordedAt <= chainFreshSecs
	acc := in.acc
	if acc < 0 {
		acc = burstUnknownAccM
	}
	good := in.acc >= 0 && in.acc <= burstGoodAccM
	moving := in.speed != nil && *in.speed >= 1 && good

	if st.SessionSince != nil && now-st.SessLastAt > chainLostSecs {
		endChain(st, st.SessLastAt) // the chain broke (no response reached the phone): over
	}
	if st.SessionSince != nil {
		if !fresh {
			return false // a replayed point says nothing about now; the next fresh one decides
		}
		st.SessLastAt = now
		if good {
			d := geoDistance(st.SessLat, st.SessLon, in.lat, in.lon)
			if st.SessFar < 0 {
				st.SessStartLat, st.SessStartLon, st.SessFar = in.lat, in.lon, 0
			}
			prevFar := st.SessFar
			st.SessFar = max(st.SessFar, geoDistance(st.SessStartLat, st.SessStartLon, in.lat, in.lon)-acc)
			// Until the fixes are chainTripM from the start, only getting farther away counts as
			// movement: indoor GPS jumps back and forth (often with speed) but never gets anywhere.
			// After that only displacement counts: with fixes every few seconds (Move mode), indoor GPS
			// jitter with spurious speed would otherwise keep a parked phone "moving" for hours.
			movedNow := d > max(sessionMinMoveM, acc+st.SessAcc)
			if prevFar < chainTripM {
				movedNow = st.SessFar > prevFar+chainProgressM
			}
			switch {
			case movedNow:
				st.SessLat, st.SessLon, st.SessAcc, st.SessMovingAt = in.lat, in.lon, acc, now
			case st.SessAcc > burstGoodAccM:
				st.SessLat, st.SessLon, st.SessAcc = in.lat, in.lon, acc // first GPS fix: a better anchor
			}
		}
		still := now - st.SessMovingAt
		over := st.SessSecs+now-*st.SessionSince >= sessionBudgetSecs
		stop := int64(sessionStopSecs)
		if chainLingers(in, st) {
			stop = chainLingerSecs
		}
		if still >= stop || (in.anchored && still >= sessionStillStopSecs) || in.batteryLow || over {
			endChain(st, now)
			return false
		}
		return true
	}

	// The back-off (after chains that found no movement) yields only to a GPS fix with speed.
	// ... or, for a motion report, to a GPS fix that is really somewhere else.
	if !fresh || in.anchored || in.batteryLow || st.SessSecs >= sessionBudgetSecs {
		return false
	}
	far := false
	if in.good != nil {
		goodAcc := burstGoodAccM
		if in.good.AccuracyM != nil {
			goodAcc = *in.good.AccuracyM
		}
		far = geoDistance(in.good.Lat, in.good.Lon, in.lat, in.lon) > max(chainStartM, acc+goodAcc)
	}
	if now < st.NextAt && !moving && !(in.motion && good && far) {
		return false
	}
	if !moving && !far && in.good != nil && !in.motion && (!in.leftWifi || in.answer) {
		return false
	}
	startSession(st, now, in.lat, in.lon, acc)
	return true
}

// watchCmd sets only the phone's locatorInterval.
func watchCmd(secs int) map[string]any {
	return map[string]any{"_type": "cmd", "action": "setConfiguration", "configuration": map[string]any{
		"_type": "configuration", "locatorInterval": secs,
	}}
}

// watchStep decides the phone's locatorInterval after the chain ran: short while the phone is being
// carried, normal otherwise. 0 = nothing to send. Posts do not show the interval, so it is repeated
// (a no-op on the phone): the short one with every motion report, the normal one watchResets times.
func watchStep(in chainIn, st *store.BurstState) int {
	normal := in.eff["locatorInterval"]
	motion := in.motion && in.now-in.recordedAt <= chainFreshSecs
	if motion || (st.Watch > 0 && st.SessionSince != nil) {
		st.MotionAt = in.now // a trip counts as being carried
	}
	if in.chainOK && !in.batteryLow && normal > watchIntervalSecs && in.now-st.MotionAt < watchCalmSecs {
		if motion || in.settingsSent && st.Watch > 0 {
			st.Watch = watchResets
			return watchIntervalSecs
		}
		return 0
	}
	if st.Watch > 0 && normal > 0 {
		st.Watch--
		return normal
	}
	return 0
}

// markMoveRevert records that a settings delivery sent Significant mode to an Android phone that is
// (or was last seen) in Move mode (Live ended, a custom Move preset changed), so the reconcile repeats
// it until a newer post confirms it. postMode is the mode of the post that got the delivery (nil for
// non-location posts), recAt its recorded_at (0 = none).
func (s *Server) markMoveRevert(ctx context.Context, a *store.OwnTracksAuth, postMode *int, recAt, now int64) {
	if row, err := s.store.GetOwnTracksSettingsByDevice(ctx, a.DeviceID); err != nil || row.Platform != otAndroidPlatform {
		return
	}
	defer s.lockUser(a.UserID)()
	st, err := s.store.GetBurstState(ctx, a.DeviceID)
	if err != nil || st.MoveSince != nil {
		return
	}
	inMove := (postMode != nil && *postMode == 2) || (st.LastMode != nil && *st.LastMode == 2)
	if !inMove {
		return
	}
	st.MoveRevertAt = &now
	st.MoveCmdRec, st.MoveCmdAt = max(st.MoveCmdRec, recAt), now
	_ = s.store.SaveBurstState(ctx, a.DeviceID, st)
}

// moveIvOf is the Move-mode interval of a device's running Move phase (0 = none).
func (s *Server) moveIvOf(ctx context.Context, deviceID string) int {
	st, err := s.store.GetBurstState(ctx, deviceID)
	if err != nil || st.MoveSince == nil || st.MoveIv <= 0 {
		return 0
	}
	return st.MoveIv
}

// chainLingers: the chain found a real trip (its fixes got chainTripM from the start) and stopped
// away from the member's places, so a quick departure (a short stop) must not go unrecorded.
func chainLingers(in chainIn, st *store.BurstState) bool {
	return st.SessFar >= chainTripM && !in.atPlace && !in.anchored
}

// chainLingering: a running chain that has seen no movement for sessionStopSecs (only possible
// while chainLingers): the next fix can wait longer.
func chainLingering(st *store.BurstState, now int64) bool {
	return st.SessionSince != nil && now-st.SessMovingAt >= sessionStopSecs
}

// androidChain runs the chain controller (and its move phase) for one Android location report.
func (s *Server) androidChain(ctx context.Context, a *store.OwnTracksAuth, p *store.Location, trigger string, mode *int, paused bool, now int64) chainOut {
	row, err := s.store.GetOwnTracksSettingsByDevice(ctx, a.DeviceID)
	if err != nil || row.Platform != otAndroidPlatform {
		return chainOut{}
	}
	settings := s.loadOTSettings(ctx, row, now)
	eff := settings.effective
	defer s.lockUser(a.UserID)()
	st, err := s.store.GetBurstState(ctx, a.DeviceID)
	if err != nil {
		return chainOut{}
	}
	in := chainIn{
		now: now, recordedAt: p.RecordedAt, acc: -1, speed: p.SpeedMps, lat: p.Lat, lon: p.Lon,
		anchored: p.AnchorPlaceID != "", mode: mode, eff: eff, chainOK: !paused && chainWanted(row.Platform, eff),
		motion: trigger == "m", extra: trigger != "r", settingsSent: settings.pending(),
	}
	if p.AccuracyM != nil {
		in.acc = *p.AccuracyM
	}
	if p.BatteryPct != nil && (p.BatteryCharging == nil || !*p.BatteryCharging) && *p.BatteryPct < int64(eff["downgrade"]) {
		in.batteryLow = true
	}
	if g, err := s.store.GetLastGoodLocation(ctx, a.UserID, burstGoodAccM); err == nil {
		in.good = g
	}
	if ms, err := s.store.GetMemberState(ctx, a.UserID); err == nil && ms.CurrentPlaceID != nil {
		in.atPlace = true
		in.leftWifi = s.offWifiOf(ctx, *ms.CurrentPlaceID, p) != nil
	}
	in.answer = p.Source == "one_shot"
	if p.Source == "one_shot" { // t:"r": a chain answer is a ping answer only while a ping waits
		if _, err := s.store.PendingPing(ctx, a.UserID, now); err != nil {
			p.Source = "owntracks"
		}
	}
	out := decideAndroid(in, st)
	out.interval = watchStep(in, st)
	if err := s.store.SaveBurstState(ctx, a.DeviceID, st); err != nil {
		return chainOut{}
	}
	out.linger = out.ask && chainLingering(st, now)
	return out
}

// chainHoldFor is how long to hold the next reportLocation given the speed of the last GPS-grade
// fix (nil = unknown). With a fixed 5 s hold a bike gets a fix every 7–11 s, 35–55 m apart, so curves
// are drawn as zigzags. Faster movement gets a shorter hold, aiming at a fix every chainSpacingM; walking
// (and unknown speed) keeps the full hold, where 7 s is already ~10 m.
func chainHoldFor(maxHold time.Duration, speed *float64) time.Duration {
	if maxHold <= 0 || speed == nil || *speed <= 0 {
		return max(maxHold, 0)
	}
	secs := chainSpacingM / *speed - chainFixSecs
	hold := time.Duration(secs * float64(time.Second))
	return min(maxHold, max(chainHoldMin, hold))
}

// holdChain waits before the chain's next reportLocation goes out (or until the request ends).
// linger: the chain is only watching for a departure, so the slow chainLingerHold applies.
func (s *Server) holdChain(ctx context.Context, speed *float64, linger bool) {
	hold := chainHoldFor(s.chainHold, speed)
	if linger && s.chainHold > 0 {
		hold = chainLingerHold
	}
	if hold <= 0 {
		return
	}
	t := time.NewTimer(hold)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}
