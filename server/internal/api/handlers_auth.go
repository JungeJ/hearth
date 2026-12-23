package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/JungeJ/hearth/server/internal/auth"
	"github.com/JungeJ/hearth/server/internal/store"
)

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)

var avatarPalette = []string{"#E8703A", "#2E9E6B", "#4C6EF5", "#D9A406", "#9C36B5", "#E64980", "#1098AD", "#74B816"}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func pickColor() string {
	b := make([]byte, 1)
	_, _ = rand.Read(b)
	return avatarPalette[int(b[0])%len(avatarPalette)]
}

type registerReq struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	InviteCode  string `json:"invite_code"`
}

// registrationMode is "open" unless the owner set REGISTRATION=invite.
func (s *Server) registrationMode() string {
	if s.cfg.Registration == "invite" {
		return "invite"
	}
	return "open"
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if !usernameRe.MatchString(req.Username) {
		writeErr(w, http.StatusBadRequest, "bad_request", "username must be 3-32 chars of letters, digits, . _ -")
		return
	}
	if len(req.Password) < 10 || len(req.Password) > 200 {
		writeErr(w, http.StatusBadRequest, "bad_request", "password must be 10-200 characters")
		return
	}
	if strings.TrimSpace(req.DisplayName) == "" || len(req.DisplayName) > 60 {
		writeErr(w, http.StatusBadRequest, "bad_request", "display_name is required (max 60 chars)")
		return
	}
	if !s.registerLimiter.allow(s.clientIP(r), s.now()) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many sign-ups from this address, try again later")
		return
	}
	count, err := s.store.CountUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	inviteOnly := s.registrationMode() == "invite" && count > 0
	var invite string
	if inviteOnly {
		code := strings.ToUpper(strings.TrimSpace(req.InviteCode))
		if len(code) != 8 {
			writeErr(w, http.StatusForbidden, "invite_required", "sign-up needs an invite code from a family owner")
			return
		}
		invite = inviteHash(code)
		// Cheap pre-check so a wrong code costs no Argon2 work; the real claim is atomic below.
		if _, err := s.store.GetFamilyByInviteHash(r.Context(), invite, s.now().Unix()); err != nil {
			s.audit("register: bad invite code", "username", req.Username, "ip", s.clientIP(r))
			writeErr(w, http.StatusForbidden, "invite_required", "invite code invalid or expired")
			return
		}
	}
	hash, err := s.hashPassword(r.Context(), req.Password)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "hash failure")
		return
	}
	u := &store.User{
		ID:           newID(),
		Username:     req.Username,
		PasswordHash: hash,
		DisplayName:  req.DisplayName,
		AvatarColor:  pickColor(),
		TZ:           "UTC",
		IsAdmin:      count == 0,
		CreatedAt:    s.now().Unix(),
	}
	if inviteOnly {
		fam, err := s.store.CreateUserJoinFamily(r.Context(), u, invite, s.now().Unix())
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeErr(w, http.StatusForbidden, "invite_required", "invite code invalid or expired")
				return
			}
			if storeErr(w, err) {
				return
			}
			writeErr(w, http.StatusInternalServerError, "internal", "db error")
			return
		}
		s.notifyJoined(r, fam.ID, u)
	} else if err := s.store.CreateUser(r.Context(), u); err != nil {
		if storeErr(w, err) {
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	tok, err := s.issueTokens(r, u)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "token failure")
		return
	}
	writeJSON(w, http.StatusCreated, tok)
}

// notifyJoined posts the "joined the family" feed entry (same as POST /families/join).
func (s *Server) notifyJoined(r *http.Request, familyID string, u *store.User) {
	id, err := s.store.InsertNotification(r.Context(), &store.Notification{
		FamilyID: familyID, ActorUserID: &u.ID, Kind: "join", Message: u.DisplayName + " joined the family",
		Payload: "{}", CreatedAt: s.now().Unix(),
	})
	if err != nil {
		return
	}
	if row, err := s.store.GetNotification(r.Context(), id); err == nil {
		s.broadcastNotification(r.Context(), familyID, row)
	}
}

