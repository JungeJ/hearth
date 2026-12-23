package api

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/JungeJ/hearth/server/internal/store"
)

const (
	homeLat   = 52.3702
	homeLon   = 4.8952
	farLat    = 52.3702 + 0.00495 // ~550 m north
	wifiBSSID = "AA:BB:CC:11:22:33"
)

type wifiEnv struct {
	*testEnv
	alice, bob tokenResp
	fam, place string
	phone      deviceTokenCreatedResp
}

func newWifiEnv(t *testing.T) *wifiEnv {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	w := &wifiEnv{testEnv: e, alice: alice, bob: bob}
	w.fam = e.family(alice, bob)
	p := decode[placeResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+w.fam+"/places", alice.AccessToken,
		map[string]any{"name": "Home", "lat": homeLat, "lon": homeLon, "radius_m": 100, "icon": "home"}))
	w.place = p.ID
	w.phone = e.connectPhone(alice.AccessToken, "android")
	return w
}

var tstSeq int64

// post sends one OwnTracks fix for alice; wifi may be nil (no network info).
func (w *wifiEnv) post(lat, lon, acc float64, ssid, bssid string) {
	w.t.Helper()
	w.postConn(lat, lon, acc, ssid, bssid, "")
}

// postConn is post with an OwnTracks conn code ("w", "m", "o"; "" omits it).
func (w *wifiEnv) postConn(lat, lon, acc float64, ssid, bssid, conn string) {
	w.t.Helper()
	tstSeq++
	msg := map[string]any{"_type": "location", "lat": lat, "lon": lon, "acc": acc, "tst": w.now.Unix() - 3000 + tstSeq*10}
	if conn != "" {
		msg["conn"] = conn
	}
	if bssid != "" {
		msg["BSSID"] = bssid
	}
	if ssid != "" {
		msg["SSID"] = ssid
	}
	if st, _ := w.otPost("alice", w.phone.Token, msg); st != http.StatusOK {
		w.t.Fatalf("post: %d", st)
	}
}

func (w *wifiEnv) kinds() []string {
	w.t.Helper()
	var out []string
	for _, e := range decode[feedResp](w.t, w.expect(http.StatusOK, "GET", "/api/v1/families/"+w.fam+"/events", w.alice.AccessToken, nil)).Entries {
		if e.Kind == "place_enter" || e.Kind == "place_exit" {
			out = append(out, e.Kind)
		}
	}
	return out
}

func (w *wifiEnv) anchor() {
	w.t.Helper()
	var sugs struct {
		Suggestions []struct {
			ID    string `json:"suggestion_id"`
			Label string `json:"label"`
		} `json:"suggestions"`
	}
	sugs = decode[struct {
		Suggestions []struct {
			ID    string `json:"suggestion_id"`
			Label string `json:"label"`
		} `json:"suggestions"`
	}](w.t, w.expect(http.StatusOK, "GET", "/api/v1/places/"+w.place+"/wifi/suggestions", w.bob.AccessToken, nil))
	if len(sugs.Suggestions) != 1 {
		w.t.Fatalf("suggestions: %+v", sugs)
	}
	w.expect(http.StatusCreated, "POST", "/api/v1/places/"+w.place+"/wifi", w.alice.AccessToken, map[string]string{"suggestion_id": sugs.Suggestions[0].ID})
}

