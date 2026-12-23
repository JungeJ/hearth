package api

import (
	"net/http"
	"testing"
)

// The web app reports the member's time zone (OwnTracks has none): without it days ran from 01:00.
func TestUpdateMeTimeZone(t *testing.T) {
	c := newCoarseEnv(t, "android")
	put := func(status int, body map[string]any) map[string]any {
		t.Helper()
		return decode[map[string]any](t, c.expect(status, "PUT", "/api/v1/me", c.bob.AccessToken, body))
	}
	before := put(http.StatusOK, map[string]any{"display_name": "Bob"})
	if before["tz"] != "UTC" {
		t.Fatalf("default zone %v", before["tz"])
	}
	if u := put(http.StatusOK, map[string]any{"tz": "Europe/Amsterdam"}); u["tz"] != "Europe/Amsterdam" || u["display_name"] != "Bob" {
		t.Fatalf("after tz: %v", u)
	}
	if u := put(http.StatusOK, map[string]any{"display_name": "Bobby"}); u["tz"] != "Europe/Amsterdam" || u["display_name"] != "Bobby" {
		t.Fatalf("after name: %v", u)
	}
	for _, body := range []map[string]any{{}, {"tz": "Mars/Base"}, {"tz": "Local"}, {"tz": ""}, {"tz": "Europe/Paris", "display_name": " "}} {
		put(http.StatusBadRequest, body)
	}
	if u := put(http.StatusOK, map[string]any{"display_name": "Bob"}); u["tz"] != "Europe/Amsterdam" {
		t.Fatalf("a rejected request changed the zone: %v", u)
	}
}