func (s *Server) issueTokens(r *http.Request, u *store.User) (*tokensDTO, error) {
	now := s.now()
	access, err := s.auth.IssueAccess(u.ID, now)
	if err != nil {
		return nil, err
	}
	raw, hash, err := auth.NewOpaqueToken()
	if err != nil {
		return nil, err
	}
	t := &store.RefreshToken{
		ID:        newID(),
		UserID:    u.ID,
		TokenHash: hash,
		ExpiresAt: now.Add(s.cfg.RefreshTTL).Unix(),
		CreatedAt: now.Unix(),
	}
	if err := s.store.CreateRefreshToken(r.Context(), t); err != nil {
		return nil, err
	}
	return &tokensDTO{
		AccessToken:  access,
		RefreshToken: raw,
		ExpiresIn:    int64(s.cfg.AccessTTL.Seconds()),
		User:         toUserDTO(u),
	}, nil
}

type loginReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if !decodeJSON(w, r, &req) {
		return
	}
	ip := s.clientIP(r)
	if !usernameRe.MatchString(req.Username) {
		// Cannot be a registered username: reject without limiter state or hashing.
		s.audit("login failed", "reason", "bad username format", "ip", ip)
		writeErr(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	}
	key := strings.ToLower(req.Username) + "|" + ip
	now := s.now()
	if s.loginIPFail.Blocked(ip, now) || !s.loginLimiter.Allow(key, now) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again later")
		return
	}
	u, err := s.store.GetUserByUsername(r.Context(), req.Username)
	hash := ""
	if err == nil {
		hash = u.PasswordHash
	}
	if !s.verifyPassword(r.Context(), hash, req.Password) || u == nil {
		s.loginIPFail.Allow(ip, now)
		s.audit("login failed", "username", req.Username, "ip", ip)
		writeErr(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	}
	s.loginLimiter.Reset(key)
	tok, err := s.issueTokens(r, u)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "token failure")
		return
	}
	writeJSON(w, http.StatusOK, tok)
}

type refreshReq struct {
	RefreshToken string `json:"refresh_token"`
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req refreshReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.RefreshToken == "" {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "missing refresh token")
		return
	}
	now := s.now()
	raw, newHash, err := auth.NewOpaqueToken()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "token failure")
		return
	}
	nt := &store.RefreshToken{
		ID: newID(), TokenHash: newHash,
		ExpiresAt: now.Add(s.cfg.RefreshTTL).Unix(), CreatedAt: now.Unix(),
	}
	// One transaction: revoke the presented token and store its successor (A2).
	res, old, err := s.store.RotateRefreshToken(r.Context(), auth.HashToken(req.RefreshToken), nt, now.Unix(), refreshGraceSec)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "token failure")
		return
	}
	switch res {
	case store.RotateReuse:
		// Rotated long ago and presented again: assume theft and end every session of the user.
		_ = s.store.RevokeAllForUser(r.Context(), old.UserID)
		s.audit("refresh token reuse: all sessions revoked", "user_id", old.UserID, "ip", s.clientIP(r))
		writeErr(w, http.StatusUnauthorized, "unauthorized", "refresh token reuse detected")
		return
	case store.RotateInvalid:
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid refresh token")
		return
	case store.RotateGrace:
		s.log.Debug("refresh token retried within grace window", "user_id", old.UserID)
	}
	u, err := s.store.GetUser(r.Context(), old.UserID)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "unknown user")
		return
	}
	access, err := s.auth.IssueAccess(u.ID, now)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "token failure")
		return
	}
	writeJSON(w, http.StatusOK, tokensDTO{AccessToken: access, RefreshToken: raw,
		ExpiresIn: int64(s.cfg.AccessTTL.Seconds()), User: toUserDTO(u)})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	var req refreshReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if !s.accountLimiter.allow("logout|"+userIDFrom(r.Context()), s.now()) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts")
		return
	}
	if t, err := s.store.GetRefreshTokenByHash(r.Context(), auth.HashToken(req.RefreshToken)); err == nil {
		_ = s.store.RevokeToken(r.Context(), t.ID)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	uid := userIDFrom(r.Context())
	u, err := s.store.GetUser(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "unknown user")
		return
	}
	ms, fs, err := s.store.ListMemberships(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	out := meDTO{User: toUserDTO(u), Memberships: []membershipDTO{}, Server: serverInfoDTO{
		Version: s.cfg.Version, MinAppVersion: s.cfg.MinAppVersion, RetentionDays: s.cfg.RetentionDays,
	}}
	for i := range ms {
		out.Memberships = append(out.Memberships, toMembershipDTO(ms[i], fs[i]))
	}
	if d, err := s.store.GetLatestDevice(r.Context(), uid); err == nil {
		dev := toDeviceDTO(d)
		out.Device = &dev
	}
	writeJSON(w, http.StatusOK, out)
}

