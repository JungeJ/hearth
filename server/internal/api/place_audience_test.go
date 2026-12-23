package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/JungeJ/hearth/server/internal/store"
)

type audPlace struct {
	ID        string   `json:"id"`
	Audience  string   `json:"audience"`
	MemberIDs []string `json:"member_ids"`
}

func (w *wifiEnv) putAudience(token, audience string, ids []string) audPlace {
	w.t.Helper()
	body := map[string]any{"name": "Home", "lat": homeLat, "lon": homeLon, "radius_m": 100, "icon": "home", "audience": audience, "member_ids": ids}
	return decode[audPlace](w.t, w.expect(http.StatusOK, "PUT", "/api/v1/places/"+w.place, token, body))
}

func (w *wifiEnv) lastLoc(uid string) *store.Location {
	w.t.Helper()
	l, err := w.st.GetLastLocation(context.Background(), uid)
	if err != nil {
		w.t.Fatal(err)
	}
	return l
}

func (w *wifiEnv) currentPlace(uid string) *string {
	w.t.Helper()
	ms, err := w.st.GetMemberState(context.Background(), uid)
	if err != nil {
		w.t.Fatal(err)
	}
	return ms.CurrentPlaceID
}

func TestPlaceAudienceValidationAndPermissions(t *testing.T) {
	w := newWifiEnv(t)
	carol := w.register("carol")
	decode[familyResp](t, w.expect(http.StatusCreated, "POST", "/api/v1/families", carol.AccessToken, map[string]string{"name": "Other"}))
	body := func(aud string, ids []string) map[string]any {
		return map[string]any{"name": "School", "lat": 52.0, "lon": 4.0, "radius_m": 100, "icon": "school", "audience": aud, "member_ids": ids}
	}
	// Omitted audience = everyone; ids are ignored for "all".
	p := decode[audPlace](t, w.expect(http.StatusCreated, "POST", "/api/v1/families/"+w.fam+"/places", w.bob.AccessToken,
		map[string]any{"name": "Gym", "lat": 52.0, "lon": 4.0, "radius_m": 100, "icon": "gym"}))
	if p.Audience != "all" || p.MemberIDs == nil || len(p.MemberIDs) != 0 {
		t.Fatalf("default audience: %+v", p)
	}
	if p := decode[audPlace](t, w.expect(http.StatusCreated, "POST", "/api/v1/families/"+w.fam+"/places", w.bob.AccessToken, body("all", []string{w.bob.User.ID}))); len(p.MemberIDs) != 0 {
		t.Fatalf("all must not keep ids: %+v", p)
	}
	// Some, with duplicates collapsed.
	s := decode[audPlace](t, w.expect(http.StatusCreated, "POST", "/api/v1/families/"+w.fam+"/places", w.bob.AccessToken, body("some", []string{w.bob.User.ID, w.bob.User.ID})))
	if s.Audience != "some" || len(s.MemberIDs) != 1 || s.MemberIDs[0] != w.bob.User.ID {
		t.Fatalf("some: %+v", s)
	}
	// Nobody is allowed.
	if n := decode[audPlace](t, w.expect(http.StatusCreated, "POST", "/api/v1/families/"+w.fam+"/places", w.bob.AccessToken, body("some", nil))); n.Audience != "some" || len(n.MemberIDs) != 0 {
		t.Fatalf("nobody: %+v", n)
	}
	// Rejected: unknown id, a member of another family, a bad audience.
	w.expect(http.StatusBadRequest, "POST", "/api/v1/families/"+w.fam+"/places", w.bob.AccessToken, body("some", []string{"nope"}))
	w.expect(http.StatusBadRequest, "POST", "/api/v1/families/"+w.fam+"/places", w.bob.AccessToken, body("some", []string{carol.User.ID}))
	w.expect(http.StatusBadRequest, "PUT", "/api/v1/places/"+s.ID, w.bob.AccessToken, body("some", []string{carol.User.ID}))
	w.expect(http.StatusBadRequest, "POST", "/api/v1/families/"+w.fam+"/places", w.bob.AccessToken, body("friends", nil))
	// A plain member (bob, not owner, not creator of Home) edits audience, Wi-Fi and deletes.
	if a := w.putAudience(w.bob.AccessToken, "some", []string{w.alice.User.ID}); a.Audience != "some" || a.MemberIDs[0] != w.alice.User.ID {
		t.Fatalf("bob sets audience: %+v", a)
	}
	// Another family's member and non-members get 404 on everything.
	for _, tok := range []string{carol.AccessToken} {
		w.expect(http.StatusNotFound, "PUT", "/api/v1/places/"+w.place, tok, body("all", nil))
		w.expect(http.StatusNotFound, "DELETE", "/api/v1/places/"+w.place, tok, nil)
		w.expect(http.StatusNotFound, "POST", "/api/v1/places/"+w.place+"/wifi", tok, map[string]string{"suggestion_id": "x"})
		w.expect(http.StatusNotFound, "DELETE", "/api/v1/places/"+w.place+"/wifi/x", tok, nil)
		w.expect(http.StatusNotFound, "POST", "/api/v1/families/"+w.fam+"/places", tok, body("all", nil))
	}
	// A removed member loses access.
	w.expect(http.StatusNoContent, "DELETE", "/api/v1/families/"+w.fam+"/members/"+w.bob.User.ID, w.alice.AccessToken, nil)
	w.expect(http.StatusNotFound, "PUT", "/api/v1/places/"+w.place, w.bob.AccessToken, body("all", nil))
	w.expect(http.StatusNotFound, "DELETE", "/api/v1/places/"+w.place, w.bob.AccessToken, nil)
	w.expect(http.StatusNotFound, "POST", "/api/v1/places/"+w.place+"/wifi", w.bob.AccessToken, map[string]string{"suggestion_id": "x"})
	w.expect(http.StatusNotFound, "DELETE", "/api/v1/places/"+w.place+"/wifi/x", w.bob.AccessToken, nil)
}

