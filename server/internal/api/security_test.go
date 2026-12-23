package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/auth"
	"github.com/JungeJ/hearth/server/internal/store"
	"github.com/coder/websocket"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func (e *testEnv) captureLogs() *syncBuf {
	buf := &syncBuf{}
	e.api.log = slog.New(slog.NewTextHandler(buf, nil))
	return buf
}

func mustPrefixes(t *testing.T, ss ...string) []netip.Prefix {
	t.Helper()
	var out []netip.Prefix
	for _, s := range ss {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}

func (e *testEnv) login(user, pass string, hdr map[string]string) (*http.Response, []byte) {
	return e.do("POST", "/api/v1/auth/login", "", map[string]string{"username": user, "password": pass}, hdr)
}

// ---------------------------------------------------------------- A3 client IP

func TestClientIPTrustedProxies(t *testing.T) {
	e := newEnv(t)
	mk := func(remote string, xff ...string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		for _, x := range xff {
			r.Header.Add("X-Forwarded-For", x)
		}
		return r
	}
	// Default (no trusted proxies): the header is ignored, even from a private peer.
	if got := e.api.clientIP(mk("172.18.0.5:4000", "9.9.9.9")); got != "172.18.0.5" {
		t.Fatalf("untrusted default: %s", got)
	}
	e.api.cfg.TrustedProxies = mustPrefixes(t, "172.16.0.0/12", "10.0.0.1/32")
	cases := []struct {
		name   string
		remote string
		xff    []string
		want   string
	}{
		{"proxy with client", "172.18.0.5:1", []string{"203.0.113.7"}, "203.0.113.7"},
		{"spoofed left entry ignored", "172.18.0.5:1", []string{"1.1.1.1, 203.0.113.7"}, "203.0.113.7"},
		{"skip trusted hops from the right", "172.18.0.5:1", []string{"203.0.113.7, 10.0.0.1, 172.18.0.9"}, "203.0.113.7"},
		{"multiple header lines", "172.18.0.5:1", []string{"1.1.1.1", "203.0.113.7"}, "203.0.113.7"},
		{"untrusted peer cannot spoof", "198.51.100.4:1", []string{"203.0.113.7"}, "198.51.100.4"},
		{"no header", "172.18.0.5:1", nil, "172.18.0.5"},
		{"garbage falls back to peer", "172.18.0.5:1", []string{"not-an-ip"}, "172.18.0.5"},
		{"all hops trusted", "172.18.0.5:1", []string{"10.0.0.1"}, "172.18.0.5"},
		{"ipv4-mapped", "172.18.0.5:1", []string{"::ffff:203.0.113.7"}, "203.0.113.7"},
		{"no port in RemoteAddr", "172.18.0.5", []string{"203.0.113.7"}, "203.0.113.7"},
	}
	for _, c := range cases {
		if got := e.api.clientIP(mk(c.remote, c.xff...)); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestLoginLockoutIsPerRealClient(t *testing.T) {
	e := newEnv(t)
	e.api.cfg.TrustedProxies = mustPrefixes(t, "127.0.0.0/8") // the httptest peer
	e.register("alice")
	attacker := map[string]string{"X-Forwarded-For": "203.0.113.66"}
	for i := 0; i < 10; i++ {
		if resp, _ := e.login("alice", "wrong password!!", attacker); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, resp.StatusCode)
		}
	}
	if resp, _ := e.login("alice", "wrong password!!", attacker); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("attacker not limited: %d", resp.StatusCode)
	}
	// Alice, from her own address, is unaffected (this was a global lockout before A3).
	if resp, _ := e.login("alice", "correct horse battery", map[string]string{"X-Forwarded-For": "198.51.100.10"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("alice locked out by someone else: %d", resp.StatusCode)
	}
}

func TestLoginPerIPFailureCap(t *testing.T) {
	e := newEnv(t)
	e.register("alice")
	// Password spraying with many usernames from one address is cut off after 30 failures.
	for i := 0; i < 30; i++ {
		if resp, _ := e.login(fmt.Sprintf("user%d", i), "wrong password!!", nil); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, resp.StatusCode)
		}
	}
	if resp, _ := e.login("alice", "correct horse battery", nil); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("spray not limited: %d", resp.StatusCode)
	}
	e.now = e.now.Add(16 * time.Minute)
	if resp, _ := e.login("alice", "correct horse battery", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("limit did not expire: %d", resp.StatusCode)
	}
}