func TestWifiHash(t *testing.T) {
	e := newEnv(t)
	h := e.api.wifiHash(wifiBSSID)
	if len(h) != 64 || h != e.api.wifiHash(strings.ToLower(wifiBSSID)) || strings.Contains(h, "aabbcc") {
		t.Fatalf("hash %q", h)
	}
	if h == e.api.wifiHash("aa:bb:cc:11:22:34") {
		t.Fatal("different BSSIDs collide")
	}
	for _, bad := range []string{"", "02:00:00:00:00:00", "00:00:00:00:00:00", "garbage", "aa:bb:cc:11:22", "aa:bb:cc:11:22:33:44", "aa:bbb:cc:11:22:33", "aa::cc:11:22:33", "0:1a:2b:3:4", "zz:bb:cc:11:22:33"} {
		if e.api.wifiHash(bad) != "" {
			t.Fatalf("%q should be ignored", bad)
		}
	}
	// Same router, same hash from Android (padded) and iOS (leading zeros dropped); '-' also accepted.
	if e.api.wifiHash("00:1a:2b:03:04:05") == "" || e.api.wifiHash("00:1a:2b:03:04:05") != e.api.wifiHash("0:1a:2b:3:4:5") ||
		e.api.wifiHash("00:1A:2B:03:04:05") != e.api.wifiHash("0-1a-2b-3-4-5") {
		t.Fatal("padded and unpadded BSSIDs must hash alike")
	}
	if e.api.wifiHash("0:0:0:0:0:0") != "" || e.api.wifiHash("2:0:0:0:0:0") != "" {
		t.Fatal("placeholders must stay ignored after normalisation")
	}
	if cleanSSID("  "+strings.Repeat("é", 40)) != strings.Repeat("é", 32) || cleanSSID("a\xffb") != "" {
		t.Fatal("cleanSSID")
	}
}

func TestWifiSuggestionsAndPermissions(t *testing.T) {
	w := newWifiEnv(t)
	// Outside the place: nothing is suggested.
	w.post(farLat, homeLon, 10, "Elsewhere", "11:22:33:44:55:66")
	// Redacted / malformed networks are ignored even inside the place.
	w.post(homeLat, homeLon, 10, "Hidden", "02:00:00:00:00:00")
	w.post(homeLat, homeLon, 10, "Bad", "nonsense")
	w.post(homeLat, homeLon, 10, "", "")
	var empty struct {
		Suggestions []any `json:"suggestions"`
	}
	empty = decode[struct {
		Suggestions []any `json:"suggestions"`
	}](t, w.expect(http.StatusOK, "GET", "/api/v1/places/"+w.place+"/wifi/suggestions", w.bob.AccessToken, nil))
	if len(empty.Suggestions) != 0 {
		t.Fatalf("unexpected suggestions: %+v", empty)
	}

	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
	raw := w.expect(http.StatusOK, "GET", "/api/v1/places/"+w.place+"/wifi/suggestions", w.bob.AccessToken, nil)
	if !strings.Contains(string(raw), `"label":"HomeNet"`) || !strings.Contains(string(raw), `"points":2`) || strings.Contains(strings.ToLower(string(raw)), "aa:bb") {
		t.Fatalf("suggestions: %s", raw)
	}

	// bob is a plain member (not owner, not creator): can read, add and delete.
	var sug struct {
		Suggestions []struct {
			ID string `json:"suggestion_id"`
		} `json:"suggestions"`
	}
	sug = decode[struct {
		Suggestions []struct {
			ID string `json:"suggestion_id"`
		} `json:"suggestions"`
	}](t, raw)
	id := sug.Suggestions[0].ID
	w.expect(http.StatusBadRequest, "POST", "/api/v1/places/"+w.place+"/wifi", w.alice.AccessToken, map[string]string{"suggestion_id": "nope"})
	carol := w.register("carol")
	w.expect(http.StatusNotFound, "GET", "/api/v1/places/"+w.place+"/wifi", carol.AccessToken, nil)
	w.expect(http.StatusNotFound, "GET", "/api/v1/places/"+w.place+"/wifi/suggestions", carol.AccessToken, nil)
	w.expect(http.StatusNotFound, "GET", "/api/v1/places/nope/wifi", w.alice.AccessToken, nil)

	w.expect(http.StatusCreated, "POST", "/api/v1/places/"+w.place+"/wifi", w.alice.AccessToken, map[string]string{"suggestion_id": id})
	list := w.expect(http.StatusOK, "GET", "/api/v1/places/"+w.place+"/wifi", w.bob.AccessToken, nil)
	if !strings.Contains(string(list), `"label":"HomeNet"`) {
		t.Fatalf("list: %s", list)
	}
	// Added networks leave the suggestions.
	after := decode[struct {
		Suggestions []any `json:"suggestions"`
	}](t, w.expect(http.StatusOK, "GET", "/api/v1/places/"+w.place+"/wifi/suggestions", w.bob.AccessToken, nil))
	if len(after.Suggestions) != 0 {
		t.Fatalf("anchored network still suggested")
	}
	list2 := decode[struct {
		Wifi []struct {
			ID string `json:"id"`
		} `json:"wifi"`
	}](t, list)
	aid := list2.Wifi[0].ID
	w.expect(http.StatusNoContent, "DELETE", "/api/v1/places/"+w.place+"/wifi/"+aid, w.bob.AccessToken, nil)
	w.expect(http.StatusNotFound, "DELETE", "/api/v1/places/"+w.place+"/wifi/"+aid, w.alice.AccessToken, nil)
}

