package api

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/JungeJ/hearth/server/internal/auth"
)

// argonConcurrency bounds simultaneous Argon2id operations (each uses 64 MiB): the container has
// 256 MB, so a handful of parallel register/login calls would otherwise OOM it (A5).
const argonConcurrency = 2

// refreshGraceSec: presenting a refresh token that was rotated less than this long ago is a benign
// retry (two tabs, a lost response, iOS killing the PWA before it stored the new token) (A2).
const refreshGraceSec = 60

func (s *Server) acquireArgon(ctx context.Context) bool {
	select {
	case s.argonSem <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *Server) releaseArgon() { <-s.argonSem }

// hashPassword runs auth.HashPassword under the global Argon2id semaphore.
func (s *Server) hashPassword(ctx context.Context, pw string) (string, error) {
	if !s.acquireArgon(ctx) {
		return "", ctx.Err()
	}
	defer s.releaseArgon()
	return auth.HashPassword(pw)
}

// verifyPassword checks pw against hash under the semaphore. An empty hash means "no such user":
// the same work is done against a dummy hash so timing does not reveal which usernames exist (A7).
func (s *Server) verifyPassword(ctx context.Context, hash, pw string) bool {
	if !s.acquireArgon(ctx) {
		return false
	}
	defer s.releaseArgon()
	if hash == "" {
		auth.DummyVerify(pw)
		return false
	}
	return auth.VerifyPassword(hash, pw)
}

// clientIP returns the caller's address for rate limiting. Behind a trusted reverse proxy
// (TRUSTED_PROXIES) it is the right-most X-Forwarded-For hop that is not itself a trusted proxy;
// otherwise (or when the header is malformed) the socket peer address (A3).
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if len(s.cfg.TrustedProxies) == 0 {
		return host
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || !s.trusted(peer.Unmap()) {
		return host
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return host // garbage in the chain: do not guess
		}
		a = a.Unmap()
		if !s.trusted(a) {
			return a.String()
		}
	}
	return host
}

func (s *Server) trusted(a netip.Addr) bool {
	for _, p := range s.cfg.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// audit logs a security-relevant event at Info (A17). Never pass passwords or tokens.
func (s *Server) audit(event string, args ...any) {
	s.log.Info(event, append([]any{"audit", true}, args...)...)
}

// ---- request deadlines (A10) ----

// deadlineMW bounds how long a client may take to send the request body and to receive the
// response, per request, with http.ResponseController. The WebSocket upgrade is exempt (the hijacked
// connection must not inherit a deadline) and private-map / export routes get a longer write budget.
// The write deadline is cleared when the handler returns so it never leaks onto a kept-alive connection.
func (s *Server) deadlineMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/ws" {
			next.ServeHTTP(w, r)
			return
		}
		rc := http.NewResponseController(w)
		write := s.writeTimeout
		if strings.HasPrefix(r.URL.Path, "/map/private/") || strings.HasSuffix(r.URL.Path, "/export") {
			write = 10 * time.Minute
		}
		_ = rc.SetReadDeadline(time.Now().Add(s.readTimeout))
		_ = rc.SetWriteDeadline(time.Now().Add(write))
		// net/http re-arms the read deadline for every request (and must still be able to drain an
		// unread body after we answered), but it never clears a write deadline we set: do that here.
		defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
		next.ServeHTTP(w, r)
	})
}
