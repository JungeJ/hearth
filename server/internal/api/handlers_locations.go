package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/JungeJ/hearth/server/internal/geo"
	"github.com/JungeJ/hearth/server/internal/store"
)

var validSources = map[string]bool{
	"slc": true, "visit": true, "geofence": true, "trip": true, "one_shot": true,
	"foreground": true, "heartbeat": true, "web": true,
}

func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request) {
	uid := userIDFrom(r.Context())
	if !s.ingestLimiter.allow(uid, s.now()) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many location batches")
		return
	}
	var req locationBatchDTO
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.Points) == 0 || len(req.Points) > 200 {
		writeErr(w, http.StatusBadRequest, "bad_request", "points must contain 1-200 items")
		return
	}
	now := s.now().Unix()
	points := make([]store.Location, 0, len(req.Points))
	for _, p := range req.Points {
		if p.Lat < -90 || p.Lat > 90 || p.Lon < -180 || p.Lon > 180 {
			writeErr(w, http.StatusBadRequest, "bad_request", "invalid coordinates")
			return
		}
		if p.AccuracyM != nil && (*p.AccuracyM < 0 || *p.AccuracyM > 5000) {
			writeErr(w, http.StatusBadRequest, "bad_request", "accuracy_m out of range")
			return
		}
		if p.RecordedAt < minRecordedAt || p.IdempotencyKey == "" || len(p.IdempotencyKey) > 120 {
			writeErr(w, http.StatusBadRequest, "bad_request", "recorded_at (not before 2020) and idempotency_key are required")
			return
		}
		if !validSources[p.Source] {
			writeErr(w, http.StatusBadRequest, "bad_request", "invalid source")
			return
		}
		// Clamp only the future side: an offline queue is replayed with the original (older)
		// timestamps and rewriting those to "now" would corrupt the history.
		if p.RecordedAt-now > 900 {
			p.RecordedAt = now
		}
		points = append(points, store.Location{
			Lat: p.Lat, Lon: p.Lon, AccuracyM: p.AccuracyM, SpeedMps: cleanSpeed(p.SpeedMps), HeadingDeg: cleanHeading(p.HeadingDeg),
			AltitudeM: cleanAltitude(p.AltitudeM), BatteryPct: cleanBattery(p.BatteryPct), BatteryCharging: p.BatteryCharging,
			RecordedAt: p.RecordedAt, ServerAt: now, Source: p.Source, Stationary: p.Stationary,
			IdempotencyKey: p.IdempotencyKey,
		})
	}
	accepted, deduped := len(points), 0
	if !s.sharingPaused(r.Context(), uid) { // paused: acknowledge and drop, like the OwnTracks path
		var err error
		if accepted, deduped, err = s.ingestPoints(r.Context(), uid, points); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "db error")
			return
		}
	}
	_, pingErr := s.store.PendingPing(r.Context(), uid, now)
	writeJSON(w, http.StatusOK, ingestResponseDTO{Accepted: accepted, Deduped: deduped, PingRequested: pingErr == nil})
}

// minRecordedAt is the oldest timestamp accepted from a phone (a bogus 1970 tst is a bug, not data).
const minRecordedAt = 1577836800 // 2020-01-01T00:00:00Z

// Numeric bounds. Out-of-range optional values are dropped (stored as unknown), not rejected,
// so one bad sensor reading does not lose the point.
func cleanBattery(v *int64) *int64 {
	if v == nil || *v < 0 || *v > 100 {
		return nil
	}
	return v
}

func cleanSpeed(v *float64) *float64 { // m/s
	if v == nil || *v < 0 || *v > 150 || *v != *v {
		return nil
	}
	return v
}

func cleanHeading(v *float64) *float64 {
	if v == nil || *v < 0 || *v > 360 || *v != *v {
		return nil
	}
	return v
}

func cleanAltitude(v *float64) *float64 {
	if v == nil || *v < -500 || *v > 9000 || *v != *v {
		return nil
	}
	return v
}