func TestPlaceAudienceFiltersEvaluation(t *testing.T) {
	w := newWifiEnv(t)
	w.putAudience(w.alice.AccessToken, "some", []string{w.bob.User.ID})
	w.post(homeLat, homeLon, 10, "", "")
	if k := w.kinds(); len(k) != 0 || w.currentPlace(w.alice.User.ID) != nil {
		t.Fatalf("non-applicable place produced %v / state %v", k, w.currentPlace(w.alice.User.ID))
	}
	// Applicable for alice: enter, then exit.
	w.putAudience(w.alice.AccessToken, "some", []string{w.alice.User.ID})
	w.post(homeLat, homeLon, 10, "", "")
	if k := w.kinds(); len(k) != 1 || k[0] != "place_enter" {
		t.Fatalf("applicable place: %v", k)
	}
	w.post(farLat, homeLon, 10, "", "")
	if k := w.kinds(); len(k) != 2 {
		t.Fatalf("exit: %v", k)
	}
}

func TestPlaceAudienceRemovalClearsStateSilently(t *testing.T) {
	for _, tc := range []struct {
		name string
		ids  []string
	}{{"all to some", []string{}}, {"some without her", []string{"bob"}}} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWifiEnv(t)
			w.post(homeLat, homeLon, 10, "", "")
			if w.currentPlace(w.alice.User.ID) == nil {
				t.Fatal("alice should be inside Home")
			}
			ids := tc.ids
			if len(ids) == 1 {
				ids = []string{w.bob.User.ID}
			}
			w.putAudience(w.alice.AccessToken, "some", ids)
			if w.currentPlace(w.alice.User.ID) != nil {
				t.Fatal("current place not cleared")
			}
			if k := w.kinds(); len(k) != 1 || k[0] != "place_enter" {
				t.Fatalf("clearing must not add exit events/notifications: %v", k)
			}
			var n int
			_ = w.st.DB.QueryRow(`SELECT COUNT(*) FROM place_events WHERE kind = 'exit'`).Scan(&n)
			if n != 0 {
				t.Fatalf("exit events: %d", n)
			}
			// Member summary shows no current place.
			raw := w.expect(http.StatusOK, "GET", "/api/v1/members/"+w.alice.User.ID+"/location", w.bob.AccessToken, nil)
			if strings.Contains(string(raw), `"current_place":{`) {
				t.Fatalf("summary still shows a place: %s", raw)
			}
			// A later point inside Home does not re-enter.
			w.post(homeLat, homeLon, 10, "", "")
			if k := w.kinds(); len(k) != 1 {
				t.Fatalf("re-entered: %v", k)
			}
		})
	}
}

func TestPlaceAudienceWifiAnchorNotPinned(t *testing.T) {
	w := newWifiEnv(t)
	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
	w.anchor()
	w.putAudience(w.alice.AccessToken, "some", []string{w.bob.User.ID})
	w.post(farLat, homeLon, 10, "HomeNet", wifiBSSID)
	if l := w.lastLoc(w.alice.User.ID); l.Lat != farLat {
		t.Fatalf("non-applicable anchor pinned the point to %v", l.Lat)
	}
	w.putAudience(w.alice.AccessToken, "all", nil)
	w.post(farLat, homeLon, 10, "HomeNet", wifiBSSID)
	if l := w.lastLoc(w.alice.User.ID); l.Lat != homeLat {
		t.Fatalf("applicable anchor should pin, got %v", l.Lat)
	}
}