type updateMeReq struct {
	DisplayName *string `json:"display_name"`
	TZ          string  `json:"tz"` // IANA zone; the web app sends the browser's when it differs
}

func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	var req updateMeReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.DisplayName == nil && req.TZ == "" ||
		req.DisplayName != nil && (strings.TrimSpace(*req.DisplayName) == "" || len(*req.DisplayName) > 60) {
		writeErr(w, http.StatusBadRequest, "bad_request", "display_name is required (max 60 chars)")
		return
	}
	if req.TZ != "" {
		// "Local" would load as the server's own zone.
		if _, err := time.LoadLocation(req.TZ); err != nil || req.TZ == "Local" || len(req.TZ) > 64 {
			writeErr(w, http.StatusBadRequest, "bad_request", "tz must be an IANA time zone")
			return
		}
	}
	uid := userIDFrom(r.Context())
	if req.DisplayName != nil {
		if err := s.store.UpdateUserProfile(r.Context(), uid, *req.DisplayName); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "db error")
			return
		}
	}
	if req.TZ != "" {
		if err := s.store.UpdateUserTZ(r.Context(), uid, req.TZ); err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "db error")
			return
		}
		s.broadcastMemberSummary(r.Context(), "", uid) // open apps show the member's times in it
	}
	u, _ := s.store.GetUser(r.Context(), uid)
	writeJSON(w, http.StatusOK, toUserDTO(u))
}

type deviceReq struct {
	Platform      string `json:"platform"`
	Model         string `json:"model"`
	AppVersion    string `json:"app_version"`
	EngineProfile string `json:"engine_profile"`
	TZ            string `json:"tz"`
}

