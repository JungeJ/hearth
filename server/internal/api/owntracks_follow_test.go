package api

import (
	"fmt"
	"net/http"
	"testing"
)

// setWaypointsOf returns the waypoints of the setWaypoints command in out (nil when absent).
func setWaypointsOf(out []map[string]any) []map[string]any {
	for _, c := range ofType(out, "cmd") {
		if c["action"] == "setWaypoints" {
			var wps []map[string]any
			for _, w := range c["waypoints"].(map[string]any)["waypoints"].([]any) {
				wps = append(wps, w.(map[string]any))
			}
			return wps
		}
	}
	return nil
}

func TestOwnTracksIOSFollowRegion(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	famID := e.family(alice, bob)
	ap := e.connectPhone(alice.AccessToken, "ios")
	bp := e.connectPhone(bob.AccessToken, "android")
	now := e.now.Unix()
	e.expect(http.StatusCreated, "POST", "/api/v1/families/"+famID+"/places", alice.AccessToken, map[string]any{
		"name": "Home", "lat": 52.37, "lon": 4.89, "radius_m": 120, "icon": "home",
	})

	// First post: no location yet, so the follow region sits on the first place.
	_, out := e.otPost("alice", ap.Token, map[string]any{"_type": "lwt"})
	wps := setWaypointsOf(out)
	if len(wps) != 2 || wps[0]["desc"] != "Home" {
		t.Fatalf("ios waypoints: %v", wps)
	}
	f := wps[1]
	if f["_type"] != "waypoint" || f["desc"] != "+30" || f["rad"] != float64(50) || f["tst"] != float64(1700000000) ||
		f["lat"] != 52.37 || f["lon"] != 4.89 {
		t.Fatalf("follow waypoint: %v", f)
	}
	// Exactly one resend: nothing afterwards, even with a new location.
	loc := fixture(t, "location-ios.json")
	loc["tst"] = now - 10
	_, out = e.otPost("alice", ap.Token, loc)
	if cmds(out, "clearWaypoints") != 0 || cmds(out, "setWaypoints") != 0 {
		t.Fatalf("resent without change: %v", out)
	}

	// Android gets places only.
	_, out = e.otPost("bob", bp.Token, map[string]any{"_type": "lwt"})
	for _, w := range setWaypointsOf(out) {
		if w["desc"] == "+30" {
			t.Fatalf("android got follow region: %v", w)
		}
	}
	if n := len(setWaypointsOf(out)); n != 1 {
		t.Fatalf("android waypoints = %d", n)
	}

	// A place change re-sends, now centred on the last location.
	e.expect(http.StatusCreated, "POST", "/api/v1/families/"+famID+"/places", alice.AccessToken, map[string]any{
		"name": "Work", "lat": 52.5, "lon": 5.0, "radius_m": 100, "icon": "work",
	})
	_, out = e.otPost("alice", ap.Token, map[string]any{"_type": "lwt"})
	wps = setWaypointsOf(out)
	if len(wps) != 3 || wps[2]["desc"] != "+30" || wps[2]["lat"] != loc["lat"] || wps[2]["lon"] != loc["lon"] {
		t.Fatalf("follow on last location: %v", wps)
	}
}

func TestOwnTracksIOSFollowResendOnce(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ap := e.connectPhone(alice.AccessToken, "ios")
	e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Fam"})
	// Simulate an existing iPhone whose stored hash predates the follow region.
	if _, err := e.st.DB.ExecContext(t.Context(), `UPDATE devices SET owntracks_places_hash = 'old' WHERE id = ?`, ap.DeviceToken.DeviceID); err != nil {
		t.Fatal(err)
	}
	_, out := e.otPost("alice", ap.Token, map[string]any{"_type": "lwt"})
	if cmds(out, "setWaypoints") != 1 {
		t.Fatalf("no resend: %v", out)
	}
	_, out = e.otPost("alice", ap.Token, map[string]any{"_type": "lwt"})
	if cmds(out, "setWaypoints") != 0 || cmds(out, "clearWaypoints") != 0 {
		t.Fatalf("second resend: %v", out)
	}
}

func TestOwnTracksIOSCapsPlacesNearestFirst(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	famID := e.family(alice, bob)
	ap := e.connectPhone(alice.AccessToken, "ios")
	now := e.now.Unix()
	for i := 0; i < 22; i++ {
		e.expect(http.StatusCreated, "POST", "/api/v1/families/"+famID+"/places", alice.AccessToken, map[string]any{
			"name": fmt.Sprintf("P%02d", i), "lat": 52.0 + float64(i)*0.01, "lon": 4.0, "radius_m": 100, "icon": "home",
		})
	}
	loc := fixture(t, "location-ios.json")
	loc["tst"] = now - 10
	loc["lat"], loc["lon"] = 52.0, 4.0 // nearest are P00..P18
	_, out := e.otPost("alice", ap.Token, loc)
	wps := setWaypointsOf(out)
	if len(wps) != 20 || wps[19]["desc"] != "+30" {
		t.Fatalf("expected 19 places + follow, got %d: %v", len(wps), wps)
	}
	for _, w := range wps[:19] {
		if w["desc"] == "P19" || w["desc"] == "P20" || w["desc"] == "P21" {
			t.Fatalf("far place sent: %v", w)
		}
	}
}

func TestOwnTracksFollowTriggerPostStored(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ap := e.connectPhone(alice.AccessToken, "ios")
	loc := fixture(t, "location-ios.json")
	loc["tst"] = e.now.Unix() - 5
	loc["t"] = "C"
	if st, _ := e.otPost("alice", ap.Token, loc); st != http.StatusOK {
		t.Fatalf("post: %d", st)
	}
	if l, err := e.st.GetLastLocation(t.Context(), alice.User.ID); err != nil || l.Source != "owntracks" {
		t.Fatalf("not stored: %v %+v", err, l)
	}
	var trig string
	if err := e.st.DB.QueryRowContext(t.Context(), `SELECT last_trigger FROM devices WHERE id = ?`, ap.DeviceToken.DeviceID).Scan(&trig); err != nil || trig != "C" {
		t.Fatalf("last_trigger = %q (%v)", trig, err)
	}
	// A transition message is acknowledged harmlessly.
	if st, _ := e.otPost("alice", ap.Token, map[string]any{"_type": "transition", "event": "leave", "desc": "+30", "tst": e.now.Unix()}); st != http.StatusOK {
		t.Fatalf("transition: %d", st)
	}
}