func TestWifiAnyMemberCanEdit(t *testing.T) {
	w := newWifiEnv(t)
	// any member may manage a place's Wi-Fi, whoever created the place.
	p := decode[placeResp](t, w.expect(http.StatusCreated, "POST", "/api/v1/families/"+w.fam+"/places", w.bob.AccessToken,
		map[string]any{"name": "Gym", "lat": 52.4, "lon": 4.9, "radius_m": 80, "icon": "gym"}))
	w.expect(http.StatusBadRequest, "POST", "/api/v1/places/"+p.ID+"/wifi", w.bob.AccessToken, map[string]string{"suggestion_id": "x"})
	w.expect(http.StatusBadRequest, "POST", "/api/v1/places/"+p.ID+"/wifi", w.alice.AccessToken, map[string]string{"suggestion_id": "x"})
}

func TestWifiAnchoringNoFalseExit(t *testing.T) {
	w := newWifiEnv(t)
	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID) // enters Home, records the sighting
	w.anchor()

	// Raw BSSID is never stored: neither in the DB files nor as a plain column value.
	for _, suffix := range []string{"", "-wal"} {
		b, _ := os.ReadFile(w.api.cfg.DBPath + suffix)
		if bytes.Contains(bytes.ToLower(b), []byte("aa:bb:cc:11:22:33")) {
			t.Fatalf("raw BSSID found in database file%s", suffix)
		}
	}

	// The owner's scenario: at home on home Wi-Fi, one bad fix 550 m away with good claimed accuracy.
	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
	w.post(farLat, homeLon, 20, "HomeNet", wifiBSSID)
	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
	if k := w.kinds(); len(k) != 1 || k[0] != "place_enter" {
		t.Fatalf("expected a single enter, got %v", k)
	}

	// The far fix is stored pinned to Home's centre with the radius as accuracy; the raw fix is kept.
	db := w.st.DB
	var lat, acc, rawLat float64
	if err := db.QueryRow(`SELECT lat, accuracy_m, raw_lat FROM locations WHERE raw_lat > ? ORDER BY recorded_at LIMIT 1`, homeLat+0.004).
		Scan(&lat, &acc, &rawLat); err != nil {
		t.Fatalf("pinned row: %v", err)
	}
	if lat != homeLat || acc != 100 || rawLat != farLat {
		t.Fatalf("pinned %v acc %v raw %v", lat, acc, rawLat)
	}
	var hash sql.NullString
	if err := db.QueryRow(`SELECT wifi_hash FROM locations ORDER BY recorded_at DESC LIMIT 1`).Scan(&hash); err != nil || len(hash.String) != 64 {
		t.Fatalf("wifi_hash %v %v", hash, err)
	}
	last, _ := w.st.GetLastLocation(context.Background(), w.alice.User.ID)
	if last.Lat != homeLat || last.Lon != homeLon {
		t.Fatalf("last location not pinned: %v,%v", last.Lat, last.Lon)
	}
	loc := string(w.expect(http.StatusOK, "GET", "/api/v1/members/"+w.alice.User.ID+"/location", w.bob.AccessToken, nil))
	if !strings.Contains(loc, `"place"`) && !strings.Contains(loc, w.place) {
		t.Fatalf("member not at the place: %s", loc)
	}

	// Without the anchored network a genuinely far fix still ends the stay (rules unchanged).
	w.post(farLat, homeLon, 20, "", "")
	if k := w.kinds(); len(k) != 2 || strings.Join(k, ",") != "place_enter,place_exit" && strings.Join(k, ",") != "place_exit,place_enter" {
		t.Fatalf("expected exit after a non-anchored far fix, got %v", k)
	}
}

