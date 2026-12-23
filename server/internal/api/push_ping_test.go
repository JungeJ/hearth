package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func (e *testEnv) postPoint(tok tokenResp, key, source string, at int64) {
	e.expect(http.StatusOK, "POST", "/api/v1/locations", tok.AccessToken, map[string]any{
		"points": []map[string]any{{
			"lat": 52.4, "lon": 4.9, "accuracy_m": 8.0, "recorded_at": at, "source": source, "idempotency_key": key,
		}},
	})
	e.api.pushWG.Wait()
}

func TestPushPrefsFilterFanout(t *testing.T) {
	e, alice, bob, _ := pushFamily(t)
	e.enablePush(t)
	svc := newFakePushService(t)
	e.subscribe(t, alice, svc.srv.URL+"/alice")

	prefs := decode[map[string]bool](t, e.expect(http.StatusOK, "GET", "/api/v1/me/push-prefs", alice.AccessToken, nil))
	if !prefs["arrivals"] || !prefs["pings"] || !prefs["battery"] {
		t.Fatalf("defaults: %v", prefs)
	}
	e.expect(http.StatusOK, "PUT", "/api/v1/me/push-prefs", alice.AccessToken,
		map[string]bool{"arrivals": false, "pings": true, "battery": true})
	got := decode[map[string]bool](t, e.expect(http.StatusOK, "GET", "/api/v1/me/push-prefs", alice.AccessToken, nil))
	if got["arrivals"] {
		t.Fatalf("not stored: %v", got)
	}
	e.ingestAtHome(bob, "k1") // place_enter is muted for alice
	if svc.count("/alice") != 0 {
		t.Fatalf("muted arrivals still pushed: %d", svc.count("/alice"))
	}
	e.expect(http.StatusOK, "PUT", "/api/v1/me/push-prefs", alice.AccessToken,
		map[string]bool{"arrivals": true, "pings": true, "battery": true})
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{
			"lat": 52.5, "lon": 4.9, "recorded_at": e.now.Unix() + 10, "source": "trip", "idempotency_key": "k2",
		}},
	}) // leaves Home
	e.api.pushWG.Wait()
	if svc.count("/alice") != 1 {
		t.Fatalf("unmuted arrivals not pushed: %d", svc.count("/alice"))
	}
	e.expect(http.StatusUnauthorized, "GET", "/api/v1/me/push-prefs", "", nil)
}