func TestOwnTracksUnknownUserCreatesNoState(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	ph := e.connectPhone(alice.AccessToken, "android")
	before := e.api.loginLimiter.Len()
	for i := 0; i < 20; i++ {
		if st, _ := e.otPost(fmt.Sprintf("nobody%d", i), "x", map[string]any{"_type": "lwt"}); st != http.StatusUnauthorized {
			t.Fatalf("unknown user: %d", st)
		}
	}
	if st, _ := e.otPost(strings.Repeat("a", 300_000), "x", map[string]any{"_type": "lwt"}); st != http.StatusUnauthorized {
		t.Fatalf("oversized username: %d", st)
	}
	if got := e.api.loginLimiter.Len(); got != before {
		t.Fatalf("unknown usernames grew the limiter: %d -> %d", before, got)
	}
	// Wrong token for a known user: counted, but only up to the cap, and the real token still works.
	for i := 0; i < 15; i++ {
		e.otPost("alice", "wrong", map[string]any{"_type": "lwt"})
	}
	if st, _ := e.otPost("alice", ph.Token, map[string]any{"_type": "lwt"}); st != http.StatusOK {
		t.Fatalf("real token: %d", st)
	}
}

// ---------------------------------------------------------------- A4 / A7 login hygiene

func TestLoginRejectsBadUsernamesWithoutState(t *testing.T) {
	e := newEnv(t)
	e.register("alice")
	before := e.api.loginLimiter.Len()
	for _, u := range []string{"", "ab", strings.Repeat("x", 33), strings.Repeat("y", 200_000), "has space", "semi;colon"} {
		resp, _ := e.login(u, "whatever password", nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("username %.10q: %d", u, resp.StatusCode)
		}
	}
	if got := e.api.loginLimiter.Len(); got != before {
		t.Fatalf("invalid usernames created limiter keys: %d -> %d", before, got)
	}
}

func TestLoginUnknownUserDoesArgonWork(t *testing.T) {
	e := newEnv(t)
	e.register("alice")
	timeIt := func(user string) time.Duration {
		t0 := time.Now()
		e.login(user, "wrong password!!", map[string]string{"X-Forwarded-For": "x"})
		return time.Since(t0)
	}
	timeIt("alice") // warm up (allocator, dummy hash)
	timeIt("ghost")
	var known, unknown time.Duration
	for i := 0; i < 3; i++ {
		known += timeIt("alice")
		unknown += timeIt("ghost")
	}
	if unknown < known/3 {
		t.Fatalf("unknown-user login is much faster (%v vs %v): username enumeration by timing", unknown, known)
	}
}

// ---------------------------------------------------------------- A5 register limit + argon semaphore

func TestRegisterRateLimited(t *testing.T) {
	e := newEnv(t)
	e.api.registerLimiter = newRateLimiter(3, time.Hour)
	for i := 0; i < 3; i++ {
		e.register(fmt.Sprintf("user%d", i))
	}
	raw := e.expect(http.StatusTooManyRequests, "POST", "/api/v1/auth/register", "", map[string]string{
		"username": "user9", "password": "correct horse battery", "display_name": "X"})
	if !strings.Contains(string(raw), `"rate_limited"`) {
		t.Fatalf("body: %s", raw)
	}
	// Invalid requests are rejected before they use up the quota or any CPU.
	e.expect(http.StatusBadRequest, "POST", "/api/v1/auth/register", "", map[string]string{"username": "x"})
	e.now = e.now.Add(61 * time.Minute)
	e.register("user10")
}

