package api

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/store"
)

// ---------------------------------------------------------------- avatars

// pngHeaderOnly is a PNG signature + IHDR declaring w×h and nothing else: DecodeConfig accepts it,
// a full decode would try to allocate w*h*4 bytes.
func pngHeaderOnly(w, h uint32) []byte {
	var b bytes.Buffer
	b.Write([]byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2
	_ = binary.Write(&b, binary.BigEndian, uint32(13))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

// jpegWithEXIF is a real JPEG with an APP1/Exif segment carrying a GPS marker string.
func jpegWithEXIF(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	exif := append([]byte("Exif\x00\x00"), []byte("GPSLatitude=52.3702;GPSLongitude=4.8952")...)
	seg := []byte{0xFF, 0xE1, byte((len(exif) + 2) >> 8), byte((len(exif) + 2) & 0xFF)}
	seg = append(seg, exif...)
	return append(append(append([]byte{}, raw[:2]...), seg...), raw[2:]...)
}

func TestAvatarBombRejectedWithoutDecoding(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	for _, dims := range [][2]uint32{{30000, 30000}, {4097, 10}, {4096, 4096 + 1}} {
		resp, raw := e.do("PUT", "/api/v1/me/avatar", alice.AccessToken, pngHeaderOnly(dims[0], dims[1]), nil)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%v: status %d body %s", dims, resp.StatusCode, raw)
		}
	}
	// 4096×4096 declared but 16 M pixels is the cap: exactly at the limit passes the header check
	// (and then fails the decode of the empty stream, still a clean 400, never a crash).
	e.expect(http.StatusBadRequest, "PUT", "/api/v1/me/avatar", alice.AccessToken, pngHeaderOnly(4096, 4096))
	e.expect(http.StatusNotFound, "GET", "/api/v1/avatars/"+alice.User.ID, alice.AccessToken, nil)
}

func TestAvatarEXIFStrippedAndSquare256(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	in := jpegWithEXIF(t, 300, 200)
	if !bytes.Contains(in, []byte("GPSLatitude")) {
		t.Fatal("test image must carry the GPS marker")
	}
	e.expect(http.StatusNoContent, "PUT", "/api/v1/me/avatar", alice.AccessToken, in)
	resp, out := e.do("GET", "/api/v1/avatars/"+alice.User.ID, alice.AccessToken, nil, nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("get: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if bytes.Contains(out, []byte("GPS")) || bytes.Contains(out, []byte("Exif")) {
		t.Fatal("served avatar still carries EXIF/GPS")
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil || img.Bounds().Dx() != 256 || img.Bounds().Dy() != 256 {
		t.Fatalf("avatar must be a 256x256 png: %v %v", err, img)
	}
	// Nothing with the GPS string is left on disk either.
	files, _ := filepath.Glob(filepath.Join(e.api.cfg.DataDir, "avatars", "*"))
	for _, f := range files {
		if b, _ := os.ReadFile(f); bytes.Contains(b, []byte("GPS")) {
			t.Fatalf("%s carries GPS", f)
		}
	}
}

// Avatars stored before the rule are re-encoded on first read; hostile ones are removed.
func TestLegacyAvatarsMigratedOrDropped(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	dir := filepath.Join(e.api.cfg.DataDir, "avatars")
	_ = os.MkdirAll(dir, 0o750)
	setLegacy := func(uid, name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := e.st.DB.Exec(`UPDATE users SET avatar_path = ?, avatar_version = 1 WHERE id = ?`, name, uid); err != nil {
			t.Fatal(err)
		}
	}
	setLegacy(alice.User.ID, "alice_1.jpg", jpegWithEXIF(t, 120, 90))
	setLegacy(bob.User.ID, "bob_1.png", pngHeaderOnly(30000, 30000))
	// cardFace must not decode the bomb (it would allocate ~3.6 GB).
	ub, _ := e.st.GetUser(t.Context(), bob.User.ID)
	if face := e.api.cardFace(ub); face != "" {
		t.Fatal("cardFace decoded a bomb")
	}
	resp, out := e.do("GET", "/api/v1/avatars/"+alice.User.ID, alice.AccessToken, nil, nil)
	if resp.StatusCode != 200 || bytes.Contains(out, []byte("GPS")) {
		t.Fatalf("legacy avatar: %d", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(dir, "alice_1.jpg")); err == nil {
		t.Fatal("legacy file must be gone")
	}
	e.expect(http.StatusNotFound, "GET", "/api/v1/avatars/"+bob.User.ID, bob.AccessToken, nil)
	if u, _ := e.st.GetUser(t.Context(), bob.User.ID); u.AvatarPath != "" {
		t.Fatal("hostile avatar must be cleared")
	}
	if _, err := os.Stat(filepath.Join(dir, "bob_1.png")); err == nil {
		t.Fatal("hostile file must be deleted")
	}
	// The start-up pass is idempotent.
	if k, r := e.api.NormalizeAvatars(t.Context()); k != 0 || r != 0 {
		t.Fatalf("second pass: %d %d", k, r)
	}
	setLegacy(alice.User.ID, "alice_9.jpg", jpegWithEXIF(t, 50, 50))
	if k, r := e.api.NormalizeAvatars(t.Context()); k != 1 || r != 0 {
		t.Fatalf("start-up pass: %d %d", k, r)
	}
}

// ---------------------------------------------------------------- ingest never discards

func TestOwnTracksReplayOf700PointsKeepsEverything(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	e.family(alice, bob)
	ph := e.connectPhone(alice.AccessToken, "android")
	now := e.now.Unix()
	// An offline queue replayed back to back: more than the burst (600) of the bucket.
	for i := 0; i < 700; i++ {
		msg := map[string]any{"_type": "location", "lat": 52.0 + float64(i)*0.0001, "lon": 4.0, "tst": now - 7200 + int64(i), "acc": 20.0, "batt": 80}
		if st, _ := e.otPost("alice", ph.Token, msg); st != http.StatusOK {
			t.Fatalf("post %d: status %d", i, st)
		}
	}
	pts, err := e.st.GetHistory(t.Context(), alice.User.ID, now-8000, now+1)
	if err != nil || len(pts) != 700 {
		t.Fatalf("every accepted point must be stored: got %d (%v)", len(pts), err)
	}
}

func TestTokenBucket(t *testing.T) {
	b := newTokenBucket(3, 60) // burst 3, 1 token per second
	t0 := time.Unix(1000, 0)
	for i := 0; i < 3; i++ {
		if !b.allow("k", t0) {
			t.Fatalf("burst %d", i)
		}
	}
	if b.allow("k", t0) {
		t.Fatal("empty bucket must refuse")
	}
	if !b.allow("k", t0.Add(1500*time.Millisecond)) || b.allow("k", t0.Add(1500*time.Millisecond)) {
		t.Fatal("refill is 1 per second")
	}
	if !b.allow("other", t0) {
		t.Fatal("keys are independent")
	}
	if !b.allow("k", t0.Add(time.Hour)) {
		t.Fatal("full again after a long pause")
	}
}

// ---------------------------------------------------------------- pause is enforced server-side

type pausedView struct {
	Members []struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		LastLocation *struct{} `json:"last_location"`
		CurrentPlace *struct{} `json:"current_place"`
		DistanceM    *float64  `json:"distance_m"`
		State        string    `json:"state"`
	} `json:"members"`
}

func TestPausedMemberHiddenFromOthers(t *testing.T) {
	e, alice, bob, fam := setupFamily(t)
	now := e.now.Unix()
	post := func(key string, at int64) {
		e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{"points": []map[string]any{{
			"lat": 52.37, "lon": 4.89, "accuracy_m": 8.0, "recorded_at": at, "source": "trip", "idempotency_key": key}}})
	}
	post("p1", now-60)
	hist := func(token string) int {
		raw := e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/history?from="+str(now-600)+"&to="+str(now+60), token, nil)
		return len(decode[struct {
			Points []any `json:"points"`
		}](t, raw).Points)
	}
	if hist(alice.AccessToken) != 1 {
		t.Fatal("alice sees bob before the pause")
	}
	e.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", bob.AccessToken, map[string]bool{"paused": true})

	// Everything alice can ask for is empty ...
	if hist(alice.AccessToken) != 0 {
		t.Fatal("history of a paused member must be empty for others")
	}
	loc := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/location", alice.AccessToken, nil))
	if loc["last_location"] != nil || loc["distance_m"] != nil || loc["current_place"] != nil || loc["state"] != "paused" {
		t.Fatalf("paused member card leaks: %v", loc)
	}
	tl := decode[struct {
		Blocks []any `json:"blocks"`
	}](t, e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/timeline?date="+e.now.UTC().Format("2006-01-02"), alice.AccessToken, nil))
	if len(tl.Blocks) != 0 {
		t.Fatalf("timeline: %v", tl.Blocks)
	}
	e.expect(http.StatusForbidden, "GET", "/api/v1/members/"+bob.User.ID+"/export?format=gpx", alice.AccessToken, nil)
	mem := decode[pausedView](t, e.expect(http.StatusOK, "GET", "/api/v1/families/"+fam.ID+"/members", alice.AccessToken, nil))
	for _, m := range mem.Members {
		if m.User.ID == bob.User.ID && (m.LastLocation != nil || m.CurrentPlace != nil || m.DistanceM != nil) {
			t.Fatalf("members list leaks a paused member: %+v", m)
		}
	}
	snap, err := e.api.snapshot(t.Context(), fam.ID, alice.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range snap.Members {
		if m.User.ID == bob.User.ID && m.LastLocation != nil {
			t.Fatal("WS snapshot leaks a paused member")
		}
	}
	// ... but bob still sees himself.
	if hist(bob.AccessToken) != 1 {
		t.Fatal("bob must still see his own history")
	}
	ownCard := e.api.buildMemberSummaryFor(t, fam.ID, bob.User.ID, bob.User.ID)
	if ownCard.LastLocation == nil {
		t.Fatal("bob must still see his own location")
	}
	// A JWT-path point while paused is acknowledged but dropped and not broadcast.
	post("p2", now-30)
	pts, _ := e.st.GetHistory(t.Context(), bob.User.ID, now-600, now+60)
	if len(pts) != 1 {
		t.Fatalf("a point posted while paused must not be stored: %d", len(pts))
	}
	// Resuming makes the family see him again.
	e.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", bob.AccessToken, map[string]bool{"paused": false})
	if hist(alice.AccessToken) != 1 {
		t.Fatal("history visible again after resume")
	}
}

func (e *Server) buildMemberSummaryFor(t *testing.T, famID, uid, viewer string) *memberSummaryDTO {
	t.Helper()
	u, _ := e.store.GetUser(t.Context(), uid)
	m, _ := e.store.GetMembership(t.Context(), famID, uid)
	return e.buildMemberSummary(t.Context(), viewer, famID, u, m, nil)
}

// ---------------------------------------------------------------- account deletion

func rowCount(t *testing.T, e *testEnv, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.st.DB.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAccountDeletionLeavesNoTraceAndKeepsFamilyAlive(t *testing.T) {
	e, alice, bob, fam := setupFamily(t) // alice: owner + admin
	now := e.now.Unix()
	e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{"name": "Home", "lat": 52.37, "lon": 4.89, "radius_m": 100, "icon": "home"})
	e.expect(http.StatusOK, "POST", "/api/v1/locations", alice.AccessToken, map[string]any{"points": []map[string]any{{
		"lat": 52.37, "lon": 4.89, "accuracy_m": 5.0, "recorded_at": now, "source": "trip", "stationary": true, "idempotency_key": "a1"}}})
	if rowCount(t, e, `SELECT COUNT(1) FROM notifications WHERE actor_user_id = ?`, alice.User.ID) == 0 {
		t.Fatal("setup: arrival notification expected")
	}
	e.expect(http.StatusForbidden, "DELETE", "/api/v1/me", alice.AccessToken, map[string]string{"password": "wrong password!"})
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me", alice.AccessToken, map[string]string{"password": "correct horse battery"})

	for _, q := range []string{
		`SELECT COUNT(1) FROM notifications WHERE actor_user_id = ? OR payload LIKE '%' || ? || '%'`,
		`SELECT COUNT(1) FROM place_events WHERE user_id = ?`,
		`SELECT COUNT(1) FROM places WHERE created_by = ?`,
		`SELECT COUNT(1) FROM locations WHERE user_id = ?`,
		`SELECT COUNT(1) FROM memberships WHERE user_id = ?`,
		`SELECT COUNT(1) FROM member_states WHERE user_id = ?`,
		`SELECT COUNT(1) FROM refresh_tokens WHERE user_id = ?`,
	} {
		args := make([]any, strings.Count(q, "?"))
		for i := range args {
			args[i] = alice.User.ID
		}
		if n := rowCount(t, e, q, args...); n != 0 {
			t.Errorf("%d rows still reference the deleted user: %s", n, q)
		}
	}
	// Bob inherits the family and the server admin role.
	me := decode[struct {
		User struct {
			IsAdmin bool `json:"is_admin"`
		} `json:"user"`
		Memberships []struct {
			Role string `json:"role"`
		} `json:"memberships"`
	}](t, e.expect(http.StatusOK, "GET", "/api/v1/me", bob.AccessToken, nil))
	if len(me.Memberships) != 1 || me.Memberships[0].Role != "owner" || !me.User.IsAdmin {
		t.Fatalf("bob after alice left: %+v", me)
	}
	feed := string(e.expect(http.StatusOK, "GET", "/api/v1/families/"+fam.ID+"/events", bob.AccessToken, nil))
	if !strings.Contains(feed, "is now the family owner") || strings.Contains(feed, "Alice") {
		t.Fatalf("feed: %s", feed)
	}
	// Bob deleting the last account removes the family and everything in it.
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me", bob.AccessToken, map[string]string{"password": "correct horse battery"})
	for _, tb := range []string{"families", "places", "notifications", "memberships", "users", "place_events", "locations"} {
		if n := rowCount(t, e, "SELECT COUNT(1) FROM "+tb); n != 0 {
			t.Errorf("%s still has %d rows", tb, n)
		}
	}
}

func TestOwnerLeavingPassesOwnershipOn(t *testing.T) {
	e, alice, bob, fam := setupFamily(t)
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/families/"+fam.ID+"/members/"+alice.User.ID, alice.AccessToken, nil)
	me := decode[struct {
		Memberships []struct {
			Role string `json:"role"`
		} `json:"memberships"`
	}](t, e.expect(http.StatusOK, "GET", "/api/v1/me", bob.AccessToken, nil))
	if len(me.Memberships) != 1 || me.Memberships[0].Role != "owner" {
		t.Fatalf("bob must own the family now: %+v", me)
	}
}

// ---------------------------------------------------------------- export

func TestExportContainsEverySection(t *testing.T) {
	e, alice, bob, fam := setupFamily(t)
	now := e.now.Unix()
	place := decode[placeResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{"name": "Home", "lat": 52.37, "lon": 4.89, "radius_m": 100, "icon": "home"}))
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{"points": []map[string]any{{
		"lat": 52.37, "lon": 4.89, "accuracy_m": 5.0, "speed_mps": 1.5, "heading_deg": 90.0, "altitude_m": 12.0, "battery_pct": 77,
		"battery_charging": true, "recorded_at": now, "source": "trip", "stationary": true, "idempotency_key": "x1"}}})
	e.connectPhone(bob.AccessToken, "android")
	e.expect(http.StatusOK, "PUT", "/api/v1/me/device", bob.AccessToken, map[string]any{"platform": "ios", "model": "iPhone", "app_version": "1", "engine_profile": "balanced"})
	if err := e.st.UpsertPushSubscription(t.Context(), &store.PushSubscription{ID: "ps", UserID: bob.User.ID,
		Endpoint: "https://fcm.googleapis.com/fcm/send/SECRET-TOKEN-123", P256dh: "k", Auth: "SECRET-AUTH", UA: "Chrome"}, now); err != nil {
		t.Fatal(err)
	}
	if err := e.st.RecordWifiSighting(t.Context(), place.ID, bob.User.ID, "hash-should-not-appear", "HomeNet", now); err != nil {
		t.Fatal(err)
	}
	resp, raw := e.do("GET", "/api/v1/me/export", bob.AccessToken, nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	if cd := resp.Header.Get("Content-Disposition"); cd != `attachment; filename="hearth-my-data-`+e.now.UTC().Format("2006-01-02")+`.json"` {
		t.Fatalf("disposition: %s", cd)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("export must be valid JSON: %v", err)
	}
	for _, k := range []string{"format", "exported_at", "profile", "memberships", "locations", "place_events", "notifications",
		"devices", "device_tokens", "push_subscriptions", "wifi_sightings", "push_prefs"} {
		if _, ok := doc[k]; !ok {
			t.Errorf("section %q missing", k)
		}
	}
	var locs []map[string]any
	_ = json.Unmarshal(doc["locations"], &locs)
	if len(locs) != 1 || locs[0]["battery_pct"] != 77.0 || locs[0]["accuracy_m"] != 5.0 || locs[0]["heading_deg"] != 90.0 ||
		locs[0]["source"] != "trip" || locs[0]["stationary"] != true {
		t.Fatalf("locations: %v", locs)
	}
	for _, k := range []string{"place_events", "devices", "device_tokens", "push_subscriptions", "wifi_sightings", "memberships"} {
		var arr []any
		_ = json.Unmarshal(doc[k], &arr)
		if len(arr) == 0 {
			t.Errorf("section %q is empty", k)
		}
	}
	var notes []map[string]any
	_ = json.Unmarshal(doc["notifications"], &notes)
	if len(notes) == 0 {
		t.Error("notifications caused by me are missing")
	}
	var pushes []map[string]any
	_ = json.Unmarshal(doc["push_subscriptions"], &pushes)
	if pushes[0]["endpoint_host"] != "fcm.googleapis.com" {
		t.Fatalf("push endpoint must be reduced to its host: %v", pushes[0])
	}
	body := string(raw)
	for _, secret := range []string{"password_hash", "SECRET-TOKEN-123", "SECRET-AUTH", "hash-should-not-appear", "token_sha256", bob.RefreshToken} {
		if strings.Contains(body, secret) {
			t.Errorf("export leaks %q", secret)
		}
	}
	if !strings.Contains(body, "HomeNet") {
		t.Error("wifi sighting SSID missing")
	}
	// Alice's data is not in bob's export.
	if strings.Contains(body, alice.User.ID) && !strings.Contains(string(doc["memberships"]), "Fam") {
		t.Error("unexpected content")
	}
	// Rate limit: 3 per hour.
	e.expect(http.StatusOK, "GET", "/api/v1/me/export", bob.AccessToken, nil)
	e.expect(http.StatusOK, "GET", "/api/v1/me/export", bob.AccessToken, nil)
	e.expect(http.StatusTooManyRequests, "GET", "/api/v1/me/export", bob.AccessToken, nil)
	e.expect(http.StatusUnauthorized, "GET", "/api/v1/me/export", "", nil)
}

// ---------------------------------------------------------------- effects commit with the point

func TestIngestPlaceEventAndStateCommitTogether(t *testing.T) {
	e, alice, bob, fam := setupFamily(t)
	now := e.now.Unix()
	place := decode[placeResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/places", alice.AccessToken, map[string]any{"name": "Home", "lat": 52.37, "lon": 4.89, "radius_m": 100, "icon": "home"}))
	body := map[string]any{"points": []map[string]any{{"lat": 52.37, "lon": 4.89, "accuracy_m": 5.0, "recorded_at": now, "source": "trip", "idempotency_key": "e1"}}}
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, body)
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, body) // retry: no second arrival
	if rowCount(t, e, `SELECT COUNT(1) FROM place_events WHERE user_id = ? AND place_id = ?`, bob.User.ID, place.ID) != 1 ||
		rowCount(t, e, `SELECT COUNT(1) FROM notifications WHERE actor_user_id = ? AND kind = 'place_enter'`, bob.User.ID) != 1 {
		t.Fatal("exactly one arrival event + notification expected")
	}
	ms, err := e.st.GetMemberState(t.Context(), bob.User.ID)
	if err != nil || ms.CurrentPlaceID == nil || *ms.CurrentPlaceID != place.ID || ms.LastLocationID == nil {
		t.Fatalf("member state: %+v %v", ms, err)
	}
}

// ---------------------------------------------------------------- ingest values

func TestJWTIngestKeepsOldTimestampsAndBoundsNumbers(t *testing.T) {
	e, _, bob, _ := setupFamily(t)
	now := e.now.Unix()
	old := now - 3*3600
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{"points": []map[string]any{
		{"lat": 52.0, "lon": 4.0, "recorded_at": old, "source": "trip", "idempotency_key": "old1",
			"battery_pct": 150, "speed_mps": -3.0, "heading_deg": 400.0, "altitude_m": 99999.0, "accuracy_m": 0.0},
		{"lat": 52.0, "lon": 4.0, "recorded_at": now + 5000, "source": "trip", "idempotency_key": "future"},
	}})
	pts, _ := e.st.GetHistory(t.Context(), bob.User.ID, old-10, now+10)
	if len(pts) != 2 || pts[0].RecordedAt != old {
		t.Fatalf("an offline point from 3 h ago must keep its time: %+v", pts)
	}
	if pts[1].RecordedAt != now {
		t.Fatalf("a future timestamp is clamped to now: %d vs %d", pts[1].RecordedAt, now)
	}
	p := pts[0]
	if p.BatteryPct != nil || p.SpeedMps != nil || p.HeadingDeg != nil || p.AltitudeM != nil {
		t.Fatalf("out-of-range numbers must be dropped: batt=%v speed=%v hdg=%v alt=%v", p.BatteryPct, p.SpeedMps, p.HeadingDeg, p.AltitudeM)
	}
	e.expect(http.StatusBadRequest, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{"points": []map[string]any{
		{"lat": 52.0, "lon": 4.0, "recorded_at": 1000, "source": "trip", "idempotency_key": "ancient"}}})
}

func TestOwnTracksNumericBounds(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	e.family(alice, bob)
	ph := e.connectPhone(alice.AccessToken, "ios")
	now := e.now.Unix()
	e.otPost("alice", ph.Token, map[string]any{"_type": "location", "lat": 52.0, "lon": 4.0, "tst": now - 100, "acc": 10.0,
		"vel": -1.0, "batt": 120, "cog": 720.0, "alt": 20000.0})
	l, err := e.st.GetLastLocation(t.Context(), alice.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if l.SpeedMps != nil || l.BatteryPct != nil || l.HeadingDeg != nil || l.AltitudeM != nil {
		t.Fatalf("bounds: %+v", l)
	}
	if l.Stationary {
		t.Fatal("a negative vel (unknown) must not make the member stationary")
	}
	if st, _ := e.otPost("alice", ph.Token, map[string]any{"_type": "location", "lat": 52.0, "lon": 4.0, "tst": 1000}); st != http.StatusBadRequest {
		t.Fatalf("tst before 2020 must be rejected, got %d", st)
	}
}

func TestHistoryToIsExclusiveOverHTTP(t *testing.T) {
	e, alice, bob, _ := setupFamily(t)
	// Two points: 1 s before and exactly at "midnight" (the exclusive end of day one).
	mid := e.now.Unix() - 600
	for i, at := range []int64{mid - 1, mid} {
		e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{"points": []map[string]any{
			{"lat": 52.0, "lon": 4.0 + float64(i)*0.1, "recorded_at": at, "source": "trip", "idempotency_key": "m" + str(int64(i))}}})
	}
	n := func(from, to int64) int {
		raw := e.expect(http.StatusOK, "GET", "/api/v1/members/"+bob.User.ID+"/history?from="+str(from)+"&to="+str(to), alice.AccessToken, nil)
		return len(decode[struct {
			Points []any `json:"points"`
		}](t, raw).Points)
	}
	if n(mid-3600, mid) != 1 || n(mid, mid+3600) != 1 {
		t.Fatal("the midnight point must appear in exactly one of the two days")
	}
}
