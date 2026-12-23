package api

import (
	"bytes"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/auth"
	"github.com/JungeJ/hearth/server/internal/store"
)

func TestExpiredRefreshAndInvite(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	// Expired refresh token: insert a row with a hash we know, expiry in the past.
	raw := "expired-refresh-token"
	now := e.now.Unix()
	if err := e.st.CreateRefreshToken(t.Context(), &store.RefreshToken{
		ID: "expired", UserID: alice.User.ID, TokenHash: auth.HashToken(raw),
		ExpiresAt: now - 10, CreatedAt: now - 100,
	}); err != nil {
		t.Fatal(err)
	}
	e.expect(http.StatusUnauthorized, "POST", "/api/v1/auth/refresh", "", map[string]string{"refresh_token": raw})

	// Expired invite code -> 404 on join.
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Fam"}))
	code := "EXPIRED1"
	if err := e.st.SetInvite(t.Context(), fam.ID, inviteHash(code), now-1); err != nil {
		t.Fatal(err)
	}
	bob := e.register("bob")
	e.expect(http.StatusNotFound, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": code})
	e.expect(http.StatusNotFound, "GET", "/api/v1/join-info?code="+code, "", nil)
}

func TestAvatarJPEGAndAccountDeleteWithAvatar(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	// A real JPEG is accepted and served back re-encoded as a PNG.
	var jb bytes.Buffer
	if err := jpeg.Encode(&jb, image.NewRGBA(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	e.expect(http.StatusNoContent, "PUT", "/api/v1/me/avatar", alice.AccessToken, jb.Bytes())
	resp, _ := e.do("GET", "/api/v1/avatars/"+alice.User.ID, alice.AccessToken, nil, nil)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/png") {
		t.Fatalf("jpeg avatar: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// Deleting the account removes the avatar file too (exercise the branch).
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me", alice.AccessToken, map[string]string{"password": "correct horse battery"})
}

func TestOwnerDeletesLastMemberFamily(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Solo"}))
	// Sole owner may leave; the family is deleted.
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/families/"+fam.ID+"/members/"+alice.User.ID, alice.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/api/v1/families/"+fam.ID+"/members", alice.AccessToken, nil)
}

func TestBadTimezoneDevice(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	// Invalid tz still registers the device but leaves the user tz unchanged.
	e.expect(http.StatusOK, "PUT", "/api/v1/me/device", alice.AccessToken, map[string]any{
		"platform": "ios", "model": "iPhone", "app_version": "1.0", "engine_profile": "balanced", "tz": "Not/AZone",
	})
	me := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/me", alice.AccessToken, nil))
	if me["user"].(map[string]any)["tz"] != "UTC" {
		t.Fatalf("invalid tz should not be stored: %+v", me["user"])
	}
	if me["device"].(map[string]any)["engine_profile"] != "balanced" {
		t.Fatalf("device: %+v", me["device"])
	}
}

func TestRemainingValidationBranches(t *testing.T) {
	e, alice, bob, fam := setupFamily(t)
	place := decode[placeResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{
		"name": "Home", "lat": 52.0, "lon": 4.0, "radius_m": 100,
	}))
	// Missing query params.
	e.expect(http.StatusBadRequest, "GET", "/api/v1/places/"+place.ID+"/stats", alice.AccessToken, nil)
	e.expect(http.StatusBadRequest, "GET", "/api/v1/members/"+bob.User.ID+"/timeline", alice.AccessToken, nil)
	e.expect(http.StatusBadRequest, "DELETE", "/api/v1/me/locations?from=10", bob.AccessToken, nil)
	// Malformed JSON bodies.
	e.expect(http.StatusBadRequest, "POST", "/api/v1/ws-ticket", alice.AccessToken, "{bad")
	e.expect(http.StatusBadRequest, "POST", "/api/v1/me/heartbeat", bob.AccessToken, "{bad")
	e.expect(http.StatusBadRequest, "PUT", "/api/v1/me/sharing", bob.AccessToken, "{bad")
	// A valid ticket on a non-upgrade GET fails the upgrade (not 101).
	ticket := decode[struct {
		Ticket string `json:"ticket"`
	}](t, e.expect(http.StatusCreated, "POST", "/api/v1/ws-ticket", bob.AccessToken, map[string]any{"family_id": fam.ID}))
	resp, _ := e.do("GET", "/api/v1/ws?ticket="+ticket.Ticket, "", nil, nil)
	if resp.StatusCode == http.StatusSwitchingProtocols {
		t.Fatal("non-upgrade request must not switch protocols")
	}
	// A token for a deleted user is rejected.
	carol := e.register("carol")
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me", carol.AccessToken, map[string]string{"password": "correct horse battery"})
	e.expect(http.StatusUnauthorized, "GET", "/api/v1/me", carol.AccessToken, nil)
}

func TestHeartbeatSharingWithoutFamilyAndStatsSkip(t *testing.T) {
	e := newEnv(t)
	loner := e.register("loner")
	hb := decode[map[string]any](t, e.expect(http.StatusOK, "POST", "/api/v1/me/heartbeat", loner.AccessToken, map[string]any{
		"battery_pct": 55, "battery_charging": true, "app_version": "1.0",
	}))
	if hb["unread_count"].(float64) != 0 {
		t.Fatalf("unread: %+v", hb)
	}
	e.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", loner.AccessToken, map[string]any{"paused": true})

	// Place stats skip a member whose timezone is unusable.
	e2, alice, bob, fam := setupFamily(t)
	place := decode[placeResp](t, e2.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{
		"name": "Home", "lat": 52.0, "lon": 4.0, "radius_m": 100,
	}))
	if _, err := e2.st.DB.Exec(`UPDATE users SET tz = 'Bad/Zone' WHERE id = ?`, bob.User.ID); err != nil {
		t.Fatal(err)
	}
	today := e2.now.UTC().Format("2006-01-02")
	e2.expect(http.StatusOK, "GET", "/api/v1/places/"+place.ID+"/stats?date="+today, alice.AccessToken, nil)
}

func TestRecoverMiddlewareAndAuthBranches(t *testing.T) {
	e := newEnv(t)
	// Panic recovery.
	h := e.api.recoverMW(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("recover status=%d", rec.Code)
	}
	// Protected endpoint without a token.
	e.expect(http.StatusUnauthorized, "GET", "/api/v1/me", "", nil)
	// Malformed bearer token.
	resp, _ := e.do("GET", "/api/v1/me", "definitely-not-a-jwt", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad bearer: %d", resp.StatusCode)
	}
	// Login with unknown user.
	e.expect(http.StatusUnauthorized, "POST", "/api/v1/auth/login", "", map[string]any{"username": "ghost", "password": "whatever-password"})
	// Refresh with an empty token.
	e.expect(http.StatusUnauthorized, "POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": ""})
	// Logout with an empty token still succeeds (best effort).
	e.expect(http.StatusNoContent, "POST", "/api/v1/auth/logout", aliceToken(t, e), map[string]any{"refresh_token": ""})
}

func aliceToken(t *testing.T, e *testEnv) string {
	return e.register("alice-recover").AccessToken
}

func TestPingRateLimitAndSelfTimeline(t *testing.T) {
	e, alice, bob, _ := setupFamily(t)
	now := e.now.Unix()
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{"lat": 1, "lon": 2, "recorded_at": now, "source": "trip", "idempotency_key": "tl-self"}},
	})
	// Self timeline is allowed.
	today := e.now.UTC().Format("2006-01-02")
	e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/timeline?date="+today, bob.AccessToken, nil)

	e.now = e.now.Add(3 * time.Minute) // location no longer fresh
	// Ping rate limit: 6 per 10 minutes.
	status := 0
	for i := 0; i < 8; i++ {
		resp, _ := e.do("POST", "/api/v1/members/"+bob.User.ID+"/ping", alice.AccessToken, nil, nil)
		status = resp.StatusCode
		if status == http.StatusTooManyRequests {
			break
		}
	}
	if status != http.StatusTooManyRequests {
		t.Fatalf("ping rate limit not enforced (last=%d)", status)
	}
}
