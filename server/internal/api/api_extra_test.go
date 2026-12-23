package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func setupFamily(t *testing.T) (*testEnv, tokenResp, tokenResp, familyResp) {
	t.Helper()
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Fam"}))
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": inv.Code})
	return e, alice, bob, fam
}

func TestProfileUpdateAndLogout(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	out := decode[map[string]any](t, e.expect(http.StatusOK, "PUT", "/api/v1/me", alice.AccessToken, map[string]string{"display_name": "Alice Smith"}))
	if out["display_name"] != "Alice Smith" {
		t.Fatalf("profile: %+v", out)
	}
	e.expect(http.StatusNoContent, "POST", "/api/v1/auth/logout", alice.AccessToken, map[string]string{"refresh_token": alice.RefreshToken})
	e.expect(http.StatusUnauthorized, "POST", "/api/v1/auth/refresh", "", map[string]string{"refresh_token": alice.RefreshToken})
}

func TestPlaceLifecycleAPI(t *testing.T) {
	e, alice, bob, fam := setupFamily(t)
	place := decode[placeResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{
		"name": "School", "lat": 52.37, "lon": 4.89, "radius_m": 100, "icon": "school",
	}))
	list := e.expect(http.StatusOK, "GET", "/api/v1/families/"+fam.ID+"/places", bob.AccessToken, nil)
	if !strings.Contains(string(list), place.ID) {
		t.Fatalf("places list: %s", list)
	}
	// Owner can update.
	updated := decode[placeResp](t, e.expect(http.StatusOK, "PUT", "/api/v1/places/"+place.ID, alice.AccessToken, map[string]any{
		"name": "School 2", "lat": 52.371, "lon": 4.891, "radius_m": 150, "icon": "school",
	}))
	if updated.Name != "School 2" || updated.RadiusM != 150 {
		t.Fatalf("update place: %+v", updated)
	}
	// The editor's sixth icon, "star", is stored as is.
	star := decode[placeResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{
		"name": "Favourite", "lat": 52.372, "lon": 4.892, "radius_m": 100, "icon": "star",
	}))
	if star.Icon != "star" {
		t.Fatalf("star icon stored as %q", star.Icon)
	}
	// Any member can update and delete (owner request: every member manages the family's places).
	e.expect(http.StatusOK, "PUT", "/api/v1/places/"+place.ID, bob.AccessToken, map[string]any{
		"name": "School 3", "lat": 52.0, "lon": 4.0, "radius_m": 100, "icon": "home",
	})
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/places/"+place.ID, bob.AccessToken, nil)
	e.expect(http.StatusNotFound, "DELETE", "/api/v1/places/"+place.ID, alice.AccessToken, nil)
	// Invalid place payloads.
	e.expect(http.StatusBadRequest, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{
		"name": "Tiny", "lat": 52.0, "lon": 4.0, "radius_m": 10,
	})
	e.expect(http.StatusBadRequest, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{
		"name": "", "lat": 52.0, "lon": 4.0, "radius_m": 100,
	})
	e.expect(http.StatusBadRequest, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{
		"name": "Bad", "lat": 100.0, "lon": 4.0, "radius_m": 100,
	})
}

func TestMemberLeaveAndRemoveAPI(t *testing.T) {
	e, alice, bob, fam := setupFamily(t)
	// Member cannot remove the owner.
	e.expect(http.StatusForbidden, "DELETE", "/api/v1/families/"+fam.ID+"/members/"+alice.User.ID, bob.AccessToken, nil)
	// Bob leaves.
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/families/"+fam.ID+"/members/"+bob.User.ID, bob.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/api/v1/families/"+fam.ID+"/members", bob.AccessToken, nil)
	// Carol joins; owner removes her.
	carol := e.register("carol")
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", carol.AccessToken, map[string]string{"invite_code": inv.Code})
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/families/"+fam.ID+"/members/"+carol.User.ID, alice.AccessToken, nil)
	e.expect(http.StatusNotFound, "DELETE", "/api/v1/families/"+fam.ID+"/members/"+carol.User.ID, alice.AccessToken, nil)
}

