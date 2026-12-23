package api

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/JungeJ/hearth/server/internal/store"
)

// fakePushService is an httptest server acting as a browser vendor's push service.
type fakePushService struct {
	srv    *httptest.Server
	mu     sync.Mutex
	hits   map[string][]http.Header // by path
	status int
}

func newFakePushService(t *testing.T) *fakePushService {
	f := &fakePushService{hits: map[string][]http.Header{}, status: http.StatusCreated}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.hits[r.URL.Path] = append(f.hits[r.URL.Path], r.Header.Clone())
		w.WriteHeader(f.status)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePushService) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.hits[path])
}

func (f *fakePushService) setStatus(s int) {
	f.mu.Lock()
	f.status = s
	f.mu.Unlock()
}

func subBody(t *testing.T, endpoint string) map[string]any {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)
	return map[string]any{"endpoint": endpoint, "keys": map[string]string{
		"p256dh": base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()),
		"auth":   base64.RawURLEncoding.EncodeToString(authSecret),
	}}
}

// enablePush configures VAPID keys and the real sender; plain-http endpoints are allowed for tests.
func (e *testEnv) enablePush(t *testing.T) string {
	t.Helper()
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	e.api.cfg.VAPIDPublicKey, e.api.cfg.VAPIDPrivateKey = pub, priv
	e.api.cfg.VAPIDSubject = "mailto:test@localhost"
	e.api.cfg.AllowPlainHTTP = true
	e.api.push = newWebPushSender(e.api.cfg)
	return pub
}

func (e *testEnv) subscribe(t *testing.T, tok tokenResp, endpoint string) {
	t.Helper()
	e.expect(http.StatusNoContent, "POST", "/api/v1/me/push-subscriptions", tok.AccessToken, subBody(t, endpoint))
}

func (e *testEnv) ingestAtHome(bob tokenResp, key string) {
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{
			"lat": 52.3702, "lon": 4.8952, "accuracy_m": 8.0, "battery_pct": 90,
			"recorded_at": e.now.Unix(), "source": "trip", "stationary": true, "idempotency_key": key,
		}},
	})
	e.api.pushWG.Wait()
}

func pushFamily(t *testing.T) (*testEnv, tokenResp, tokenResp, string) {
	e := newEnv(t)
	alice, bob := e.register("alice"), e.register("bob")
	fam := e.family(alice, bob)
	e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam+"/places", alice.AccessToken, map[string]any{
		"name": "Home", "lat": 52.3702, "lon": 4.8952, "radius_m": 100, "icon": "home",
	})
	return e, alice, bob, fam
}

func TestPushSubscribeValidationAndConfig(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	if strings.Contains(string(e.expect(http.StatusOK, "GET", "/api/v1/config", "", nil)), "vapid") {
		t.Fatal("vapid key must be absent when push is disabled")
	}
	pub := e.enablePush(t)
	cfg := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/config", "", nil))
	if cfg["vapid_public_key"] != pub {
		t.Fatalf("config: %v", cfg)
	}

	e.expect(http.StatusUnauthorized, "POST", "/api/v1/me/push-subscriptions", "", subBody(t, "http://x/1"))
	good := subBody(t, "https://push.example.com/abc")
	e.expect(http.StatusNoContent, "POST", "/api/v1/me/push-subscriptions", alice.AccessToken, good)
	e.expect(http.StatusNoContent, "POST", "/api/v1/me/push-subscriptions", alice.AccessToken, good) // idempotent
	bad := []any{
		map[string]any{"endpoint": "", "keys": good["keys"]},
		map[string]any{"endpoint": "ftp://x/y", "keys": good["keys"]},
		map[string]any{"endpoint": "https://", "keys": good["keys"]},
		map[string]any{"endpoint": "https://x/" + strings.Repeat("a", 1100), "keys": good["keys"]},
		map[string]any{"endpoint": "https://x/y", "keys": map[string]string{"p256dh": "", "auth": "AAAA"}},
		map[string]any{"endpoint": "https://x/y", "keys": map[string]string{"p256dh": "AAAA", "auth": "!!!"}},
		map[string]any{"endpoint": "https://x/y", "extra": 1, "keys": good["keys"]},
		"not json",
	}
	for i, b := range bad {
		if resp, _ := e.do("POST", "/api/v1/me/push-subscriptions", alice.AccessToken, b, nil); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("case %d: status %d", i, resp.StatusCode)
		}
	}
	// plain http is refused unless AllowPlainHTTP
	e.api.cfg.AllowPlainHTTP = false
	e.expect(http.StatusBadRequest, "POST", "/api/v1/me/push-subscriptions", alice.AccessToken, subBody(t, "http://x/y"))

	del := map[string]string{"endpoint": "https://push.example.com/abc"}
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me/push-subscriptions", alice.AccessToken, del)
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me/push-subscriptions", alice.AccessToken, del) // absent
	e.expect(http.StatusBadRequest, "DELETE", "/api/v1/me/push-subscriptions", alice.AccessToken, map[string]string{"endpoint": ""})
	subs, _ := e.st.ListFamilyPushSubscriptions(context.Background(), "none", "")
	if len(subs) != 0 {
		t.Fatal("unexpected subs")
	}
}

