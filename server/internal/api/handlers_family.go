package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/JungeJ/hearth/server/internal/geo"
	"github.com/JungeJ/hearth/server/internal/store"
)

func (s *Server) membership(w http.ResponseWriter, r *http.Request, familyID string) (*store.Membership, bool) {
	m, err := s.store.GetMembership(r.Context(), familyID, userIDFrom(r.Context()))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return nil, false
	}
	return m, true
}

func (s *Server) requireOwner(w http.ResponseWriter, r *http.Request, familyID string) (*store.Membership, bool) {
	m, ok := s.membership(w, r, familyID)
	if !ok {
		return nil, false
	}
	if m.Role != "owner" {
		writeErr(w, http.StatusForbidden, "forbidden", "owner only")
		return nil, false
	}
	return m, true
}

type createFamilyReq struct {
	Name string `json:"name"`
}

func (s *Server) handleCreateFamily(w http.ResponseWriter, r *http.Request) {
	var req createFamilyReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Name) == "" || len(req.Name) > 60 {
		writeErr(w, http.StatusBadRequest, "bad_request", "name is required (max 60 chars)")
		return
	}
	f := &store.Family{
		ID: newID(), Name: req.Name, RetentionDays: int64(s.cfg.RetentionDays),
		BatteryAlertPct: 15, CreatedAt: s.now().Unix(),
	}
	if err := s.store.CreateFamily(r.Context(), f, userIDFrom(r.Context())); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	writeJSON(w, http.StatusCreated, toFamilyDTO(f))
}

type updateFamilyReq struct {
	Name            *string `json:"name"`
	BatteryAlertPct *int64  `json:"battery_alert_pct"`
	RetentionDays   *int64  `json:"retention_days"`
}

// validRetention reports whether days is an allowed history retention (0 = keep everything).
func validRetention(days int64) bool {
	switch days {
	case 0, 7, 30, 90, 365:
		return true
	}
	return false
}

// shorter reports whether newDays keeps less history than oldDays.
func shorter(newDays, oldDays int64) bool {
	return newDays > 0 && (oldDays == 0 || newDays < oldDays)
}

func (s *Server) handleUpdateFamily(w http.ResponseWriter, r *http.Request) {
	familyID := r.PathValue("id")
	if _, ok := s.requireOwner(w, r, familyID); !ok {
		return
	}
	var req updateFamilyReq
	if !decodeJSON(w, r, &req) {
		return
	}
	f, err := s.store.GetFamily(r.Context(), familyID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if req.Name != nil {
		if strings.TrimSpace(*req.Name) == "" || len(*req.Name) > 60 {
			writeErr(w, http.StatusBadRequest, "bad_request", "invalid name")
			return
		}
		f.Name = *req.Name
	}
	if req.BatteryAlertPct != nil {
		if *req.BatteryAlertPct < 0 || *req.BatteryAlertPct > 100 {
			writeErr(w, http.StatusBadRequest, "bad_request", "battery_alert_pct must be 0-100")
			return
		}
		f.BatteryAlertPct = *req.BatteryAlertPct
	}
	prune := false
	if req.RetentionDays != nil {
		if !validRetention(*req.RetentionDays) {
			writeErr(w, http.StatusBadRequest, "bad_request", "retention_days must be 0, 7, 30, 90 or 365")
			return
		}
		prune = shorter(*req.RetentionDays, f.RetentionDays)
		f.RetentionDays = *req.RetentionDays
	}
	if err := s.store.UpdateFamily(r.Context(), f.ID, f.Name, f.BatteryAlertPct); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	if req.RetentionDays != nil {
		if err := s.store.SetRetention(r.Context(), f.ID, f.RetentionDays); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "db error")
			return
		}
	}
	if prune {
		// Older data goes right away; a failure is logged and the daily prune catches up.
		if _, err := s.store.Prune(r.Context(), s.now().Unix(), s.cfg.RetentionDays); err != nil {
			s.log.Warn("prune after retention change failed", "err", err)
		}
	}
	writeJSON(w, http.StatusOK, toFamilyDTO(f))
}

const inviteAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func newInviteCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	out := make([]byte, 8)
	for i := range out {
		out[i] = inviteAlphabet[int(b[i])%len(inviteAlphabet)]
	}
	return string(out)
}

func inviteHash(code string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return hex.EncodeToString(sum[:])
}