func TestWifiAnchorEntersImmediately(t *testing.T) {
	w := newWifiEnv(t)
	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
	w.anchor()
	w.post(farLat, homeLon, 20, "", "") // leave
	if k := w.kinds(); len(k) != 2 {
		t.Fatalf("setup: %v", k)
	}
	// Back on home Wi-Fi with a poor, far fix: arrival is detected by the network alone.
	w.post(farLat, homeLon, 400, "HomeNet", wifiBSSID)
	if k := w.kinds(); len(k) != 3 {
		t.Fatalf("expected enter by Wi-Fi, got %v", k)
	}
}

func TestWifiOtherFamilyAnchorsNeverMatch(t *testing.T) {
	w := newWifiEnv(t)
	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
	w.anchor()

	// Carol has her own family and a place at the same spot but no anchor: same BSSID is ignored.
	carol := w.register("carol")
	cf := decode[familyResp](t, w.expect(http.StatusCreated, "POST", "/api/v1/families", carol.AccessToken, map[string]string{"name": "C"}))
	w.expect(http.StatusCreated, "POST", "/api/v1/families/"+cf.ID+"/places", carol.AccessToken,
		map[string]any{"name": "Home", "lat": homeLat, "lon": homeLon, "radius_m": 100, "icon": "home"})
	cp := w.connectPhone(carol.AccessToken, "android")
	tstSeq++
	if st, _ := w.otPost("carol", cp.Token, map[string]any{"_type": "location", "lat": farLat, "lon": homeLon, "acc": 10,
		"tst": w.now.Unix() - 100, "BSSID": wifiBSSID, "SSID": "HomeNet"}); st != http.StatusOK {
		t.Fatalf("post: %d", st)
	}
	var n int
	_ = w.st.DB.QueryRow(`SELECT COUNT(*) FROM locations WHERE user_id = ? AND raw_lat IS NOT NULL`, carol.User.ID).Scan(&n)
	if n != 0 {
		t.Fatal("another family's anchor pinned a point")
	}
	var lat float64
	_ = w.st.DB.QueryRow(`SELECT lat FROM locations WHERE user_id = ?`, carol.User.ID).Scan(&lat)
	if lat != farLat {
		t.Fatalf("carol's point moved: %v", lat)
	}
}