func TestPushEndpointReassignedToCurrentUser(t *testing.T) {
	e, alice, bob, fam := pushFamily(t)
	e.enablePush(t)
	e.subscribe(t, alice, "http://push.invalid/shared")
	e.subscribe(t, bob, "http://push.invalid/shared") // same browser, switched account
	subs, err := e.st.ListFamilyPushSubscriptions(context.Background(), fam, bob.User.ID)
	if err != nil || len(subs) != 0 {
		t.Fatalf("alice must no longer own it: %v %v", subs, err)
	}
	// delete by the wrong user leaves it
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me/push-subscriptions", alice.AccessToken, map[string]string{"endpoint": "http://push.invalid/shared"})
	subs, _ = e.st.ListFamilyPushSubscriptions(context.Background(), fam, alice.User.ID)
	if len(subs) != 1 {
		t.Fatalf("bob's sub must survive: %v", subs)
	}
}

func TestPushFanoutPlaceEnterAndPing(t *testing.T) {
	e, alice, bob, _ := pushFamily(t)
	e.enablePush(t)
	svc := newFakePushService(t)
	e.subscribe(t, alice, svc.srv.URL+"/alice")
	e.subscribe(t, bob, svc.srv.URL+"/bob")

	e.ingestAtHome(bob, "k1")
	if svc.count("/alice") != 1 || svc.count("/bob") != 0 {
		t.Fatalf("place_enter fan-out: alice=%d bob=%d", svc.count("/alice"), svc.count("/bob"))
	}
	h := svc.hits["/alice"][0]
	if h.Get("Content-Encoding") != "aes128gcm" || h.Get("Ttl") != "3600" || h.Get("Urgency") != "normal" ||
		!strings.HasPrefix(h.Get("Authorization"), "vapid ") {
		t.Fatalf("headers: %v", h)
	}
	subs, _ := e.st.ListFamilyPushSubscriptions(context.Background(), "", "")
	_ = subs
	row := e.st.DB.QueryRow(`SELECT COUNT(*) FROM push_subscriptions WHERE last_ok_at IS NOT NULL`)
	var n int
	if err := row.Scan(&n); err != nil || n != 1 {
		t.Fatalf("last_ok_at set on %d rows (%v)", n, err)
	}

	// Bob pings Alice: Alice (non-actor) gets an urgent push, Bob does not.
	e.expect(http.StatusAccepted, "POST", "/api/v1/members/"+alice.User.ID+"/ping", bob.AccessToken, nil)
	e.api.pushWG.Wait()
	if svc.count("/alice") != 2 || svc.count("/bob") != 0 {
		t.Fatalf("ping fan-out: alice=%d bob=%d", svc.count("/alice"), svc.count("/bob"))
	}
	if u := svc.hits["/alice"][1].Get("Urgency"); u != "high" {
		t.Fatalf("ping urgency %q", u)
	}
}

type fakeSender struct {
	mu      sync.Mutex
	payload []string
	err     error
}

func (f *fakeSender) Send(_ context.Context, _ *store.PushSubscription, p []byte, _ bool) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.payload = append(f.payload, string(p))
	if f.err != nil {
		return 0, f.err
	}
	return 500, nil
}