func (s *Server) handleInvite(w http.ResponseWriter, r *http.Request) {
	familyID := r.PathValue("id")
	if _, ok := s.requireOwner(w, r, familyID); !ok {
		return
	}
	code := newInviteCode()
	expires := s.now().Add(7 * 24 * time.Hour).Unix()
	if err := s.store.SetInvite(r.Context(), familyID, inviteHash(code), expires); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	writeJSON(w, http.StatusCreated, inviteDTO{InviteCode: code, ExpiresAt: expires})
}

type joinReq struct {
	InviteCode string `json:"invite_code"`
}

func (s *Server) handleJoinFamily(w http.ResponseWriter, r *http.Request) {
	var req joinReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if !s.joinLimiter.allow(s.clientIP(r)+"|"+userIDFrom(r.Context()), s.now()) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.InviteCode))
	if len(code) != 8 {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid invite code")
		return
	}
	f, err := s.store.GetFamilyByInviteHash(r.Context(), inviteHash(code), s.now().Unix())
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "invite invalid or expired")
		return
	}
	uid := userIDFrom(r.Context())
	if _, err := s.store.GetMembership(r.Context(), f.ID, uid); err == nil {
		writeErr(w, http.StatusConflict, "conflict", "already a member")
		return
	}
	if err := s.store.AddMember(r.Context(), f.ID, uid, "member", s.now().Unix()); err != nil {
		if storeErr(w, err) {
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	_ = s.store.ClearInvite(r.Context(), f.ID)
	if u, err := s.store.GetUser(r.Context(), uid); err == nil {
		msg := u.DisplayName + " joined the family"
		if id, err := s.store.InsertNotification(r.Context(), &store.Notification{
			FamilyID: f.ID, ActorUserID: &uid, Kind: "join", Message: msg, Payload: "{}", CreatedAt: s.now().Unix(),
		}); err == nil {
			if row, err := s.store.GetNotification(r.Context(), id); err == nil {
				s.broadcastNotification(r.Context(), f.ID, row)
			}
		}
	}
	writeJSON(w, http.StatusOK, toFamilyDTO(f))
}

func (s *Server) handleJoinInfo(w http.ResponseWriter, r *http.Request) {
	if !s.joinInfoLimiter.allow(s.clientIP(r), s.now()) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("code")))
	f, err := s.store.GetFamilyByInviteHash(r.Context(), inviteHash(code), s.now().Unix())
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "invite invalid or expired")
		return
	}
	writeJSON(w, http.StatusOK, joinInfoDTO{FamilyName: f.Name, ExpiresAt: f.InviteExpiresAt})
}