func TestArgonSemaphoreBoundsConcurrency(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < argonConcurrency; i++ {
		e.api.argonSem <- struct{}{} // all slots busy
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := e.api.hashPassword(ctx, "correct horse battery"); err == nil {
		t.Fatal("hash ran although every Argon2 slot was taken")
	}
	if e.api.verifyPassword(ctx, "", "x") {
		t.Fatal("verify ran although every Argon2 slot was taken")
	}
	for i := 0; i < argonConcurrency; i++ {
		<-e.api.argonSem
	}
	h, err := e.api.hashPassword(context.Background(), "correct horse battery")
	if err != nil || !e.api.verifyPassword(context.Background(), h, "correct horse battery") {
		t.Fatalf("hash/verify after release: %v", err)
	}
}

// ---------------------------------------------------------------- A6 invite-only registration

func TestInviteOnlyRegistration(t *testing.T) {
	e := newEnv(t)
	e.api.cfg.Registration = "invite"
	cfg := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/config", "", nil))
	if cfg["registration"] != "invite" {
		t.Fatalf("config registration: %v", cfg["registration"])
	}
	reg := func(user, code string) (*http.Response, []byte) {
		return e.do("POST", "/api/v1/auth/register", "", map[string]string{
			"username": user, "password": "correct horse battery", "display_name": user, "invite_code": code}, nil)
	}
	// The very first account (the admin) needs no code.
	if resp, raw := reg("alice", ""); resp.StatusCode != http.StatusCreated {
		t.Fatalf("first user: %d %s", resp.StatusCode, raw)
	}
	alice := decode[tokenResp](t, e.expect(http.StatusOK, "POST", "/api/v1/auth/login", "", map[string]string{
		"username": "alice", "password": "correct horse battery"}))
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "Fam"}))
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))

	for _, code := range []string{"", "ZZZZZZZZ", "short"} {
		resp, raw := reg("mallory", code)
		if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(raw), `"invite_required"`) {
			t.Fatalf("code %q: %d %s", code, resp.StatusCode, raw)
		}
	}
	if ok, _ := e.api.store.GetUserByUsername(context.Background(), "mallory"); ok != nil {
		t.Fatal("rejected sign-up created a user")
	}
	resp, raw := reg("bob", strings.ToLower(inv.Code)) // codes are case-insensitive like /families/join
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("bob: %d %s", resp.StatusCode, raw)
	}
	bob := decode[tokenResp](t, raw)
	var members membersResp
	if err := json.Unmarshal(e.expect(http.StatusOK, "GET", "/api/v1/families/"+fam.ID+"/members", bob.AccessToken, nil), &members); err != nil || len(members.Members) != 2 {
		t.Fatalf("bob did not join the family: %v %+v", err, members)
	}
	if bob.User.IsAdmin {
		t.Fatal("invited user must not be admin")
	}
	// The code was consumed atomically.
	if resp, _ := reg("carol", inv.Code); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("code reused: %d", resp.StatusCode)
	}
	// Duplicate username with a fresh code: conflict, code NOT consumed.
	inv2 := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", alice.AccessToken, nil))
	if resp, _ := reg("bob", inv2.Code); resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate: %d", resp.StatusCode)
	}
	if resp, _ := reg("carol", inv2.Code); resp.StatusCode != http.StatusCreated {
		t.Fatalf("code consumed by a failed sign-up: %d", resp.StatusCode)
	}
}

func TestOpenRegistrationIgnoresInviteField(t *testing.T) {
	e := newEnv(t)
	cfg := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/config", "", nil))
	if cfg["registration"] != "open" {
		t.Fatalf("default registration: %v", cfg["registration"])
	}
	e.register("alice")
	e.register("bob") // no code needed
}

// ---------------------------------------------------------------- A2 refresh rotation

func (e *testEnv) refresh(tok string) (*http.Response, tokenResp) {
	resp, raw := e.do("POST", "/api/v1/auth/refresh", "", map[string]string{"refresh_token": tok}, nil)
	var tr tokenResp
	_ = json.Unmarshal(raw, &tr)
	return resp, tr
}

func TestRefreshGraceWindow(t *testing.T) {
	e := newEnv(t)
	a := e.register("alice")
	// Tab 1 rotates; tab 2 (or a retry after a lost response) presents the same token 5 s later.
	r1, t1 := e.refresh(a.RefreshToken)
	if r1.StatusCode != http.StatusOK {
		t.Fatalf("first: %d", r1.StatusCode)
	}
	e.now = e.now.Add(5 * time.Second)
	r2, t2 := e.refresh(a.RefreshToken)
	if r2.StatusCode != http.StatusOK || t2.RefreshToken == "" || t2.RefreshToken == t1.RefreshToken {
		t.Fatalf("grace retry: %d %+v", r2.StatusCode, t2)
	}
	// Nobody was logged out: both successors keep working.
	for i, tok := range []string{t1.RefreshToken, t2.RefreshToken} {
		if resp, _ := e.refresh(tok); resp.StatusCode != http.StatusOK {
			t.Fatalf("successor %d revoked: %d", i, resp.StatusCode)
		}
	}
}

