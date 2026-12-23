//go:build contracttest

// Contract tests: validate real responses against protocol/openapi.yaml.
// Run with: go test -tags contracttest ./internal/api
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

func loadDoc(t *testing.T) *openapi3.T {
	t.Helper()
	raw, err := os.ReadFile("../../../protocol/openapi.yaml")
	if err != nil {
		t.Fatalf("read spec: %v", err)
	}
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromData(raw)
	if err != nil {
		t.Fatalf("parse spec: %v", err)
	}
	// Normalise servers so doc paths match the base-less request paths used below.
	doc.Servers = openapi3.Servers{{URL: "http://localhost"}}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("spec invalid: %v", err)
	}
	return doc
}

type contractCase struct {
	name   string
	method string
	path   string
	token  string
	body   any
}

func TestContractResponses(t *testing.T) {
	doc := loadDoc(t)
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatalf("router: %v", err)
	}

	e := newEnv(t)
	alice := e.register("alice")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Contract"}))
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))
	bob := e.register("bob")
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", bob.AccessToken, map[string]string{"invite_code": inv.Code})
	place := decode[placeResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{
		"name": "Home", "lat": 52.37, "lon": 4.89, "radius_m": 100, "icon": "home",
	}))

	now := e.now.Unix()
	cases := []contractCase{
		{"me", "GET", "/api/v1/me", alice.AccessToken, nil},
		{"family", "GET", "/api/v1/families/" + fam.ID + "/members", alice.AccessToken, nil},
		{"places", "GET", "/api/v1/families/" + fam.ID + "/places", alice.AccessToken, nil},
		{"ingest", "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
			"points": []map[string]any{{"lat": 52.3702, "lon": 4.8952, "accuracy_m": 8.0, "battery_pct": 80, "recorded_at": now, "source": "trip", "stationary": true, "idempotency_key": "contract1"}},
		}},
		{"last location", "GET", "/api/v1/members/" + bob.User.ID + "/location", alice.AccessToken, nil},
		{"history", "GET", "/api/v1/members/" + bob.User.ID + "/history?from=" + itoa(now-60) + "&to=" + itoa(now+60), alice.AccessToken, nil},
		{"timeline", "GET", "/api/v1/members/" + bob.User.ID + "/timeline?date=" + e.now.UTC().Format("2006-01-02"), alice.AccessToken, nil},
		{"feed", "GET", "/api/v1/families/" + fam.ID + "/events", alice.AccessToken, nil},
		{"heartbeat", "POST", "/api/v1/me/heartbeat", bob.AccessToken, map[string]any{"battery_pct": 79, "battery_charging": false, "app_version": "1.0"}},
		{"place stats", "GET", "/api/v1/places/" + place.ID + "/stats?date=" + e.now.UTC().Format("2006-01-02"), alice.AccessToken, nil},
		{"export", "GET", "/api/v1/me/export", bob.AccessToken, nil},
		{"config", "GET", "/api/v1/config", "", nil},
		{"healthz", "GET", "/healthz", "", nil},
		{"join info", "GET", "/api/v1/join-info?code=AAAAAAAA", "", nil}, // 404 envelope is a valid response
	}

	// v2.0: device tokens + OwnTracks. A "basic:" token means HTTP Basic user:secret.
	phone := decode[struct {
		Token string `json:"token"`
	}](t, e.expect(http.StatusCreated, "POST", "/api/v1/me/device-tokens", bob.AccessToken, map[string]string{"platform": "android"}))
	cases = append(cases,
		contractCase{"device token create", "POST", "/api/v1/me/device-tokens", alice.AccessToken, map[string]string{"platform": "ios", "label": "Alice's iPhone"}},
		contractCase{"device tokens", "GET", "/api/v1/me/device-tokens", bob.AccessToken, nil},
		contractCase{"owntracks location", "POST", "/api/v1/owntracks", "basic:bob:" + phone.Token, map[string]any{
			"_type": "location", "lat": 52.371, "lon": 4.896, "tst": now, "acc": 10, "batt": 70, "t": "u",
			"conn": "w", "SSID": "HomeNet", "BSSID": "aa:bb:cc:11:22:33",
		}},
		contractCase{"device tokens with wifi diagnostics", "GET", "/api/v1/me/device-tokens", bob.AccessToken, nil},
		contractCase{"owntracks bad auth", "POST", "/api/v1/owntracks", "basic:bob:nope", map[string]any{"_type": "lwt"}},
		contractCase{"push subscribe", "POST", "/api/v1/me/push-subscriptions", alice.AccessToken, map[string]any{
			"endpoint": "https://fcm.googleapis.com/fcm/send/abc", "keys": map[string]string{"p256dh": "BAAA", "auth": "AAAA"},
		}},
		contractCase{"push subscribe invalid", "POST", "/api/v1/me/push-subscriptions", alice.AccessToken, map[string]any{"endpoint": "nope", "keys": map[string]string{"p256dh": "", "auth": ""}}},
		contractCase{"push unsubscribe", "DELETE", "/api/v1/me/push-subscriptions", alice.AccessToken, map[string]string{"endpoint": "https://push.example.com/abc"}},
		contractCase{"device token revoke missing", "DELETE", "/api/v1/me/device-tokens/nope", bob.AccessToken, nil},
		contractCase{"private map status", "GET", "/api/v1/map/private", bob.AccessToken, nil},
		contractCase{"private map download no areas", "POST", "/api/v1/map/private/download", alice.AccessToken, map[string]any{"areas": []string{}}},
		contractCase{"private map download unknown", "POST", "/api/v1/map/private/download", alice.AccessToken, map[string]any{"areas": []string{"atlantis"}}},
		contractCase{"export unauthenticated", "GET", "/api/v1/me/export", "", nil},
		contractCase{"private map download forbidden", "POST", "/api/v1/map/private/download", bob.AccessToken, map[string]any{"areas": []string{"netherlands"}}},
		contractCase{"private map cancel", "DELETE", "/api/v1/map/private/download", alice.AccessToken, nil},
		contractCase{"private map delete forbidden", "DELETE", "/api/v1/map/private", bob.AccessToken, nil},
		contractCase{"private map delete", "DELETE", "/api/v1/map/private", alice.AccessToken, nil},
	)

	// A6: invite-only sign-up answers 403 invite_required, and /config exposes the mode.
	e.api.cfg.Registration = "invite"
	cases = append(cases, contractCase{"register invite required", "POST", "/api/v1/auth/register", "", map[string]string{
		"username": "mallory", "password": "correct horse battery", "display_name": "M"}})

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			token, headers := c.token, map[string]string(nil)
			if rest, ok := strings.CutPrefix(token, "basic:"); ok {
				user, pass, _ := strings.Cut(rest, ":")
				token, headers = "", basic(user, pass)
			}
			resp, raw := e.do(c.method, c.path, token, c.body, headers)
			// Build a request shaped like the spec's relative paths (strip /api/v1 base).
			specPath := strings.TrimPrefix(strings.SplitN(c.path, "?", 2)[0], "/api/v1")
			req := httptest.NewRequest(c.method, "http://localhost"+specPath+querySuffix(c.path), nil)
			route, pathParams, err := router.FindRoute(req)
			if err != nil {
				t.Fatalf("find route %s: %v", specPath, err)
			}
			input := &openapi3filter.RequestValidationInput{Request: req, PathParams: pathParams, Route: route}
			verr := openapi3filter.ValidateResponse(context.Background(), &openapi3filter.ResponseValidationInput{
				RequestValidationInput: input,
				Status:                 resp.StatusCode,
				Header:                 resp.Header,
				Body:                   io.NopCloser(bytes.NewReader(raw)),
			})
			if verr != nil {
				t.Fatalf("response violates contract: %v\nbody=%s", verr, string(raw))
			}
		})
	}
}

func querySuffix(p string) string {
	if i := strings.Index(p, "?"); i >= 0 {
		return p[i:]
	}
	return ""
}

func itoa(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