func TestBadInputMatrix(t *testing.T) {
	e, alice, bob, fam := setupFamily(t)
	now := e.now.Unix()
	cases := []struct {
		name   string
		method string
		path   string
		token  string
		body   any
		want   int
	}{
		{"invalid json", "POST", "/api/v1/locations", bob.AccessToken, "{not json", 400},
		{"unknown field", "PUT", "/api/v1/me", alice.AccessToken, map[string]any{"display_name": "x", "evil": true}, 400},
		{"bad coords", "POST", "/api/v1/locations", bob.AccessToken, map[string]any{"points": []map[string]any{{"lat": 99, "lon": 0, "recorded_at": now, "source": "trip", "idempotency_key": "k1"}}}, 400},
		{"bad accuracy", "POST", "/api/v1/locations", bob.AccessToken, map[string]any{"points": []map[string]any{{"lat": 1, "lon": 0, "accuracy_m": 9000, "recorded_at": now, "source": "trip", "idempotency_key": "k2"}}}, 400},
		{"missing key", "POST", "/api/v1/locations", bob.AccessToken, map[string]any{"points": []map[string]any{{"lat": 1, "lon": 0, "recorded_at": now, "source": "trip"}}}, 400},
		{"bad source", "POST", "/api/v1/locations", bob.AccessToken, map[string]any{"points": []map[string]any{{"lat": 1, "lon": 0, "recorded_at": now, "source": "carrier-pigeon", "idempotency_key": "k3"}}}, 400},
		{"empty points", "POST", "/api/v1/locations", bob.AccessToken, map[string]any{"points": []any{}}, 400},
		{"history missing from", "GET", "/api/v1/members/" + bob.User.ID + "/history?to=" + str(now), alice.AccessToken, nil, 400},
		{"history to<from", "GET", "/api/v1/members/" + bob.User.ID + "/history?from=10&to=5", alice.AccessToken, nil, 400},
		{"timeline bad date", "GET", "/api/v1/members/" + bob.User.ID + "/timeline?date=notadate", alice.AccessToken, nil, 400},
		{"export bad range", "GET", "/api/v1/members/" + bob.User.ID + "/export?format=gpx&from=10&to=5", alice.AccessToken, nil, 400},
		{"device bad platform", "PUT", "/api/v1/me/device", alice.AccessToken, map[string]any{"platform": "windows", "model": "PC", "app_version": "1", "engine_profile": "battery_saver", "tz": "UTC"}, 400},
		{"device long fields", "PUT", "/api/v1/me/device", alice.AccessToken, map[string]any{"platform": "ios", "model": strings.Repeat("m", 100), "app_version": "1", "engine_profile": "battery_saver", "tz": "UTC"}, 400},
		{"family empty name", "POST", "/api/v1/families", alice.AccessToken, map[string]any{"name": "  "}, 400},
		{"family bad battery pct", "PUT", "/api/v1/families/" + fam.ID, alice.AccessToken, map[string]any{"battery_alert_pct": 200}, 400},
		{"ping self", "POST", "/api/v1/members/" + alice.User.ID + "/ping", alice.AccessToken, nil, 400},
		{"join-info unknown", "GET", "/api/v1/join-info?code=ZZZZZZZZ", "", nil, 404},
		{"ws ticket non-member", "POST", "/api/v1/ws-ticket", bob.AccessToken, map[string]any{"family_id": "nope"}, 404},
		{"avatar not set", "GET", "/api/v1/avatars/" + bob.User.ID, alice.AccessToken, nil, 404},
		{"unknown route", "GET", "/api/v1/nope", alice.AccessToken, nil, 404},
		// registration validation branches
		{"register short password", "POST", "/api/v1/auth/register", "", map[string]any{"username": "newbie", "password": "short", "display_name": "N"}, 400},
		{"register bad username", "POST", "/api/v1/auth/register", "", map[string]any{"username": "bad name!", "password": "long enough pass", "display_name": "N"}, 400},
		{"register long display name", "POST", "/api/v1/auth/register", "", map[string]any{"username": "newbie2", "password": "long enough pass", "display_name": strings.Repeat("n", 70)}, 400},
		// family/permission branches
		{"invite as member", "POST", "/api/v1/families/" + fam.ID + "/invite", bob.AccessToken, nil, 403},
		{"join invalid code length", "POST", "/api/v1/families/join", bob.AccessToken, map[string]any{"invite_code": "abc"}, 400},
		{"update me blank", "PUT", "/api/v1/me", alice.AccessToken, map[string]any{"display_name": "   "}, 400},
		{"update place missing", "PUT", "/api/v1/places/nope", alice.AccessToken, map[string]any{"name": "X", "lat": 1, "lon": 2, "radius_m": 100}, 404},
		{"refresh garbage", "POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": "garbage"}, 401},
		{"logout unknown token", "POST", "/api/v1/auth/logout", alice.AccessToken, map[string]any{"refresh_token": "garbage"}, 204},
		{"family rename invalid", "PUT", "/api/v1/families/" + fam.ID, alice.AccessToken, map[string]any{"name": strings.Repeat("x", 70)}, 400},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e.expect(c.want, c.method, c.path, c.token, c.body)
		})
	}
}