func TestPushPayloadShapeAndFailureModes(t *testing.T) {
	e, alice, bob, fam := pushFamily(t)
	fs := &fakeSender{}
	e.api.push = fs
	e.api.cfg.AllowPlainHTTP = true
	e.subscribe(t, alice, "http://push.invalid/a")
	e.ingestAtHome(bob, "k1") // sender answers 500: kept, not marked ok
	if len(fs.payload) != 1 {
		t.Fatalf("payloads: %v", fs.payload)
	}
	var p map[string]any
	if err := json.Unmarshal([]byte(fs.payload[0]), &p); err != nil {
		t.Fatal(err)
	}
	if len(p) != 8 || p["kind"] != "place_enter" || p["family_id"] != fam || p["notification_id"] == nil ||
		!strings.Contains(p["message"].(string), "Home") {
		t.Fatalf("payload: %v", p)
	}
	if strings.Contains(fs.payload[0], "52.37") || strings.Contains(fs.payload[0], "lat") {
		t.Fatalf("payload leaks coordinates: %s", fs.payload[0])
	}
	subs, _ := e.st.ListFamilyPushSubscriptions(context.Background(), fam, bob.User.ID)
	if len(subs) != 1 {
		t.Fatal("500 must not prune")
	}
	if ok, _ := e.st.GetPushLastOK(context.Background(), subs[0].ID); ok != nil {
		t.Fatal("500 must not mark ok")
	}
	fs.err = context.DeadlineExceeded // transport error: logged, kept
	e.ingestAtHome(bob, "k2")
	e.expect(http.StatusOK, "POST", "/api/v1/locations", bob.AccessToken, map[string]any{
		"points": []map[string]any{{"lat": 40.0, "lon": 10.0, "accuracy_m": 8.0, "recorded_at": e.now.Unix() + 1, "source": "trip", "idempotency_key": "far"}},
	})
	e.api.pushWG.Wait()
	subs, _ = e.st.ListFamilyPushSubscriptions(context.Background(), fam, bob.User.ID)
	if len(subs) != 1 {
		t.Fatal("transport error must not prune")
	}
}

func TestPush410PrunesSubscription(t *testing.T) {
	e, alice, bob, fam := pushFamily(t)
	e.enablePush(t)
	svc := newFakePushService(t)
	svc.setStatus(http.StatusGone)
	e.subscribe(t, alice, svc.srv.URL+"/gone")
	e.ingestAtHome(bob, "k1")
	if svc.count("/gone") != 1 {
		t.Fatalf("hits %d", svc.count("/gone"))
	}
	subs, _ := e.st.ListFamilyPushSubscriptions(context.Background(), fam, bob.User.ID)
	if len(subs) != 0 {
		t.Fatalf("410 must prune: %v", subs)
	}
}

func TestPushDisabledWithoutKeys(t *testing.T) {
	e, alice, bob, _ := pushFamily(t)
	if e.api.push != nil {
		t.Fatal("sender must be nil without keys")
	}
	svc := newFakePushService(t)
	e.api.cfg.AllowPlainHTTP = true
	e.subscribe(t, alice, svc.srv.URL+"/alice")
	e.ingestAtHome(bob, "k1")
	if svc.count("/alice") != 0 {
		t.Fatal("no push expected when keys are unset")
	}
}

func TestPushEndpointHostAllowList(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	e.enablePush(t)
	e.api.cfg.AllowPlainHTTP = false
	post := func(status int, endpoint string) []byte {
		t.Helper()
		return e.expect(status, "POST", "/api/v1/me/push-subscriptions", alice.AccessToken, subBody(t, endpoint))
	}
	for _, ok := range []string{
		"https://fcm.googleapis.com/fcm/send/abc",
		"https://android.googleapis.com/gcm/send/abc",
		"https://web.push.apple.com/QAbc",
		"https://api.push.apple.com/3/device/abc",
		"https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://autopush.push.services.mozilla.com/x",
		"https://par02p.notify.windows.com/w/?token=abc",
		"https://FCM.googleapis.com./x",
	} {
		post(http.StatusNoContent, ok)
	}
	for _, bad := range []string{
		"https://example.com/abc",
		"https://googleapis.com/x",
		"https://storage.googleapis.com/x",
		"https://evil.example/fcm.googleapis.com",
		"https://fcm.googleapis.com.evil.example/x",
		"https://notify.windows.com/x",
		"https://user@fcm.googleapis.com/x",
		"https://127.0.0.1/x",
		"https://localhost:8080/x",
	} {
		if body := post(http.StatusBadRequest, bad); !strings.Contains(string(body), "push service") {
			t.Fatalf("%s: unclear message %s", bad, body)
		}
	}
	// the test/smoke escape hatch lifts the host list
	e.api.cfg.AllowPlainHTTP = true
	post(http.StatusNoContent, "http://127.0.0.1:9999/push")
}