func (s *Server) handleUpsertDevice(w http.ResponseWriter, r *http.Request) {
	var req deviceReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Platform != "ios" && req.Platform != "android" && req.Platform != "web" {
		writeErr(w, http.StatusBadRequest, "bad_request", "platform must be ios, android or web")
		return
	}
	if req.EngineProfile != "battery_saver" && req.EngineProfile != "balanced" {
		req.EngineProfile = "battery_saver"
	}
	if len(req.Model) > 80 || len(req.AppVersion) > 40 || len(req.TZ) > 64 {
		writeErr(w, http.StatusBadRequest, "bad_request", "field too long")
		return
	}
	uid := userIDFrom(r.Context())
	d, err := s.store.UpsertDevice(r.Context(), &store.Device{
		ID: newID(), UserID: uid, Platform: req.Platform, Model: req.Model,
		AppVersion: req.AppVersion, EngineProfile: req.EngineProfile, LastSeenAt: s.now().Unix(),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	if req.TZ != "" {
		if _, err := time.LoadLocation(req.TZ); err == nil {
			_ = s.store.UpdateUserTZ(r.Context(), uid, req.TZ)
		}
	}
	writeJSON(w, http.StatusOK, toDeviceDTO(d))
}

type sharingReq struct {
	Paused bool `json:"paused"`
}

func (s *Server) handleSharing(w http.ResponseWriter, r *http.Request) {
	var req sharingReq
	if !decodeJSON(w, r, &req) {
		return
	}
	uid := userIDFrom(r.Context())
	u, err := s.store.GetUser(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "unknown user")
		return
	}
	ms, _, err := s.store.ListMemberships(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	if err := s.store.SetSharingPaused(r.Context(), uid, req.Paused, s.now().Unix()); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	kind := "share_resumed"
	msg := u.DisplayName + " resumed sharing"
	if req.Paused {
		kind = "share_paused"
		msg = u.DisplayName + " paused sharing"
	}
	now := s.now().Unix()
	for _, m := range ms {
		id, err := s.store.InsertNotification(r.Context(), &store.Notification{
			FamilyID: m.FamilyID, ActorUserID: &uid, Kind: kind, Message: msg, Payload: "{}", CreatedAt: now,
		})
		if err == nil {
			if row, err := s.store.GetNotification(r.Context(), id); err == nil {
				s.broadcastNotification(r.Context(), m.FamilyID, row)
			}
		}
		s.broadcastMemberSummary(r.Context(), m.FamilyID, uid)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	var req heartbeatRequestDTO
	if !decodeJSON(w, r, &req) {
		return
	}
	uid := userIDFrom(r.Context())
	if !s.heartbeatLimiter.allow(uid, s.now()) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many heartbeats")
		return
	}
	now := s.now().Unix()
	var prevBattery *int64
	if dev, err := s.store.GetLatestDevice(r.Context(), uid); err == nil && dev.LastBatteryPct != nil {
		prevBattery = dev.LastBatteryPct
	} else if b, err := s.store.GetLastBattery(r.Context(), uid); err == nil {
		prevBattery = b
	}
	if err := s.store.UpdateDevicesHeartbeat(r.Context(), uid, req.BatteryPct, req.BatteryCharging, req.AppVersion, now); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	s.maybeBatteryLow(r.Context(), uid, prevBattery, req.BatteryPct, req.BatteryCharging)
	out := heartbeatResponseDTO{MinAppVersion: s.cfg.MinAppVersion}
	if _, err := s.store.PendingPing(r.Context(), uid, now); err == nil {
		out.PingRequested = true
	}
	ms, _, err := s.store.ListMemberships(r.Context(), uid)
	if err == nil && len(ms) > 0 {
		famID := ms[0].FamilyID
		if n, err := s.store.UnreadCount(r.Context(), famID, uid); err == nil {
			out.UnreadCount = n
		}
		if rows, err := s.store.ListNotifications(r.Context(), famID, 0, 10); err == nil {
			for _, row := range rows {
				out.Notifications = append(out.Notifications, toFeedDTO(row))
			}
		}
		if out.Notifications == nil {
			out.Notifications = []*feedEntryDTO{}
		}
	} else {
		out.Notifications = []*feedEntryDTO{}
	}
	s.broadcastMemberSummary(r.Context(), "", uid)
	writeJSON(w, http.StatusOK, out)
}

type deleteAccountReq struct {
	Password string `json:"password"`
}

func (s *Server) handleDeleteMe(w http.ResponseWriter, r *http.Request) {
	var req deleteAccountReq
	if !decodeJSON(w, r, &req) {
		return
	}
	uid := userIDFrom(r.Context())
	u, err := s.store.GetUser(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "unknown user")
		return
	}
	now := s.now()
	if s.pwFailLimiter.Blocked(uid, now) {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many wrong passwords, try again later")
		return
	}
	if !s.verifyPassword(r.Context(), u.PasswordHash, req.Password) {
		s.pwFailLimiter.Allow(uid, now)
		s.audit("delete account: wrong password", "user_id", uid, "ip", s.clientIP(r))
		writeErr(w, http.StatusForbidden, "forbidden", "password incorrect")
		return
	}
	s.pwFailLimiter.Reset(uid)
	// Remember the families before the rows are gone so live feeds can be cut and told.
	_, fams, _ := s.store.ListMemberships(r.Context(), uid)
	res, err := s.store.DeleteUserCompletely(r.Context(), uid, s.now().Unix())
	if err != nil {
		s.log.Warn("delete account", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	if res.AvatarPath != "" {
		_ = os.Remove(filepath.Join(s.cfg.DataDir, "avatars", filepath.Base(res.AvatarPath)))
	}
	s.dropFromFamilies(uid, fams)
	s.announceTransfers(r.Context(), res)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteMyLocations(w http.ResponseWriter, r *http.Request) {
	from, to, ok := parseRange(w, r)
	if !ok {
		return
	}
	uid := userIDFrom(r.Context())
	if _, err := s.store.DeleteLocationsRange(r.Context(), uid, from, to); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseRange(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	fromStr := r.URL.Query().Get("from")
	toStr := r.URL.Query().Get("to")
	var from, to int64
	if _, err := fmt.Sscan(fromStr, &from); err != nil || from <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "from is required (unix seconds)")
		return 0, 0, false
	}
	if _, err := fmt.Sscan(toStr, &to); err != nil || to <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "to is required (unix seconds)")
		return 0, 0, false
	}
	if to < from {
		writeErr(w, http.StatusBadRequest, "bad_request", "to must be >= from")
		return 0, 0, false
	}
	return from, to, true
}

// ---- avatars ----

var avatarMaxBytes = 512 * 1024

func (s *Server) handleAvatarUpload(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(avatarMaxBytes+1)))
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "avatar must be <= 512 KB")
		return
	}
	if len(body) > avatarMaxBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "avatar must be <= 512 KB")
		return
	}
	// Header first, then decode + re-encode to 256×256 PNG: refuses decompression bombs and drops
	// EXIF/GPS.
	out, err := normalizeAvatar(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	uid := userIDFrom(r.Context())
	avatarMu.Lock()
	defer avatarMu.Unlock()
	old, _ := s.store.GetUser(r.Context(), uid)
	oldPath := ""
	if old != nil {
		oldPath = old.AvatarPath
	}
	if err := s.storeAvatar(r.Context(), uid, oldPath, out); err != nil {
		s.log.Warn("avatar upload", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal", "storage error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleAvatarDelete removes the caller's photo so everyone sees initials again.
func (s *Server) handleAvatarDelete(w http.ResponseWriter, r *http.Request) {
	uid := userIDFrom(r.Context())
	old, _ := s.store.GetUser(r.Context(), uid)
	if _, err := s.store.UpdateUserAvatar(r.Context(), uid, ""); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	if old != nil && old.AvatarPath != "" {
		_ = os.Remove(filepath.Join(s.cfg.DataDir, "avatars", filepath.Base(old.AvatarPath)))
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAvatarGet(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	me := userIDFrom(r.Context())
	if uid != me {
		fams, err := s.store.SharedFamilies(r.Context(), me, uid)
		if err != nil || len(fams) == 0 {
			writeErr(w, http.StatusNotFound, "not_found", "not found")
			return
		}
	}
	u, err := s.store.GetUser(r.Context(), uid)
	if err != nil || !s.migrateAvatar(r.Context(), u) { // files from before the size limit are re-encoded on first read
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	etag := fmt.Sprintf("\"v%d\"", u.AvatarVersion)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	root, err := os.OpenRoot(filepath.Join(s.cfg.DataDir, "avatars"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	defer root.Close()
	f, err := root.Open(filepath.Base(u.AvatarPath)) // os.Root confines the open to the avatars dir
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	defer f.Close()
	ct := "image/png"
	if strings.HasSuffix(u.AvatarPath, ".jpg") {
		ct = "image/jpeg"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = io.Copy(w, f)
}