func TestRefreshReuseAfterGraceRevokesEverything(t *testing.T) {
	e := newEnv(t)
	a := e.register("alice")
	_, t1 := e.refresh(a.RefreshToken)
	e.now = e.now.Add(61 * time.Second)
	if resp, _ := e.refresh(a.RefreshToken); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("late reuse accepted: %d", resp.StatusCode)
	}
	if resp, _ := e.refresh(t1.RefreshToken); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("chain survived theft detection: %d", resp.StatusCode)
	}
}

func TestRefreshGraceCannotResurrectRevokedSessions(t *testing.T) {
	e := newEnv(t)
	a := e.register("alice")
	_, t1 := e.refresh(a.RefreshToken) // a is now "rotated < 60 s ago"
	// Logging out the successor and revoking everything must kill the predecessor's grace too.
	e.expect(http.StatusNoContent, "POST", "/api/v1/auth/logout", a.AccessToken, map[string]string{"refresh_token": t1.RefreshToken})
	if err := e.st.RevokeAllForUser(context.Background(), a.User.ID); err != nil {
		t.Fatal(err)
	}
	if resp, _ := e.refresh(a.RefreshToken); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("grace bypassed a revoke-all: %d", resp.StatusCode)
	}
}

func TestLoggedOutTokenDoesNotRevokeOtherSessions(t *testing.T) {
	e := newEnv(t)
	a := e.register("alice")
	other := decode[tokenResp](t, e.expect(http.StatusOK, "POST", "/api/v1/auth/login", "", map[string]string{
		"username": "alice", "password": "correct horse battery"}))
	e.expect(http.StatusNoContent, "POST", "/api/v1/auth/logout", a.AccessToken, map[string]string{"refresh_token": a.RefreshToken})
	e.now = e.now.Add(time.Hour)
	if resp, _ := e.refresh(a.RefreshToken); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("logged-out token accepted: %d", resp.StatusCode)
	}
	if resp, _ := e.refresh(other.RefreshToken); resp.StatusCode != http.StatusOK {
		t.Fatalf("a stale logged-out tab logged the other device out: %d", resp.StatusCode)
	}
}

func TestRefreshExpiredAndUnknown(t *testing.T) {
	e := newEnv(t)
	a := e.register("alice")
	if resp, _ := e.refresh("nonsense"); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unknown: %d", resp.StatusCode)
	}
	e.now = e.now.Add(31 * 24 * time.Hour)
	if resp, _ := e.refresh(a.RefreshToken); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired: %d", resp.StatusCode)
	}
}

func TestRotateRefreshTokenAtomic(t *testing.T) {
	e := newEnv(t)
	a := e.register("alice")
	ctx := context.Background()
	now := e.now.Unix()
	hash := hashOf(t, e, a.RefreshToken)

	// Eight racing rotations with no grace: exactly one wins.
	var wg sync.WaitGroup
	var mu sync.Mutex
	counts := map[store.RotateResult]int{}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			nt := &store.RefreshToken{ID: fmt.Sprintf("n%d", i), TokenHash: fmt.Sprintf("h%d", i), ExpiresAt: now + 1000, CreatedAt: now}
			res, _, err := e.st.RotateRefreshToken(ctx, hash, nt, now, -1)
			if err != nil {
				t.Errorf("rotate: %v", err)
				return
			}
			mu.Lock()
			counts[res]++
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if counts[store.RotateOK] != 1 || counts[store.RotateReuse] != 7 {
		t.Fatalf("rotation not atomic: %v", counts)
	}
}

func TestRotateFailureDoesNotStrandUser(t *testing.T) {
	e := newEnv(t)
	a := e.register("alice")
	ctx := context.Background()
	now := e.now.Unix()
	hash := hashOf(t, e, a.RefreshToken)
	old, _ := e.st.GetRefreshTokenByHash(ctx, hash)
	// The successor insert fails (primary-key clash): the old token must stay usable.
	bad := &store.RefreshToken{ID: old.ID, TokenHash: "zzz", ExpiresAt: now + 1000, CreatedAt: now}
	if _, _, err := e.st.RotateRefreshToken(ctx, hash, bad, now, 60); err == nil {
		t.Fatal("expected insert failure")
	}
	if resp, _ := e.refresh(a.RefreshToken); resp.StatusCode != http.StatusOK {
		t.Fatalf("user stranded after a failed rotation: %d", resp.StatusCode)
	}
}

func hashOf(t *testing.T, e *testEnv, raw string) string {
	t.Helper()
	return authHash(raw)
}