// lockUser serialises ingest per user (the member-state read-modify-write must not interleave) and
// returns the unlock function.
func (s *Server) lockUser(uid string) func() {
	v, _ := s.userLocks.LoadOrStore(uid, &sync.Mutex{})
	mu := v.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// effectPlan is what the newest point of a batch causes; eff commits with the points, the rest
// (broadcasts, push, Wi-Fi sighting, device battery) runs after the commit.
type effectPlan struct {
	eff          *store.PointEffects
	familyID     string
	placeEvents  []wsPlaceEvent
	sightPlace   string
	last         *store.Location
	batteryCharg *bool
}

// ingestPoints is the single ingest path shared by POST /locations and POST /owntracks:
// chronological insert with dedupe; the newest point's place events, feed entries and member state
// commit in the same transaction as the points, then everything is broadcast. Points must
// already be validated and clamped.
func (s *Server) ingestPoints(ctx context.Context, uid string, points []store.Location) (accepted, deduped int, err error) {
	if len(points) == 0 {
		return 0, 0, nil
	}
	defer s.lockUser(uid)()
	sort.Slice(points, func(i, j int) bool { return points[i].RecordedAt < points[j].RecordedAt })

	// Battery before this batch (device row first, then history fallback).
	var prevBattery *int64
	if dev, err := s.store.GetLatestDevice(ctx, uid); err == nil && dev.LastBatteryPct != nil {
		prevBattery = dev.LastBatteryPct
	} else if b, err := s.store.GetLastBattery(ctx, uid); err == nil {
		prevBattery = b
	}

	// Effects only for a point that becomes the member's newest; an older replayed batch must not
	// move the state backwards.
	var plan *effectPlan
	newest := points[len(points)-1]
	if existing, err := s.store.GetLastLocation(ctx, uid); err != nil || newest.RecordedAt >= existing.RecordedAt {
		plan = s.planEffects(ctx, uid, &newest, prevBattery)
	}
	var eff *store.PointEffects
	if plan != nil {
		eff = plan.eff
	}
	accepted, deduped, applied, err := s.store.InsertLocationsWithEffects(ctx, uid, points, eff)
	if err != nil {
		return 0, 0, err
	}
	if applied {
		s.afterCommit(ctx, uid, plan)
	}
	if accepted > 0 {
		s.broadcastMemberSummary(ctx, "", uid)
	}
	return accepted, deduped, nil
}

// planEffects evaluates places, state and notifications for the newest point (no writes).
func (s *Server) planEffects(ctx context.Context, uid string, last *store.Location, prevBattery *int64) *effectPlan {
	ms, _, err := s.store.ListMemberships(ctx, uid)
	if err != nil || len(ms) == 0 {
		return nil
	}
	primary := ms[0].FamilyID
	places, _ := s.store.ListPlaces(ctx, primary)
	places = placesFor(places, uid) // a place restricted to other members never applies to this one
	gp := make([]geo.Place, 0, len(places))
	for _, p := range places {
		gp = append(gp, geo.Place{ID: p.ID, Lat: p.Lat, Lon: p.Lon, RadiusM: float64(p.RadiusM)})
	}
	st, err := s.store.GetMemberState(ctx, uid)
	if err != nil {
		st = &store.MemberState{UserID: uid}
	}
	cur := ""
	if st.CurrentPlaceID != nil {
		cur = *st.CurrentPlaceID
	}
	acc := 50.0 // unknown accuracy (missing or 0) is treated conservatively
	if last.AccuracyM != nil && *last.AccuracyM > 0 {
		acc = *last.AccuracyM
	}
	transitions, newPlace := geo.EvaluateWithWifi(cur, gp, last.Lat, last.Lon, acc, last.AnchorPlaceID, s.offWifiOf(ctx, cur, last))
	now := s.now().Unix()
	displayName := "Someone"
	if u, _ := s.store.GetUser(ctx, uid); u != nil {
		displayName = u.DisplayName
	}

	plan := &effectPlan{eff: &store.PointEffects{}, familyID: primary, last: last}
	if last.WifiHash != "" {
		// Wi-Fi anchor suggestions, recorded after the commit. Inside a place: that place. Otherwise
		// (GPS wandering off is exactly what anchoring is for) the nearest place whose centre is within
		// max(250 m, 2.5 x radius) of the phone's own fix. Anchored points keep their anchor place.
		switch {
		case newPlace != "":
			plan.sightPlace = newPlace
		case last.AnchorPlaceID == "":
			plan.sightPlace = nearestPlaceForSighting(places, last)
		}
	}
	for _, tr := range transitions {
		plan.eff.PlaceEvents = append(plan.eff.PlaceEvents, &store.PlaceEvent{
			PlaceID: tr.PlaceID, UserID: uid, Kind: tr.Kind, OccurredAt: last.RecordedAt, Lat: last.Lat, Lon: last.Lon,
		})
		placeName := ""
		for _, p := range places {
			if p.ID == tr.PlaceID {
				placeName = p.Name
			}
		}
		kind, msg := "place_enter", displayName+" arrived at "+placeName
		if tr.Kind == "exit" {
			kind, msg = "place_exit", displayName+" left "+placeName
		}
		payload, _ := json.Marshal(map[string]any{"place_id": tr.PlaceID, "kind": tr.Kind})
		plan.eff.Notifications = append(plan.eff.Notifications, &store.Notification{
			FamilyID: primary, ActorUserID: &uid, Kind: kind, Message: msg, Payload: string(payload), CreatedAt: now,
		})
		plan.placeEvents = append(plan.placeEvents, wsPlaceEvent{
			Type: "place_event", MemberID: uid, PlaceID: tr.PlaceID, Kind: tr.Kind, OccurredAt: last.RecordedAt,
		})
	}

	state := "moving"
	if last.Stationary {
		state = "stationary"
	}
	var since *int64
	if last.Stationary {
		if st.StationarySince != nil {
			since = st.StationarySince
		} else {
			v := last.RecordedAt
			since = &v
		}
	}
	var placePtr *string
	if newPlace != "" {
		placePtr = &newPlace
	}
	plan.eff.State = &store.MemberState{UserID: uid, State: state, CurrentPlaceID: placePtr, StationarySince: since, UpdatedAt: now}

	if _, devErr := s.store.GetLatestDevice(ctx, uid); devErr != nil && prevBattery == nil {
		prevBattery = last.BatteryPct
	}
	charging := last.BatteryCharging != nil && *last.BatteryCharging
	if n := s.batteryLowNotification(ctx, uid, prevBattery, last.BatteryPct, charging, now); n != nil {
		plan.eff.Notifications = append(plan.eff.Notifications, n)
	}

	// First arrival fulfils a ping: an OwnTracks report (one_shot) or the browser fix (web).
	if last.Source == "one_shot" || last.Source == "web" {
		if _, err := s.store.PendingPing(ctx, uid, now); err == nil {
			plan.eff.FulfilPings = true
			plan.eff.Notifications = append(plan.eff.Notifications, &store.Notification{
				FamilyID: primary, ActorUserID: &uid, Kind: "ping_fulfilled", Message: displayName + " shared a fresh location",
				Payload: "{}", CreatedAt: now,
			})
		}
	}
	return plan
}

// nearestPlaceForSighting picks the place whose centre is nearest to the point's raw position and
// within max(250 m, 2.5 x radius); "" when none is.
func nearestPlaceForSighting(places []*store.Place, l *store.Location) string {
	lat, lon := l.Lat, l.Lon
	if l.RawLat != nil && l.RawLon != nil {
		lat, lon = *l.RawLat, *l.RawLon
	}
	best, bestD := "", math.MaxFloat64
	for _, p := range places {
		d := geo.Haversine(lat, lon, p.Lat, p.Lon)
		if d <= math.Max(250, 2.5*float64(p.RadiusM)) && d < bestD {
			best, bestD = p.ID, d
		}
	}
	return best
}

// afterCommit does the work that must only happen once the point and its effects are stored.
func (s *Server) afterCommit(ctx context.Context, uid string, p *effectPlan) {
	now := s.now().Unix()
	if p.sightPlace != "" {
		if err := s.store.RecordWifiSighting(ctx, p.sightPlace, uid, p.last.WifiHash, p.last.WifiSSID, p.last.RecordedAt); err != nil {
			s.log.Warn("ingest: wifi sighting", "err", err)
		}
		// Another access point of a network already anchored here (new mesh node, other band) is
		// picked up automatically.
		if _, err := s.store.ExtendWifiAnchor(ctx, p.sightPlace, uid, p.last.WifiHash, p.last.WifiSSID, now); err != nil {
			s.log.Warn("ingest: wifi anchor extend", "err", err)
		}
	}
	if err := s.store.SetDeviceBatteryFromPoints(ctx, uid, p.last.BatteryPct, p.last.BatteryCharging, now); err != nil {
		s.log.Warn("ingest: device battery", "err", err)
	}
	for _, ev := range p.placeEvents {
		s.hub.Broadcast(p.familyID, ev)
	}
	for _, n := range p.eff.Notifications {
		s.broadcastNotification(ctx, p.familyID, n)
	}
}

func (s *Server) sharedFamily(ctx context.Context, a, b string) (string, bool) {
	fams, err := s.store.SharedFamilies(ctx, a, b)
	if err != nil || len(fams) == 0 {
		return "", false
	}
	return fams[0], true
}

// batteryLowNotification returns a battery_low feed entry when the level crosses the family
// threshold downward while discharging, else nil.
func (s *Server) batteryLowNotification(ctx context.Context, uid string, prev, cur *int64, charging bool, now int64) *store.Notification {
	if prev == nil || cur == nil || charging || *cur >= *prev {
		return nil
	}
	ms, _, err := s.store.ListMemberships(ctx, uid)
	if err != nil || len(ms) == 0 {
		return nil
	}
	famID := ms[0].FamilyID
	fam, err := s.store.GetFamily(ctx, famID)
	if err != nil || fam.BatteryAlertPct <= 0 {
		return nil
	}
	t := fam.BatteryAlertPct
	if *prev <= t || *cur > t {
		return nil
	}
	u, _ := s.store.GetUser(ctx, uid)
	name := "Someone"
	if u != nil {
		name = u.DisplayName
	}
	msg := fmt.Sprintf("%s's phone battery is low (%d%%)", name, *cur)
	payload, _ := json.Marshal(map[string]any{"battery_pct": *cur})
	return &store.Notification{FamilyID: famID, ActorUserID: &uid, Kind: "battery_low", Message: msg,
		Payload: string(payload), CreatedAt: now}
}

// maybeBatteryLow stores and broadcasts the battery_low entry (heartbeat path, no location point).
func (s *Server) maybeBatteryLow(ctx context.Context, uid string, prev, cur *int64, charging bool) {
	n := s.batteryLowNotification(ctx, uid, prev, cur, charging, s.now().Unix())
	if n == nil {
		return
	}
	id, err := s.store.InsertNotification(ctx, n)
	if err != nil {
		s.log.Warn("battery notification", "err", err)
		return
	}
	n.ID = id
	s.broadcastNotification(ctx, n.FamilyID, n)
}

func (s *Server) handleMemberLocation(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	me := userIDFrom(r.Context())
	familyID := ""
	if uid != me {
		fid, ok := s.sharedFamily(r.Context(), me, uid)
		if !ok {
			writeErr(w, http.StatusNotFound, "not_found", "not found")
			return
		}
		familyID = fid
	} else {
		ms, _, err := s.store.ListMemberships(r.Context(), me)
		if err != nil || len(ms) == 0 {
			writeErr(w, http.StatusNotFound, "not_found", "not found")
			return
		}
		familyID = ms[0].FamilyID
	}
	u, err := s.store.GetUser(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	m, err := s.store.GetMembership(r.Context(), familyID, uid)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	requesterLast, _ := s.store.GetLastLocation(r.Context(), me)
	writeJSON(w, http.StatusOK, s.buildMemberSummary(r.Context(), me, familyID, u, m, requesterLast))
}

func (s *Server) handleMemberHistory(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	me := userIDFrom(r.Context())
	if uid != me {
		if _, ok := s.sharedFamily(r.Context(), me, uid); !ok {
			writeErr(w, http.StatusNotFound, "not_found", "not found")
			return
		}
	}
	from, to, ok := parseRange(w, r)
	if !ok {
		return
	}
	if uid != me && s.sharingPaused(r.Context(), uid) { // a paused member has no history for others
		writeJSON(w, http.StatusOK, historyDTO{Points: []locationDTO{}})
		return
	}
	maxPoints := 1000
	if v := r.URL.Query().Get("max_points"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 2000 {
			maxPoints = n
		}
	}
	pts, err := s.store.GetHistory(r.Context(), uid, from, to)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	samples := make([]geo.Sample, 0, len(pts))
	for _, p := range pts {
		acc := 50.0
		if p.AccuracyM != nil {
			acc = *p.AccuracyM
		}
		samples = append(samples, geo.Sample{Lat: p.Lat, Lon: p.Lon, AccuracyM: acc, RecordedAt: p.RecordedAt,
			SpeedMps: p.SpeedMps, BatteryPct: p.BatteryPct, BatteryCharging: p.BatteryCharging})
	}
	// Draw the route without Wi-Fi zigzags, spikes and standstill knots; raw points stay stored.
	reduced := geo.Downsample(geo.CleanTrack(samples), maxPoints)
	out := historyDTO{Points: make([]locationDTO, 0, len(reduced))}
	for _, p := range reduced {
		out.Points = append(out.Points, locationDTO{Lat: p.Lat, Lon: p.Lon, RecordedAt: p.RecordedAt, Source: "history",
			BatteryPct: p.BatteryPct, BatteryCharging: p.BatteryCharging})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMemberTimeline(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	me := userIDFrom(r.Context())
	familyID := ""
	if uid != me {
		fid, ok := s.sharedFamily(r.Context(), me, uid)
		if !ok {
			writeErr(w, http.StatusNotFound, "not_found", "not found")
			return
		}
		familyID = fid
	}
	if familyID == "" {
		ms, _, err := s.store.ListMemberships(r.Context(), me)
		if err != nil || len(ms) == 0 {
			writeErr(w, http.StatusNotFound, "not_found", "not found")
			return
		}
		familyID = ms[0].FamilyID
	}
	u, err := s.store.GetUser(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	date := r.URL.Query().Get("date")
	if date == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "date is required (YYYY-MM-DD)")
		return
	}
	start, end, err := dayBounds(date, u.TZ)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid date or timezone")
		return
	}
	if uid != me && s.sharingPaused(r.Context(), uid) {
		writeJSON(w, http.StatusOK, timelineDTO{Date: date, Blocks: []timelineBlockDTO{}})
		return
	}
	events, err := s.store.ListPlaceEventsForUser(r.Context(), uid, start-86400, end+86400)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	tl := make([]geo.TimelineEvent, 0, len(events))
	for _, e := range events {
		tl = append(tl, geo.TimelineEvent{PlaceID: e.PlaceID, Kind: e.Kind, At: e.OccurredAt})
	}
	places, _ := s.store.ListPlaces(r.Context(), familyID)
	byID := map[string]*store.Place{}
	for _, p := range places {
		byID[p.ID] = p
	}
	out := timelineDTO{Date: date, Blocks: []timelineBlockDTO{}}
	for _, b := range geo.BuildTimeline(start, end, tl) {
		blk := timelineBlockDTO{From: b.From, To: b.To, Dwell: b.To - b.From}
		if p, ok := byID[b.PlaceID]; ok {
			blk.Place = &placeLiteDTO{ID: p.ID, Name: p.Name, Icon: p.Icon}
		}
		out.Blocks = append(out.Blocks, blk)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMemberExport(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	me := userIDFrom(r.Context())
	if uid != me {
		if _, ok := s.sharedFamily(r.Context(), me, uid); !ok {
			writeErr(w, http.StatusNotFound, "not_found", "not found")
			return
		}
	}
	if uid != me && s.sharingPaused(r.Context(), uid) {
		writeErr(w, http.StatusForbidden, "forbidden", "this member has paused sharing")
		return
	}
	format := r.URL.Query().Get("format")
	if format != "json" {
		format = "gpx"
	}
	now := s.now().Unix()
	from, to := now-30*86400, now+1 // `to` is exclusive
	if r.URL.Query().Get("from") != "" {
		f, t, ok := parseRange(w, r)
		if !ok {
			return
		}
		from, to = f, t
	}
	pts, err := s.store.GetHistory(r.Context(), uid, from, to)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	if format == "json" {
		out := historyDTO{Points: []locationDTO{}}
		for _, p := range pts {
			out.Points = append(out.Points, *toLocationDTO(p))
		}
		w.Header().Set("Content-Disposition", `attachment; filename="hearth-history.json"`)
		writeJSON(w, http.StatusOK, out)
		return
	}
	w.Header().Set("Content-Type", "application/gpx+xml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="hearth-history.gpx"`)
	_, _ = w.Write([]byte(buildGPX(pts)))
}

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	me := userIDFrom(r.Context())
	familyID, ok := s.sharedFamily(r.Context(), me, uid)
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if uid == me {
		writeErr(w, http.StatusBadRequest, "bad_request", "cannot ping yourself")
		return
	}
	now := s.now().Unix()
	hasPush := false
	if n, err := s.store.CountPushSubscriptions(r.Context(), uid); err == nil && s.push != nil {
		hasPush = n > 0
	}
	// Nothing to ask when the member paused sharing or their location is already fresh.
	if m, err := s.store.GetMembership(r.Context(), familyID, uid); err == nil && m.SharingPaused {
		writeJSON(w, http.StatusOK, pingResultDTO{Status: "paused", TargetHasPush: hasPush})
		return
	}
	if last, err := s.store.GetLastLocation(r.Context(), uid); err == nil && now-last.RecordedAt < pingFreshSeconds {
		writeJSON(w, http.StatusOK, pingResultDTO{Status: "fresh", TargetHasPush: hasPush})
		return
	}
	if !s.pingLimiter.allow(uid+"|"+me, s.now()) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "ping rate limited (6 per 10 minutes)")
		return
	}
	// A ping that is still open is reused: no second command, no second notification.
	if p, err := s.store.PendingPing(r.Context(), uid, now); err == nil && p.RequestedBy == me {
		writeJSON(w, http.StatusAccepted, pingResultDTO{Status: "accepted", PingID: &p.ID, ExpiresAt: &p.ExpiresAt, TargetHasPush: hasPush})
		return
	}
	ping := &store.PingRequest{TargetUserID: uid, RequestedBy: me, CreatedAt: now, ExpiresAt: now + pingTTLSeconds}
	if err := s.store.InsertPing(r.Context(), ping); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	msg := "Someone asks where you are"
	if u, err := s.store.GetUser(r.Context(), me); err == nil {
		msg = u.DisplayName + " asks where you are"
	}
	payload, _ := json.Marshal(map[string]any{"ping_id": ping.ID, "target_user_id": uid})
	if id, err := s.store.InsertNotification(r.Context(), &store.Notification{
		FamilyID: familyID, ActorUserID: &me, Kind: "ping_request", Message: msg,
		Payload: string(payload), CreatedAt: now,
	}); err == nil {
		if row, err := s.store.GetNotification(r.Context(), id); err == nil {
			s.broadcastNotification(r.Context(), familyID, row)
		}
	}
	writeJSON(w, http.StatusAccepted, pingResultDTO{Status: "accepted", PingID: &ping.ID, ExpiresAt: &ping.ExpiresAt, TargetHasPush: hasPush})
}

func buildGPX(points []*store.Location) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<gpx version="1.1" creator="Hearth" xmlns="http://www.topografix.com/GPX/1/1"><trk><name>Hearth history</name><trkseg>`)
	for _, p := range points {
		b.WriteString(fmt.Sprintf(`<trkpt lat="%.6f" lon="%.6f"><time>%s</time></trkpt>`,
			p.Lat, p.Lon, timeRFC3339(p.RecordedAt)))
	}
	b.WriteString(`</trkseg></trk></gpx>`)
	return b.String()
}

// offWifiOf returns the "this point is not on place P's Wi-Fi" predicate for geo.EvaluateWithWifi. It
// only ever flags the member's current place, and only when that place has Wi-Fi anchors and the point
// shows another network (a hash that is not one of them) or mobile data (OwnTracks conn "m"). A point
// without Wi-Fi information keeps the plain exit rule. Anchored points are handled before this applies.
func (s *Server) offWifiOf(ctx context.Context, cur string, last *store.Location) func(string) bool {
	if cur == "" || last.AnchorPlaceID != "" || (last.WifiHash == "" && last.Conn != "m") {
		return nil
	}
	anchors, err := s.store.ListPlaceWifi(ctx, cur)
	if err != nil || len(anchors) == 0 {
		return nil
	}
	for _, a := range anchors {
		if a.BSSIDHash == last.WifiHash {
			return nil
		}
	}
	return func(id string) bool { return id == cur }
}