func TestPlaceAudienceWaypointsPerDevice(t *testing.T) {
	w := newWifiEnv(t)
	bobPhone := w.connectPhone(w.bob.AccessToken, "android")
	sync := func(user, tok string) (clear, set int) {
		_, out := w.otPost(user, tok, map[string]any{"_type": "lwt"})
		return cmds(out, "clearWaypoints"), cmds(out, "setWaypoints")
	}
	if c, s := sync("alice", w.phone.Token); c != 1 || s != 1 {
		t.Fatalf("alice initial: %d %d", c, s)
	}
	if c, s := sync("bob", bobPhone.Token); c != 1 || s != 1 {
		t.Fatalf("bob initial: %d %d", c, s)
	}
	// Restrict to bob: alice's phone loses the region, bob's phone is unchanged.
	w.putAudience(w.alice.AccessToken, "some", []string{w.bob.User.ID})
	if c, s := sync("alice", w.phone.Token); c != 1 || s != 0 {
		t.Fatalf("alice after restrict: %d %d", c, s)
	}
	if c, s := sync("bob", bobPhone.Token); c != 1 || s != 1 { // audience is part of the hash: resent once
		t.Fatalf("bob after restrict: %d %d", c, s)
	}
	if c, s := sync("bob", bobPhone.Token); c != 0 || s != 0 {
		t.Fatalf("bob unchanged: %d %d", c, s)
	}
	// Widen to both: alice gets it back.
	w.putAudience(w.alice.AccessToken, "some", []string{w.bob.User.ID, w.alice.User.ID})
	if c, s := sync("alice", w.phone.Token); c != 1 || s != 1 {
		t.Fatalf("alice after widen: %d %d", c, s)
	}
}

func TestPlaceAudienceMemberLeavesDoesNotWiden(t *testing.T) {
	w := newWifiEnv(t)
	w.putAudience(w.alice.AccessToken, "some", []string{w.bob.User.ID})
	w.expect(http.StatusNoContent, "DELETE", "/api/v1/families/"+w.fam+"/members/"+w.bob.User.ID, w.bob.AccessToken, nil)
	var places struct {
		Places []audPlace `json:"places"`
	}
	places = decode[struct {
		Places []audPlace `json:"places"`
	}](t, w.expect(http.StatusOK, "GET", "/api/v1/families/"+w.fam+"/places", w.alice.AccessToken, nil))
	if len(places.Places) != 1 || places.Places[0].Audience != "some" || len(places.Places[0].MemberIDs) != 0 {
		t.Fatalf("after leaving: %+v", places)
	}
	w.post(homeLat, homeLon, 10, "", "")
	if k := w.kinds(); len(k) != 0 {
		t.Fatalf("place applies to nobody but produced %v", k)
	}
	// Re-joining does not bring the old choice back either.
	var n int
	_ = w.st.DB.QueryRow(`SELECT COUNT(*) FROM place_members`).Scan(&n)
	if n != 0 {
		t.Fatalf("place_members rows left: %d", n)
	}
}

func TestPlaceAudienceMigrationDefaultAndStats(t *testing.T) {
	w := newWifiEnv(t)
	// A row inserted the way the pre-0009 code did gets audience "all".
	if _, err := w.st.DB.Exec(`INSERT INTO places (id, family_id, name, lat, lon, radius_m, icon, created_by, created_at)
		VALUES ('old', ?, 'Old', 1, 1, 100, 'pin', '', 1)`, w.fam); err != nil {
		t.Fatal(err)
	}
	p, err := w.st.GetPlace(context.Background(), "old")
	if err != nil || p.Audience != "all" || !p.AppliesTo(w.alice.User.ID) || !p.AppliesTo("anyone") {
		t.Fatalf("legacy place: %+v %v", p, err)
	}
	// Place stats list only applicable members.
	w.putAudience(w.alice.AccessToken, "some", []string{w.bob.User.ID})
	raw := w.expect(http.StatusOK, "GET", "/api/v1/places/"+w.place+"/stats?date=2026-12-14", w.alice.AccessToken, nil)
	if strings.Contains(string(raw), w.alice.User.ID) || !strings.Contains(string(raw), w.bob.User.ID) {
		t.Fatalf("stats members: %s", raw)
	}
}