// ---------------------------------------------------------------- A13 delete-me brute force

func TestDeleteMeWrongPasswordLimited(t *testing.T) {
	e := newEnv(t)
	a := e.register("alice")
	for i := 0; i < 5; i++ {
		e.expect(http.StatusForbidden, "DELETE", "/api/v1/me", a.AccessToken, map[string]string{"password": "wrong password!!"})
	}
	// Sixth attempt, even with the right password, is refused until the window passes.
	e.expect(http.StatusTooManyRequests, "DELETE", "/api/v1/me", a.AccessToken, map[string]string{"password": "correct horse battery"})
	e.now = e.now.Add(16 * time.Minute)
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me", a.AccessToken, map[string]string{"password": "correct horse battery"})
}

func TestLogoutRateLimited(t *testing.T) {
	e := newEnv(t)
	a := e.register("alice")
	e.api.accountLimiter = newRateLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		e.expect(http.StatusNoContent, "POST", "/api/v1/auth/logout", a.AccessToken, map[string]string{"refresh_token": "x"})
	}
	e.expect(http.StatusTooManyRequests, "POST", "/api/v1/auth/logout", a.AccessToken, map[string]string{"refresh_token": "x"})
}

// ---------------------------------------------------------------- A17 audit log

func TestAuditLog(t *testing.T) {
	e := newEnv(t)
	e.register("alice")
	buf := e.captureLogs()
	e.login("alice", "SuperSecretWrong1", nil)
	for i := 0; i < 11; i++ {
		e.login("alice", "SuperSecretWrong1", nil)
	}
	out := buf.String()
	if !strings.Contains(out, "login failed") || !strings.Contains(out, "username=alice") || !strings.Contains(out, "ip=127.0.0.1") {
		t.Fatalf("failed login not audited:\n%s", out)
	}
	if !strings.Contains(out, "rate limited") || !strings.Contains(out, "/api/v1/auth/login") {
		t.Fatalf("rate-limit hit not audited:\n%s", out)
	}
	if strings.Contains(out, "SuperSecretWrong1") || strings.Contains(out, "correct horse") {
		t.Fatalf("password leaked into the log:\n%s", out)
	}
	if !strings.Contains(out, "level=INFO") {
		t.Fatal("audit events must be Info")
	}
}

// ---------------------------------------------------------------- A1 / A14 live feed cut-off

type wsClient struct {
	t *testing.T
	c *websocket.Conn
}

func (e *testEnv) wsConnect(tok tokenResp, familyID string) *wsClient {
	e.t.Helper()
	ticket := decode[struct {
		Ticket string `json:"ticket"`
	}](e.t, e.expect(http.StatusCreated, "POST", "/api/v1/ws-ticket", tok.AccessToken, map[string]string{"family_id": familyID}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, strings.Replace(e.srv.URL, "http", "ws", 1)+"/api/v1/ws?ticket="+ticket.Ticket, nil)
	if err != nil {
		e.t.Fatalf("ws dial: %v", err)
	}
	e.t.Cleanup(func() { _ = c.CloseNow() })
	w := &wsClient{t: e.t, c: c}
	if m := w.next(); !strings.Contains(m, `"snapshot"`) {
		e.t.Fatalf("first message: %s", m)
	}
	return w
}

func (w *wsClient) next() string {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, m, err := w.c.Read(ctx)
	if err != nil {
		w.t.Fatalf("ws read: %v", err)
	}
	return string(m)
}

// waitFor reads until a message containing sub arrives (pings are skipped).
func (w *wsClient) waitFor(sub string) string {
	w.t.Helper()
	for i := 0; i < 50; i++ {
		if m := w.next(); strings.Contains(m, sub) {
			return m
		}
	}
	w.t.Fatalf("never received %s", sub)
	return ""
}

// expectClosed reads until the server hangs up; any message type other than member data is fine.
func (w *wsClient) expectClosed() {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, m, err := w.c.Read(ctx)
		if err != nil {
			if ctx.Err() != nil {
				w.t.Fatal("connection still open")
			}
			return
		}
		if strings.Contains(string(m), `"member_update"`) || strings.Contains(string(m), `"place_event"`) {
			w.t.Fatalf("removed client still receives family data: %s", m)
		}
	}
}

