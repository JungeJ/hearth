package api

import (
	"net/http"
	"testing"
)

type wifiGroupResp struct {
	Suggestions []struct {
		ID           string `json:"suggestion_id"`
		Label        string `json:"label"`
		AccessPoints int    `json:"access_points"`
		Points       int64  `json:"points"`
	} `json:"suggestions"`
}

func (w *wifiEnv) anchorCount() int {
	w.t.Helper()
	var n int
	if err := w.st.DB.QueryRow(`SELECT COUNT(*) FROM place_wifi WHERE place_id = ?`, w.place).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *wifiEnv) suggestions() wifiGroupResp {
	w.t.Helper()
	return decode[wifiGroupResp](w.t, w.expect(http.StatusOK, "GET", "/api/v1/places/"+w.place+"/wifi/suggestions", w.bob.AccessToken, nil))
}

func TestWifiGroupedByNetworkName(t *testing.T) {
	w := newWifiEnv(t)
	for _, b := range []string{"aa:bb:cc:00:00:01", "aa:bb:cc:00:00:02", "aa:bb:cc:00:00:03"} {
		w.post(homeLat, homeLon, 10, "HomeNet", b)
	}
	w.post(homeLat, homeLon, 10, "", "aa:bb:cc:00:00:04") // hidden network
	w.post(homeLat, homeLon, 10, "", "aa:bb:cc:00:00:05") // another hidden one stays separate
	sugs := w.suggestions()
	if len(sugs.Suggestions) != 3 {
		t.Fatalf("suggestions: %+v", sugs)
	}
	home := sugs.Suggestions[0]
	if home.Label != "HomeNet" || home.AccessPoints != 3 || home.Points != 3 {
		t.Fatalf("grouped: %+v", home)
	}
	for _, s := range sugs.Suggestions[1:] {
		if s.Label != "Unnamed network" || s.AccessPoints != 1 {
			t.Fatalf("hidden: %+v", s)
		}
	}
	// One request adds all three access points.
	w.expect(http.StatusCreated, "POST", "/api/v1/places/"+w.place+"/wifi", w.alice.AccessToken, map[string]string{"suggestion_id": home.ID})
	if n := w.anchorCount(); n != 3 {
		t.Fatalf("anchors: %d", n)
	}
	list := decode[struct {
		Wifi []struct {
			ID           string `json:"id"`
			Label        string `json:"label"`
			AccessPoints int    `json:"access_points"`
		} `json:"wifi"`
	}](t, w.expect(http.StatusOK, "GET", "/api/v1/places/"+w.place+"/wifi", w.bob.AccessToken, nil))
	if len(list.Wifi) != 1 || list.Wifi[0].Label != "HomeNet" || list.Wifi[0].AccessPoints != 3 {
		t.Fatalf("anchor list: %+v", list)
	}
	// One request removes all of them.
	w.expect(http.StatusNoContent, "DELETE", "/api/v1/places/"+w.place+"/wifi/"+list.Wifi[0].ID, w.bob.AccessToken, nil)
	if n := w.anchorCount(); n != 0 {
		t.Fatalf("anchors left: %d", n)
	}
	// A hidden network is added and removed on its own.
	w.expect(http.StatusCreated, "POST", "/api/v1/places/"+w.place+"/wifi", w.alice.AccessToken, map[string]string{"suggestion_id": sugs.Suggestions[1].ID})
	if n := w.anchorCount(); n != 1 {
		t.Fatalf("hidden anchors: %d", n)
	}
}

func TestWifiAutoExtendAnchors(t *testing.T) {
	w := newWifiEnv(t)
	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
	w.anchor()
	// A new access point of the anchored network, seen at the place, is added.
	w.post(homeLat, homeLon, 10, "HomeNet", "aa:bb:cc:99:99:01")
	if n := w.anchorCount(); n != 2 {
		t.Fatalf("auto-extend: %d anchors", n)
	}
	var label, by string
	if err := w.st.DB.QueryRow(`SELECT label, added_by FROM place_wifi WHERE bssid_hash = ?`, w.api.wifiHash("aa:bb:cc:99:99:01")).Scan(&label, &by); err != nil || label != "HomeNet" || by != w.alice.User.ID {
		t.Fatalf("extended row: %q %q %v", label, by, err)
	}
	// Another network name is not.
	w.post(homeLat, homeLon, 10, "Neighbour", "aa:bb:cc:99:99:02")
	if n := w.anchorCount(); n != 2 {
		t.Fatalf("different SSID extended: %d", n)
	}
	// Seen again: no duplicates.
	w.post(homeLat, homeLon, 10, "HomeNet", "aa:bb:cc:99:99:01")
	if n := w.anchorCount(); n != 2 {
		t.Fatalf("duplicate: %d", n)
	}
	// Not for a place that does not apply to the member.
	w.putAudience(w.alice.AccessToken, "some", []string{w.bob.User.ID})
	w.post(homeLat, homeLon, 10, "HomeNet", "aa:bb:cc:99:99:03")
	if n := w.anchorCount(); n != 2 {
		t.Fatalf("non-applicable place extended: %d", n)
	}
}