func TestPingResultStatesAndPushFlag(t *testing.T) {
	e, alice, bob, fam := pushFamily(t)
	e.enablePush(t)
	fs := &fakeSender{}
	e.api.push = fs
	bobPath := "/api/v1/members/" + bob.User.ID + "/ping"
	ping := func(want int) map[string]any {
		return decode[map[string]any](t, e.expect(want, "POST", bobPath, alice.AccessToken, nil))
	}

	// Fresh location (< 2 min): nothing is sent.
	e.postPoint(bob, "f1", "trip", e.now.Unix())
	if r := ping(http.StatusOK); r["status"] != "fresh" {
		t.Fatalf("fresh: %v", r)
	}
	if len(fs.payload) != 0 {
		t.Fatal("fresh ping must not push")
	}

	// Old location, bob has no push subscription: accepted, flagged.
	e.now = e.now.Add(5 * time.Minute)
	r := ping(http.StatusAccepted)
	if r["status"] != "accepted" || r["target_has_push"] != false || r["ping_id"] == nil || r["expires_at"] == nil {
		t.Fatalf("accepted: %v", r)
	}
	id := int64(r["ping_id"].(float64))
	if int64(r["expires_at"].(float64)) != e.now.Unix()+600 {
		t.Fatalf("ttl: %v", r)
	}
	// A second tap reuses the open ping (same id, no extra push).
	if r2 := ping(http.StatusAccepted); int64(r2["ping_id"].(float64)) != id {
		t.Fatalf("not reused: %v", r2)
	}

	// With a subscription the flag flips and the push carries the ping id, only to bob.
	e.subscribe(t, bob, "http://push.invalid/bob")
	e.subscribe(t, alice, "http://push.invalid/alice")
	e.now = e.now.Add(11 * time.Minute) // first ping expired
	r = ping(http.StatusAccepted)
	if r["target_has_push"] != true {
		t.Fatalf("flag: %v", r)
	}
	e.api.pushWG.Wait()
	if len(fs.payload) != 1 {
		t.Fatalf("pushes: %v", fs.payload)
	}
	var p map[string]any
	_ = json.Unmarshal([]byte(fs.payload[0]), &p)
	if p["kind"] != "ping_request" || p["title"] != "Alice asks where you are" ||
		!strings.HasPrefix(p["body"].(string), "Your location will be shared automatically.") ||
		int64(p["ping_id"].(float64)) == id || p["family_id"] != fam {
		t.Fatalf("ping payload: %v", p)
	}

	// Pings muted by the target: still accepted, nothing pushed.
	e.expect(http.StatusOK, "PUT", "/api/v1/me/push-prefs", bob.AccessToken,
		map[string]bool{"arrivals": true, "pings": false, "battery": true})
	e.now = e.now.Add(11 * time.Minute)
	e.api.pingLimiter = newRateLimiter(100, time.Minute)
	ping(http.StatusAccepted)
	e.api.pushWG.Wait()
	if len(fs.payload) != 1 {
		t.Fatalf("muted ping pushed: %v", fs.payload)
	}

	// Paused: nothing happens.
	e.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", bob.AccessToken, map[string]bool{"paused": true})
	e.now = e.now.Add(11 * time.Minute)
	if r := ping(http.StatusOK); r["status"] != "paused" {
		t.Fatalf("paused: %v", r)
	}
}

func TestWebFixFulfilsPingAndPingLookup(t *testing.T) {
	e, alice, bob, fam := pushFamily(t)
	e.postPoint(bob, "w0", "trip", e.now.Unix())
	e.now = e.now.Add(5 * time.Minute)
	r := decode[map[string]any](t, e.expect(http.StatusAccepted, "POST", "/api/v1/members/"+bob.User.ID+"/ping", alice.AccessToken, nil))
	id := strconv.FormatInt(int64(r["ping_id"].(float64)), 10)
	path := "/api/v1/me/pings/" + id

	info := decode[map[string]any](t, e.expect(http.StatusOK, "GET", path, bob.AccessToken, nil))
	if info["status"] != "pending" || info["requested_by"].(map[string]any)["display_name"] != "Alice" {
		t.Fatalf("pending: %v", info)
	}
	e.expect(http.StatusNotFound, "GET", path, alice.AccessToken, nil) // only the target
	e.expect(http.StatusNotFound, "GET", "/api/v1/me/pings/999", bob.AccessToken, nil)
	e.expect(http.StatusNotFound, "GET", "/api/v1/me/pings/abc", bob.AccessToken, nil)

	e.postPoint(bob, "w1", "web", e.now.Unix()) // the browser fix
	info = decode[map[string]any](t, e.expect(http.StatusOK, "GET", path, bob.AccessToken, nil))
	if info["status"] != "fulfilled" || info["fulfilled_at"] == nil {
		t.Fatalf("fulfilled: %v", info)
	}
	feed := string(e.expect(http.StatusOK, "GET", "/api/v1/families/"+fam+"/events", alice.AccessToken, nil))
	if !strings.Contains(feed, "ping_fulfilled") {
		t.Fatalf("no ping_fulfilled: %s", feed)
	}

	// TTL: an unanswered ping reads as expired.
	e.now = e.now.Add(5 * time.Minute)
	r = decode[map[string]any](t, e.expect(http.StatusAccepted, "POST", "/api/v1/members/"+bob.User.ID+"/ping", alice.AccessToken, nil))
	id2 := strconv.FormatInt(int64(r["ping_id"].(float64)), 10)
	e.now = e.now.Add(11 * time.Minute)
	info = decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/me/pings/"+id2, bob.AccessToken, nil))
	if info["status"] != "expired" {
		t.Fatalf("expired: %v", info)
	}
}