func TestRemovedMemberLosesLiveFeed(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	fam := e.family(alice, bob)
	wa, wb := e.wsConnect(alice, fam), e.wsConnect(bob, fam)

	e.expect(http.StatusNoContent, "DELETE", "/api/v1/families/"+fam+"/members/"+bob.User.ID, alice.AccessToken, nil)
	wb.expectClosed()
	m := wa.waitFor(`"member_removed"`)
	var got wsMemberRemoved
	if err := json.Unmarshal([]byte(m), &got); err != nil || got.FamilyID != fam || got.UserID != bob.User.ID {
		t.Fatalf("member_removed payload: %s", m)
	}
	// A fresh ticket for bob is refused as well.
	e.expect(http.StatusNotFound, "POST", "/api/v1/ws-ticket", bob.AccessToken, map[string]string{"family_id": fam})
}

func TestLeavingFamilyAndDeletingAccountCutLiveFeed(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	carol := e.register("carol")
	fam := e.family(alice, bob)
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam+"/invite", alice.AccessToken, nil))
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", carol.AccessToken, map[string]string{"invite_code": inv.Code})
	wa, wb, wc := e.wsConnect(alice, fam), e.wsConnect(bob, fam), e.wsConnect(carol, fam)

	// Bob leaves on his own.
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/families/"+fam+"/members/"+bob.User.ID, bob.AccessToken, nil)
	wb.expectClosed()
	if m := wa.waitFor(`"member_removed"`); !strings.Contains(m, bob.User.ID) {
		t.Fatalf("alice: %s", m)
	}

	// Carol deletes her account.
	e.expect(http.StatusNoContent, "DELETE", "/api/v1/me", carol.AccessToken, map[string]string{"password": "correct horse battery"})
	wc.expectClosed()
	if m := wa.waitFor(carol.User.ID); !strings.Contains(m, "member_removed") {
		t.Fatalf("alice: %s", m)
	}
}

// ---------------------------------------------------------------- A10 deadlines

func rawRequest(t *testing.T, e *testEnv, req string, keepOpen time.Duration) string {
	t.Helper()
	c, err := net.Dial("tcp", strings.TrimPrefix(e.srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write([]byte(req))
	time.Sleep(keepOpen)
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	buf := make([]byte, 4096)
	n, _ := c.Read(buf)
	return string(buf[:n])
}

func TestSlowBodyIsCutOff(t *testing.T) {
	e := newEnv(t)
	e.api.readTimeout = 200 * time.Millisecond
	// Announces 100 bytes, sends 5, then stalls: the handler's body read must fail, not hang.
	got := rawRequest(t, e, "POST /api/v1/auth/login HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{\"use", 600*time.Millisecond)
	if !strings.HasPrefix(got, "HTTP/1.1 400") {
		t.Fatalf("slow body: %q", got)
	}
}

func TestDeadlinesDoNotLeakAcrossKeepAlive(t *testing.T) {
	e := newEnv(t)
	e.api.readTimeout = 150 * time.Millisecond
	e.api.writeTimeout = 150 * time.Millisecond
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 1}}
	defer client.CloseIdleConnections()
	for i := 0; i < 3; i++ {
		resp, err := client.Get(e.srv.URL + "/healthz")
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("request %d: %v", i, err)
		}
		_ = resp.Body.Close()
		time.Sleep(300 * time.Millisecond) // longer than both budgets: a leaked deadline would kill the next request
	}
}

func TestWebSocketSurvivesRequestDeadlines(t *testing.T) {
	e := newEnv(t)
	e.api.readTimeout = 100 * time.Millisecond
	e.api.writeTimeout = 100 * time.Millisecond
	alice := e.register("alice")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "F"}))
	w := e.wsConnect(alice, fam.ID)
	time.Sleep(400 * time.Millisecond)
	w.waitFor(`"ping"`) // server pings every 50 ms in tests
}

// ---------------------------------------------------------------- A11 shutdown

func TestCloseHangsUpWebSocketsAndBoundsPushWait(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", alice.AccessToken, map[string]string{"name": "F"}))
	w := e.wsConnect(alice, fam.ID)
	e.api.shutdownWait = 100 * time.Millisecond
	e.api.pushWG.Add(1) // a push that never finishes
	t0 := time.Now()
	e.api.Close()
	if d := time.Since(t0); d > 2*time.Second {
		t.Fatalf("Close blocked for %v", d)
	}
	w.expectClosed()
	e.api.pushWG.Done()
}

func authHash(raw string) string { return auth.HashToken(raw) }