func (s *Server) handleMembers(w http.ResponseWriter, r *http.Request) {
	familyID := r.PathValue("id")
	if _, ok := s.membership(w, r, familyID); !ok {
		return
	}
	ms, users, err := s.store.ListMembers(r.Context(), familyID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	requesterLast, _ := s.store.GetLastLocation(r.Context(), userIDFrom(r.Context()))
	out := memberListDTO{Members: []*memberSummaryDTO{}}
	for i := range ms {
		out.Members = append(out.Members, s.buildMemberSummary(r.Context(), userIDFrom(r.Context()), familyID, users[i], ms[i], requesterLast))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	familyID := r.PathValue("id")
	target := r.PathValue("uid")
	me := userIDFrom(r.Context())
	m, ok := s.membership(w, r, familyID)
	if !ok {
		return
	}
	if target != me && m.Role != "owner" {
		writeErr(w, http.StatusForbidden, "forbidden", "owner only")
		return
	}
	// The owner may leave too: ownership passes to the longest-standing member. Everything that
	// tied the leaver to the family (feed entries, place events, ...) goes with them.
	res, err := s.store.RemoveMemberCompletely(r.Context(), familyID, target, s.now().Unix())
	if err != nil {
		if storeErr(w, err) {
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	s.dropFromFamilies(target, []*store.Family{{ID: familyID}})
	s.announceTransfers(r.Context(), res)
	if len(res.FamiliesDeleted) == 0 {
		// A neutral feed entry (no actor): the leaver leaves no id behind.
		n := &store.Notification{FamilyID: familyID, Kind: "leave", Message: "A member left the family", Payload: "{}", CreatedAt: s.now().Unix()}
		if id, err := s.store.InsertNotification(r.Context(), n); err == nil {
			n.ID = id
			s.broadcastNotification(r.Context(), familyID, n)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// announceTransfers broadcasts the "X is now the family owner" feed entries a deletion created.
func (s *Server) announceTransfers(ctx context.Context, res *store.DeleteResult) {
	for _, t := range res.Transfers {
		var id int64
		err := s.store.DB.QueryRowContext(ctx, `SELECT id FROM notifications WHERE family_id = ? AND kind = 'owner_changed' ORDER BY id DESC LIMIT 1`, t.FamilyID).Scan(&id)
		if err != nil {
			continue
		}
		if n, err := s.store.GetNotification(ctx, id); err == nil {
			s.broadcastNotification(ctx, t.FamilyID, n)
		}
		s.broadcastMemberSummary(ctx, t.FamilyID, t.NewOwnerID)
	}
}

// ---- places ----

type placeReq struct {
	Name    string  `json:"name"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	RadiusM int64   `json:"radius_m"`
	Icon    string  `json:"icon"`
	// Audience "all" (default) or "some"; MemberIDs are the members a "some" place applies to.
	Audience  string   `json:"audience"`
	MemberIDs []string `json:"member_ids"`
}

// validateAudience normalises the audience and checks every id is a current member of the family.
// "some" with no ids is allowed: the place then applies to nobody.
func (s *Server) validateAudience(w http.ResponseWriter, r *http.Request, familyID string, req *placeReq) bool {
	switch req.Audience {
	case "", "all":
		req.Audience, req.MemberIDs = "all", nil
		return true
	case "some":
	default:
		writeErr(w, http.StatusBadRequest, "bad_request", "audience must be all or some")
		return false
	}
	ms, _, err := s.store.ListMembers(r.Context(), familyID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return false
	}
	current := map[string]bool{}
	for _, m := range ms {
		current[m.UserID] = true
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range req.MemberIDs {
		if !current[id] {
			writeErr(w, http.StatusBadRequest, "bad_request", "member_ids must be members of this family")
			return false
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	req.MemberIDs = ids
	return true
}

func validatePlace(w http.ResponseWriter, req *placeReq) bool {
	if strings.TrimSpace(req.Name) == "" || len(req.Name) > 60 {
		writeErr(w, http.StatusBadRequest, "bad_request", "name is required (max 60 chars)")
		return false
	}
	if req.Lat < -90 || req.Lat > 90 || req.Lon < -180 || req.Lon > 180 {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid coordinates")
		return false
	}
	if req.RadiusM < 50 || req.RadiusM > 1000 {
		writeErr(w, http.StatusBadRequest, "bad_request", "radius_m must be 50-1000")
		return false
	}
	switch req.Icon {
	case "home", "school", "work", "gym", "shop", "star", "pin":
	case "":
		req.Icon = "home"
	default:
		req.Icon = "pin"
	}
	return true
}

func (s *Server) handleListPlaces(w http.ResponseWriter, r *http.Request) {
	familyID := r.PathValue("id")
	if _, ok := s.membership(w, r, familyID); !ok {
		return
	}
	places, err := s.store.ListPlaces(r.Context(), familyID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	out := make([]placeDTO, 0, len(places))
	for _, p := range places {
		out = append(out, toPlaceDTO(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"places": out})
}

func (s *Server) handleCreatePlace(w http.ResponseWriter, r *http.Request) {
	familyID := r.PathValue("id")
	if _, ok := s.membership(w, r, familyID); !ok {
		return
	}
	var req placeReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validatePlace(w, &req) || !s.validateAudience(w, r, familyID, &req) {
		return
	}
	p := &store.Place{Audience: req.Audience, MemberIDs: req.MemberIDs, ID: newID(), FamilyID: familyID, Name: req.Name, Lat: req.Lat, Lon: req.Lon,
		RadiusM: req.RadiusM, Icon: req.Icon, CreatedBy: userIDFrom(r.Context()), CreatedAt: s.now().Unix()}
	if err := s.store.CreatePlace(r.Context(), p); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	writeJSON(w, http.StatusCreated, toPlaceDTO(p))
}

func (s *Server) handleUpdatePlace(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetPlace(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if _, ok := s.membership(w, r, p.FamilyID); !ok {
		return
	}
	var req placeReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if !validatePlace(w, &req) || !s.validateAudience(w, r, p.FamilyID, &req) {
		return
	}
	p.Name, p.Lat, p.Lon, p.RadiusM, p.Icon = req.Name, req.Lat, req.Lon, req.RadiusM, req.Icon
	p.Audience, p.MemberIDs = req.Audience, req.MemberIDs
	if err := s.store.UpdatePlace(r.Context(), p); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	// Members inside the place who no longer belong to its audience are cleared silently: no exit
	// event and no notification (the place simply stopped applying to them).
	if cleared, err := s.store.ClearPlaceStateForNonMembers(r.Context(), p, s.now().Unix()); err != nil {
		s.log.Warn("place audience: clear state", "err", err)
	} else {
		for _, uid := range cleared {
			s.broadcastMemberSummary(r.Context(), p.FamilyID, uid)
		}
	}
	writeJSON(w, http.StatusOK, toPlaceDTO(p))
}

func (s *Server) handleDeletePlace(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetPlace(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if _, ok := s.membership(w, r, p.FamilyID); !ok {
		return
	}
	if err := s.store.DeletePlace(r.Context(), p.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	familyID := r.PathValue("id")
	if _, ok := s.membership(w, r, familyID); !ok {
		return
	}
	uid := userIDFrom(r.Context())
	var since int64
	if v := r.URL.Query().Get("since"); v != "" {
		since, _ = parseInt64(v)
	}
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		limit, _ = parseInt(v)
	}
	if r.URL.Query().Get("mark_read") == "true" {
		_ = s.store.SetFeedRead(r.Context(), familyID, uid, s.now().Unix())
	}
	rows, err := s.store.ListNotifications(r.Context(), familyID, since, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	out := feedListDTO{Entries: []*feedEntryDTO{}}
	for _, row := range rows {
		out.Entries = append(out.Entries, toFeedDTO(row))
	}
	if n, err := s.store.UnreadCount(r.Context(), familyID, uid); err == nil {
		out.UnreadCount = n
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePlaceStats(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.GetPlace(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if _, ok := s.membership(w, r, p.FamilyID); !ok {
		return
	}
	dateStr := r.URL.Query().Get("date")
	if dateStr == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "date is required (YYYY-MM-DD)")
		return
	}
	ms, users, err := s.store.ListMembers(r.Context(), p.FamilyID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	out := placeStatsDTO{Date: dateStr, Members: []placeStatsMemberDTO{}}
	for i := range users {
		u := users[i]
		start, end, err := dayBounds(dateStr, u.TZ)
		if err != nil {
			continue
		}
		events, err := s.store.ListPlaceEventsForUser(r.Context(), u.ID, start-86400, end+86400)
		if err != nil {
			continue
		}
		tl := make([]geo.TimelineEvent, 0, len(events))
		for _, e := range events {
			tl = append(tl, geo.TimelineEvent{PlaceID: e.PlaceID, Kind: e.Kind, At: e.OccurredAt})
		}
		var dwell int64
		for _, b := range geo.BuildTimeline(start, end, tl) {
			if b.PlaceID == p.ID {
				dwell += b.To - b.From
			}
		}
		_ = ms
		if !placeAppliesTo(p, u.ID) {
			continue
		}
		out.Members = append(out.Members, placeStatsMemberDTO{UserID: u.ID, DisplayName: u.DisplayName, Dwell: dwell})
	}
	writeJSON(w, http.StatusOK, out)
}

// broadcastMemberSummary sends a member_update to a family (or all families when familyID == "").
func (s *Server) broadcastMemberSummary(ctx context.Context, familyID, userID string) {
	if familyID == "" {
		ms, _, err := s.store.ListMemberships(ctx, userID)
		if err != nil {
			return
		}
		for _, m := range ms {
			s.broadcastMemberSummary(ctx, m.FamilyID, userID)
		}
		return
	}
	m, err := s.store.GetMembership(ctx, familyID, userID)
	if err != nil {
		return
	}
	u, err := s.store.GetUser(ctx, userID)
	if err != nil {
		return
	}
	sum := s.buildMemberSummary(ctx, "", familyID, u, m, nil) // everyone else sees it: no viewer
	s.hub.Broadcast(familyID, wsMemberUpdate{Type: "member_update", Member: sum})
}

func (s *Server) broadcastNotification(ctx context.Context, familyID string, n *store.Notification) {
	payload := map[string]any{}
	_ = json.Unmarshal([]byte(n.Payload), &payload)
	var name *string
	if n.ActorUserID != nil {
		if u, err := s.store.GetUser(ctx, *n.ActorUserID); err == nil {
			v := u.DisplayName
			name = &v
		}
	}
	s.pushNotification(ctx, familyID, n)
	s.hub.Broadcast(familyID, wsNotification{Type: "notification", Notification: &feedEntryDTO{
		ID: n.ID, Kind: n.Kind, ActorUserID: n.ActorUserID, ActorName: name,
		Message: n.Message, Payload: payload, CreatedAt: n.CreatedAt,
	}})
}