func TestWifiSightingsPruned(t *testing.T) {
	w := newWifiEnv(t)
	ctx := context.Background()
	now := w.now.Unix()
	if err := w.st.RecordWifiSighting(ctx, w.place, w.alice.User.ID, "h-old", "Old", now-15*86400); err != nil {
		t.Fatal(err)
	}
	if err := w.st.RecordWifiSighting(ctx, w.place, w.alice.User.ID, "h-new", "New", now-86400); err != nil {
		t.Fatal(err)
	}
	counts, err := w.st.Prune(ctx, now, 30)
	if err != nil || counts["wifi_sightings"] != 1 {
		t.Fatalf("prune: %v %v", counts, err)
	}
	// Deleting the place removes its anchors and sightings.
	_ = w.st.AddPlaceWifi(ctx, &store.PlaceWifi{PlaceID: w.place, BSSIDHash: "h-new", Label: "New", AddedBy: w.alice.User.ID, CreatedAt: now})
	w.expect(http.StatusNoContent, "DELETE", "/api/v1/places/"+w.place, w.alice.AccessToken, nil)
	var n int
	_ = w.st.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM place_wifi) + (SELECT COUNT(*) FROM wifi_sightings)`).Scan(&n)
	if n != 0 {
		t.Fatalf("rows left after place delete: %d", n)
	}
}

func (w *wifiEnv) sightings(placeID string) int {
	w.t.Helper()
	var n int
	if err := w.st.DB.QueryRow(`SELECT COUNT(1) FROM wifi_sightings WHERE place_id = ?`, placeID).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func TestWifiSightingNearButOutsidePlace(t *testing.T) {
	w := newWifiEnv(t)
	nearLat := homeLat + 0.0015 // ~167 m north: outside the 100 m radius, within max(250, 2.5R)
	w.post(nearLat, homeLon, 10, "HomeNet", wifiBSSID)
	if n := w.sightings(w.place); n != 1 {
		t.Fatalf("expected a sighting for a point near the place, got %d", n)
	}
	raw := w.expect(http.StatusOK, "GET", "/api/v1/places/"+w.place+"/wifi/suggestions", w.bob.AccessToken, nil)
	if !strings.Contains(string(raw), `"label":"HomeNet"`) {
		t.Fatalf("suggestions: %s", raw)
	}
	// 2 km away: nothing.
	w.post(homeLat+0.018, homeLon, 10, "Far", "11:22:33:44:55:66")
	if n := w.sightings(w.place); n != 1 {
		t.Fatalf("a point 2 km away must not create a sighting, got %d", n)
	}
}

func TestWifiSightingPicksNearestPlace(t *testing.T) {
	w := newWifiEnv(t)
	other := decode[placeResp](t, w.expect(http.StatusCreated, "POST", "/api/v1/families/"+w.fam+"/places", w.alice.AccessToken,
		map[string]any{"name": "Work", "lat": homeLat + 0.0036, "lon": homeLon, "radius_m": 100, "icon": "star"})) // ~400 m north of Home
	// ~200 m north of Home = ~200 m south of Work, slightly nearer Home; both within 250 m.
	w.post(homeLat+0.0017, homeLon, 10, "Net", wifiBSSID)
	if w.sightings(w.place) != 1 || w.sightings(other.ID) != 0 {
		t.Fatalf("nearest place not chosen: home=%d work=%d", w.sightings(w.place), w.sightings(other.ID))
	}
	// Closer to Work: that one wins.
	w.post(homeLat+0.0020, homeLon, 10, "Net", wifiBSSID)
	if w.sightings(other.ID) != 1 {
		t.Fatalf("expected Work sighting, got %d", w.sightings(other.ID))
	}
}

func TestWifiSightingRadiusScales(t *testing.T) {
	w := newWifiEnv(t)
	big := decode[placeResp](t, w.expect(http.StatusCreated, "POST", "/api/v1/families/"+w.fam+"/places", w.alice.AccessToken,
		map[string]any{"name": "Campus", "lat": 52.5, "lon": 4.9, "radius_m": 400, "icon": "star"}))
	w.post(52.5+0.008, 4.9, 10, "Net", wifiBSSID) // ~890 m: inside 2.5 x 400 = 1000 m, outside the radius
	if w.sightings(big.ID) != 1 {
		t.Fatalf("expected a sighting within 2.5 x radius")
	}
}

func TestWifiSightingAnchoredPointKeepsItsPlace(t *testing.T) {
	w := newWifiEnv(t)
	w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
	w.anchor()
	before := w.sightings(w.place)
	w.post(farLat, homeLon, 20, "HomeNet", wifiBSSID) // anchored: pinned at Home, so inside
	if n := w.sightings(w.place); n != before+1 {
		t.Fatalf("anchored point: sightings %d -> %d", before, n)
	}
}

type diagRow struct {
	conn, ssid sql.NullString
	at         sql.NullInt64
}

func (w *wifiEnv) diag() diagRow {
	w.t.Helper()
	var d diagRow
	if err := w.st.DB.QueryRow(`SELECT last_conn, last_wifi_ssid, last_wifi_at FROM devices WHERE id = ?`, w.phone.DeviceToken.DeviceID).
		Scan(&d.conn, &d.ssid, &d.at); err != nil {
		w.t.Fatal(err)
	}
	return d
}

func TestDeviceWifiDiagnostics(t *testing.T) {
	w := newWifiEnv(t)
	base := w.now.Unix() - 1000
	send := func(tst int64, conn, ssid, bssid string) {
		msg := map[string]any{"_type": "location", "lat": homeLat, "lon": homeLon, "acc": 10, "tst": tst}
		if conn != "" {
			msg["conn"] = conn
		}
		if ssid != "" {
			msg["SSID"] = ssid
		}
		if bssid != "" {
			msg["BSSID"] = bssid
		}
		if st, _ := w.otPost("alice", w.phone.Token, msg); st != http.StatusOK {
			t.Fatalf("post %d", st)
		}
	}
	if d := w.diag(); d.conn.Valid || d.ssid.Valid || d.at.Valid {
		t.Fatalf("fresh device: %+v", d)
	}
	send(base+100, "w", "HomeNet", wifiBSSID)
	if d := w.diag(); d.conn.String != "w" || d.ssid.String != "HomeNet" || d.at.Int64 != base+100 {
		t.Fatalf("after wifi post: %+v", d)
	}
	// Mobile post without Wi-Fi: conn changes, last Wi-Fi stays.
	send(base+200, "m", "", "")
	if d := w.diag(); d.conn.String != "m" || d.ssid.String != "HomeNet" || d.at.Int64 != base+100 {
		t.Fatalf("after mobile post: %+v", d)
	}
	// Placeholder BSSID: no SSID recorded; junk conn ignored.
	send(base+250, "zzz", "Hidden", "02:00:00:00:00:00")
	if d := w.diag(); d.conn.String != "m" || d.ssid.String != "HomeNet" {
		t.Fatalf("after redacted post: %+v", d)
	}
	// An older replayed post must not overwrite anything.
	send(base+50, "o", "Old", "11:22:33:44:55:66")
	if d := w.diag(); d.conn.String != "m" || d.ssid.String != "HomeNet" || d.at.Int64 != base+100 {
		t.Fatalf("stale replay overwrote diagnostics: %+v", d)
	}
	// Exposed on the phones list; raw BSSID never appears anywhere.
	list := string(w.expect(http.StatusOK, "GET", "/api/v1/me/device-tokens", w.alice.AccessToken, nil))
	if !strings.Contains(list, `"last_conn":"m"`) || !strings.Contains(list, `"last_wifi_ssid":"HomeNet"`) || !strings.Contains(list, `"last_wifi_at":`) {
		t.Fatalf("device-tokens: %s", list)
	}
	exp := string(w.expect(http.StatusOK, "GET", "/api/v1/me/export", w.alice.AccessToken, nil))
	if !strings.Contains(exp, `"last_wifi_ssid":"HomeNet"`) || !strings.Contains(exp, `"last_conn":"m"`) {
		t.Fatalf("export lacks diagnostics")
	}
	for _, s := range []string{list, exp} {
		if strings.Contains(strings.ToLower(s), "aa:bb:cc:11:22:33") {
			t.Fatal("raw BSSID leaked")
		}
	}
	for _, suffix := range []string{"", "-wal"} {
		b, _ := os.ReadFile(w.api.cfg.DBPath + suffix)
		if bytes.Contains(bytes.ToLower(b), []byte("aa:bb:cc:11:22:33")) {
			t.Fatalf("raw BSSID in database file%s", suffix)
		}
	}
}

func TestCleanConn(t *testing.T) {
	for in, want := range map[string]string{"w": "w", "m": "m", "o": "o", "": "", "x": "", "wifi": ""} {
		if cleanConn(in) != want {
			t.Fatalf("cleanConn(%q)", in)
		}
	}
}

// Leaving a place that has Wi-Fi: another network or mobile data lets a point just outside the radius
// end the stay (d - acc >= R); without Wi-Fi evidence the 1.5*R rule still applies.
func TestWifiOffNetworkExitsEarly(t *testing.T) {
	const midLat = homeLat + 0.0027 // ~300 m north, radius 100: 300-170 = 130 (>= R, < 1.5R)
	cases := []struct {
		name      string
		anchored  bool
		ssid, bss string
		conn      string
		exit      bool
	}{
		{"mobile data", true, "", "", "m", true},
		{"other network", true, "Cafe", "11:22:33:44:55:66", "w", true},
		{"no wifi info", true, "", "", "", false},
		{"wifi redacted", true, "", "", "w", false},
		{"still on the home network", true, "HomeNet", wifiBSSID, "m", false},
		{"place without anchors", false, "", "", "m", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWifiEnv(t)
			w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
			if c.anchored {
				w.anchor()
			}
			w.postConn(midLat, homeLon, 170, c.ssid, c.bss, c.conn)
			k := w.kinds()
			if got := len(k) == 2; got != c.exit {
				t.Fatalf("exit=%v want %v (%v)", got, c.exit, k)
			}
		})
	}

	t.Run("accuracy too poor", func(t *testing.T) {
		w := newWifiEnv(t)
		w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
		w.anchor()
		w.postConn(homeLat+0.0018, homeLon, 150, "", "", "m") // 200 m, acc 150: 50 < R
		if k := w.kinds(); len(k) != 1 {
			t.Fatalf("no exit expected: %v", k)
		}
	})

	t.Run("timeline shows the away block", func(t *testing.T) {
		w := newWifiEnv(t)
		w.post(homeLat, homeLon, 10, "HomeNet", wifiBSSID)
		w.anchor()
		w.postConn(midLat, homeLon, 170, "", "", "m")
		if k := w.kinds(); len(k) != 2 || !strings.Contains(strings.Join(k, ","), "place_exit") {
			t.Fatalf("expected exit: %v", k)
		}
		tl := decode[timelineDTO](t, w.expect(http.StatusOK, "GET", "/api/v1/members/"+w.alice.User.ID+"/timeline?date="+w.now.UTC().Format("2006-01-02"), w.bob.AccessToken, nil))
		away := false
		for _, b := range tl.Blocks {
			away = away || b.Place == nil
		}
		if !away {
			t.Fatalf("no away block: %+v", tl.Blocks)
		}
	})
}

// An iPhone posts lowercase ssid/bssid/conn keys and an unpadded BSSID (NEHotspotNetwork drops leading
// zeros). It must behave exactly like Android: suggestion, diagnostic, anchoring, Wi-Fi exit rule.
func TestWifiIOSShapedPost(t *testing.T) {
	w := newWifiEnv(t)
	w.phone = w.connectPhone(w.alice.AccessToken, "ios")
	const iosBSSID = "a:b:c:1:22:33" // Android form of the same router: 0a:0b:0c:01:22:33
	fx := fixture(t, "location-ios.json")
	send := func(lat, acc float64, conn, ssid, bssid string) {
		t.Helper()
		tstSeq++
		m := map[string]any{}
		for k, v := range fx {
			m[k] = v
		}
		delete(m, "inregions")
		delete(m, "inrids")
		m["lat"], m["lon"], m["acc"], m["conn"] = lat, homeLon, acc, conn
		m["tst"] = w.now.Unix() - 3000 + tstSeq*10
		if ssid != "" {
			m["ssid"], m["bssid"] = ssid, bssid
		}
		if st, _ := w.otPost("alice", w.phone.Token, m); st != http.StatusOK {
			t.Fatalf("post: %d", st)
		}
	}
	send(homeLat, 10, "w", "HomeNet", iosBSSID)
	var ssid sql.NullString
	var hasWifi sql.NullInt64
	if err := w.st.DB.QueryRow(`SELECT last_wifi_ssid, last_wifi_at FROM devices WHERE last_wifi_ssid IS NOT NULL`).Scan(&ssid, &hasWifi); err != nil || ssid.String != "HomeNet" {
		t.Fatalf("device diagnostic: %v %v %v", ssid, hasWifi, err)
	}
	w.anchor() // the lowercase-key point produced the suggestion
	// Android-style padded BSSID of the same router is anchored too.
	if h := w.api.wifiHash("0a:0b:0c:01:22:33"); h != w.api.wifiHash(iosBSSID) {
		t.Fatal("hash differs between platforms")
	}
	send(farLat, 20, "w", "HomeNet", iosBSSID) // pinned
	if k := w.kinds(); len(k) != 1 {
		t.Fatalf("anchored far fix must not exit: %v", k)
	}
	send(homeLat+0.0027, 170, "m", "", "") // mobile data, 300 m, acc 170
	if k := w.kinds(); len(k) != 2 {
		t.Fatalf("expected exit on mobile data: %v", k)
	}
}