func TestMetricsNotOnPublicHandler(t *testing.T) {
	e := newEnv(t)
	e.api.cfg.AdminEnabled = true // the old switch no longer exposes metrics on the public mux (A12)
	e.srv.Close()
	e.srv = httptest.NewServer(e.api.Handler())
	t.Cleanup(e.srv.Close)
	resp, _ := e.do("GET", "/metrics", "", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("public /metrics should be 404, got %d", resp.StatusCode)
	}
	// The dedicated handler (served on METRICS_ADDR only) has them.
	rec := httptest.NewRecorder()
	e.api.MetricsHandler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "go_goroutines") {
		t.Fatalf("metrics handler: %d", rec.Code)
	}
}

func TestDeviceUpdateTwice(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	body := map[string]any{"platform": "android", "model": "Pixel 7", "app_version": "1.0.0", "engine_profile": "battery_saver", "tz": "Europe/Amsterdam"}
	d1 := decode[map[string]any](t, e.expect(http.StatusOK, "PUT", "/api/v1/me/device", alice.AccessToken, body))
	body["model"] = "Pixel 8"
	d2 := decode[map[string]any](t, e.expect(http.StatusOK, "PUT", "/api/v1/me/device", alice.AccessToken, body))
	if d1["id"] != d2["id"] {
		t.Fatalf("device id changed on upsert: %v vs %v", d1["id"], d2["id"])
	}
	if d2["model"] != "Pixel 8" {
		t.Fatalf("device not updated: %+v", d2)
	}
}

func TestTimelineBadTimezoneFallsBack(t *testing.T) {
	e, alice, bob, _ := setupFamily(t)
	// Give bob an invalid tz directly; timeline should fall back to UTC.
	if _, err := e.st.DB.Exec(`UPDATE users SET tz = 'Not/AZone' WHERE id = ?`, bob.User.ID); err != nil {
		t.Fatal(err)
	}
	today := e.now.UTC().Format("2006-01-02")
	e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/timeline?date="+today, alice.AccessToken, nil)
}

func TestPlaceIconDefaultsAndSelfLocation(t *testing.T) {
	e, alice, bob, fam := setupFamily(t)
	// Icon omitted -> home; unknown icon -> pin.
	p1 := decode[placeResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{
		"name": "NoIcon", "lat": 52.0, "lon": 4.0, "radius_m": 100,
	}))
	if p1.ID == "" {
		t.Fatal("place creation failed")
	}
	list := e.expect(http.StatusOK, "GET", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, nil)
	if !strings.Contains(string(list), `"icon":"home"`) || !strings.Contains(string(list), p1.ID) {
		t.Fatalf("icon default: %s", list)
	}
	// Self location path (member looks up themself).
	now := e.now.Unix()
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{"lat": 1, "lon": 2, "recorded_at": now, "source": "trip", "idempotency_key": "self1"}},
	})
	e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/location", bob.AccessToken, nil)
}

var _ = json.Marshal

func TestHealthDegraded(t *testing.T) {
	e := newEnv(t)
	_ = e.st.Close() // simulate a DB failure
	resp, body := e.do("GET", "/healthz", "", nil, nil)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("health degraded: %d %s", resp.StatusCode, body)
	}
}

func TestStatusWriterDelegation(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}
	if sw.Unwrap() != rec {
		t.Fatal("Unwrap must return the wrapped writer")
	}
	sw.Flush() // recorder implements http.Flusher
	sw.WriteHeader(http.StatusCreated)
	_, _ = sw.Write([]byte("x"))
	if sw.status != http.StatusCreated {
		t.Fatalf("status=%d", sw.status)
	}
	if _, _, err := sw.Hijack(); err == nil {
		t.Fatal("recorder should not support hijacking")
	}
}
