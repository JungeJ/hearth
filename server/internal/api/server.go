package api

import (
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/JungeJ/hearth/server/internal/auth"
	"github.com/JungeJ/hearth/server/internal/config"
	"github.com/JungeJ/hearth/server/internal/pmtiles"
	"github.com/JungeJ/hearth/server/internal/privatemap"
	"github.com/JungeJ/hearth/server/internal/store"
	"github.com/JungeJ/hearth/server/internal/webapp"
	"github.com/JungeJ/hearth/server/internal/ws"
)

type Server struct {
	cfg     *config.Config
	store   *store.Store
	auth    *auth.Service
	hub     *ws.Hub
	tickets *ws.Tickets
	log     *slog.Logger
	maps    *pmtiles.Store      // private map ($DATA_DIR/maps/private.pmtiles), lazily opened
	pm      *privatemap.Manager // owner-triggered download job for that map

	loginLimiter     *auth.LoginLimiter
	loginIPFail      *auth.LoginLimiter // failed logins per client IP (spray protection)
	registerLimiter  *rateLimiter
	pwFailLimiter    *auth.LoginLimiter // wrong passwords on DELETE /me, per user
	accountLimiter   *rateLimiter       // logout / delete-me calls per user
	argonSem         chan struct{}      // bounds concurrent Argon2id work
	readTimeout      time.Duration      // per-request body read budget (not for WS)
	writeTimeout     time.Duration
	shutdownWait     time.Duration // how long Close waits for in-flight pushes
	joinLimiter      *rateLimiter
	joinInfoLimiter  *rateLimiter
	ingestLimiter    *rateLimiter
	otBucket         *tokenBucket
	heartbeatLimiter *rateLimiter
	pingLimiter      *rateLimiter
	exportLimiter    *rateLimiter
	wsTicketLimiter  *rateLimiter
	wsPingEvery      time.Duration
	chainHold        time.Duration // Android GPS chain: how long a reportLocation reply is held

	push    pushSender // nil when VAPID keys are unset
	pushSem chan struct{}
	pushWG  sync.WaitGroup

	userLocks sync.Map // user id -> *sync.Mutex: serialises ingest per user

	dbFailSince  atomic.Int64 // unix time the database write probe started failing, 0 = writable
	dbProbeEvery time.Duration
	dbStuckAfter time.Duration
	exit         func(code int) // os.Exit; tests replace it

	now func() time.Time
}

func New(cfg *config.Config, st *store.Store, log *slog.Logger) *Server {
	rl := max(cfg.RateLimitScale, 1)
	return &Server{
		cfg:     cfg,
		store:   st,
		auth:    auth.NewService(cfg.JWTSecret, cfg.AccessTTL),
		hub:     ws.NewHub(),
		tickets: ws.NewTickets(60 * time.Second),
		log:     log,
		maps:    pmtiles.NewStore(filepath.Join(cfg.DataDir, "maps"), "private.pmtiles"),
		pm: privatemap.NewManager(privatemap.Config{
			DataDir: cfg.DataDir, BuildURL: cfg.PrivateMapBuildURL, FontsURL: cfg.PrivateMapFontsURL, Log: log,
		}),
		loginLimiter: auth.NewLoginLimiter(10, 15*time.Minute),
		loginIPFail:  auth.NewLoginLimiter(30, 15*time.Minute),
		// Sign-up is rare for a family; scaled like the other per-user limits so the E2E suite,
		// which creates many accounts from one address, is not blocked.
		registerLimiter:  newRateLimiter(5*rl, time.Hour),
		pwFailLimiter:    auth.NewLoginLimiter(5, 15*time.Minute),
		accountLimiter:   newRateLimiter(30*rl, 15*time.Minute),
		argonSem:         make(chan struct{}, argonConcurrency),
		readTimeout:      30 * time.Second,
		writeTimeout:     60 * time.Second,
		shutdownWait:     5 * time.Second,
		dbProbeEvery:     dbProbeEvery,
		dbStuckAfter:     dbStuckAfter,
		exit:             osExit,
		joinLimiter:      newRateLimiter(10, 15*time.Minute),
		joinInfoLimiter:  newRateLimiter(30, 15*time.Minute),
		ingestLimiter:    newRateLimiter(90*rl, time.Minute),
		otBucket:         newTokenBucket(600*rl, 90*rl),
		chainHold:        chainHoldDefault,
		heartbeatLimiter: newRateLimiter(12*rl, time.Minute),
		pingLimiter:      newRateLimiter(6*rl, 10*time.Minute),
		exportLimiter:    newRateLimiter(3*rl, time.Hour),
		wsTicketLimiter:  newRateLimiter(12*rl, time.Minute),
		wsPingEvery:      25 * time.Second,
		now:              time.Now,
		push:             newWebPushSender(cfg),
		pushSem:          make(chan struct{}, pushMaxInflight),
	}
}

// Close stops background work owned by the server: it hangs up WebSocket clients (hijacked
// connections are not covered by http.Server.Shutdown), waits up to 5 s for in-flight pushes and
// stops a running map download.
func (s *Server) Close() {
	s.hub.CloseAll()
	done := make(chan struct{})
	go func() { s.pushWG.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(s.shutdownWait):
		s.log.Warn("shutdown: pushes still in flight")
	}
	s.pm.Close()
}

// MetricsHandler serves Prometheus metrics. It is deliberately not part of Handler(): main serves
// it on METRICS_ADDR only, so it is never reachable through the public reverse proxy (A12).
func (s *Server) MetricsHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	return mux
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// ops
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /api/v1/config", s.handleConfig)

	// public auth
	mux.HandleFunc("POST /api/v1/auth/register", s.handleRegister)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/refresh", s.handleRefresh)
	mux.HandleFunc("GET /api/v1/join-info", s.handleJoinInfo)

	// ws (ticket-authenticated)
	mux.HandleFunc("GET /api/v1/ws", s.handleWS)

	// account
	mux.HandleFunc("POST /api/v1/auth/logout", s.requireAuth(s.handleLogout))
	mux.HandleFunc("GET /api/v1/me", s.requireAuth(s.handleMe))
	mux.HandleFunc("PUT /api/v1/me", s.requireAuth(s.handleUpdateMe))
	mux.HandleFunc("DELETE /api/v1/me", s.requireAuth(s.handleDeleteMe))
	mux.HandleFunc("GET /api/v1/me/export", s.requireAuth(s.handleExportMe))
	mux.HandleFunc("DELETE /api/v1/me/locations", s.requireAuth(s.handleDeleteMyLocations))
	mux.HandleFunc("PUT /api/v1/me/device", s.requireAuth(s.handleUpsertDevice))
	mux.HandleFunc("PUT /api/v1/me/sharing", s.requireAuth(s.handleSharing))
	mux.HandleFunc("POST /api/v1/me/heartbeat", s.requireAuth(s.handleHeartbeat))
	mux.HandleFunc("PUT /api/v1/me/avatar", s.requireAuth(s.handleAvatarUpload))
	mux.HandleFunc("DELETE /api/v1/me/avatar", s.requireAuth(s.handleAvatarDelete))
	mux.HandleFunc("GET /api/v1/avatars/{uid}", s.requireAuth(s.handleAvatarGet))
	mux.HandleFunc("GET /api/v1/me/device-tokens", s.requireAuth(s.handleListDeviceTokens))
	mux.HandleFunc("POST /api/v1/me/device-tokens", s.requireAuth(s.handleCreateDeviceToken))
	mux.HandleFunc("DELETE /api/v1/me/device-tokens/{id}", s.requireAuth(s.handleRevokeDeviceToken))
	mux.HandleFunc("GET /api/v1/me/device-tokens/{id}/settings", s.requireAuth(s.handleGetOTSettings))
	mux.HandleFunc("PUT /api/v1/me/device-tokens/{id}/settings", s.requireAuth(s.handlePutOTSettings))

	mux.HandleFunc("POST /api/v1/me/push-subscriptions", s.requireAuth(s.handlePushSubscribe))
	mux.HandleFunc("DELETE /api/v1/me/push-subscriptions", s.requireAuth(s.handlePushUnsubscribe))

	// OwnTracks (HTTP Basic with a per-device token)
	mux.HandleFunc("POST /api/v1/owntracks", s.handleOwnTracks)

	// families
	mux.HandleFunc("POST /api/v1/families", s.requireAuth(s.handleCreateFamily))
	mux.HandleFunc("POST /api/v1/families/join", s.requireAuth(s.handleJoinFamily))
	mux.HandleFunc("PUT /api/v1/families/{id}", s.requireAuth(s.handleUpdateFamily))
	mux.HandleFunc("POST /api/v1/families/{id}/invite", s.requireAuth(s.handleInvite))
	mux.HandleFunc("GET /api/v1/families/{id}/members", s.requireAuth(s.handleMembers))
	mux.HandleFunc("DELETE /api/v1/families/{id}/members/{uid}", s.requireAuth(s.handleRemoveMember))
	mux.HandleFunc("GET /api/v1/families/{id}/places", s.requireAuth(s.handleListPlaces))
	mux.HandleFunc("POST /api/v1/families/{id}/places", s.requireAuth(s.handleCreatePlace))
	mux.HandleFunc("PUT /api/v1/places/{id}", s.requireAuth(s.handleUpdatePlace))
	mux.HandleFunc("DELETE /api/v1/places/{id}", s.requireAuth(s.handleDeletePlace))
	mux.HandleFunc("GET /api/v1/places/{id}/stats", s.requireAuth(s.handlePlaceStats))
	mux.HandleFunc("GET /api/v1/places/{id}/wifi", s.requireAuth(s.handleListPlaceWifi))
	mux.HandleFunc("POST /api/v1/places/{id}/wifi", s.requireAuth(s.handleAddPlaceWifi))
	mux.HandleFunc("DELETE /api/v1/places/{id}/wifi/{wifiId}", s.requireAuth(s.handleDeletePlaceWifi))
	mux.HandleFunc("GET /api/v1/places/{id}/wifi/suggestions", s.requireAuth(s.handleWifiSuggestions))
	mux.HandleFunc("GET /api/v1/families/{id}/events", s.requireAuth(s.handleEvents))

	// private map download; the tile/font routes are registered elsewhere
	mux.HandleFunc("GET /api/v1/map/private", s.requireAuth(s.handlePrivateMapStatus))
	mux.HandleFunc("POST /api/v1/map/private/download", s.requireAuth(s.handlePrivateMapDownload))
	mux.HandleFunc("DELETE /api/v1/map/private/download", s.requireAuth(s.handlePrivateMapCancel))
	mux.HandleFunc("DELETE /api/v1/map/private", s.requireAuth(s.handlePrivateMapDelete))

	// locations
	mux.HandleFunc("POST /api/v1/locations", s.requireAuth(s.handleIngest))
	mux.HandleFunc("GET /api/v1/members/{uid}/location", s.requireAuth(s.handleMemberLocation))
	mux.HandleFunc("GET /api/v1/members/{uid}/history", s.requireAuth(s.handleMemberHistory))
	mux.HandleFunc("GET /api/v1/members/{uid}/timeline", s.requireAuth(s.handleMemberTimeline))
	mux.HandleFunc("GET /api/v1/members/{uid}/export", s.requireAuth(s.handleMemberExport))
	mux.HandleFunc("POST /api/v1/members/{uid}/ping", s.requireAuth(s.handlePing))
	mux.HandleFunc("GET /api/v1/me/pings/{id}", s.requireAuth(s.handleGetPing))
	mux.HandleFunc("GET /api/v1/me/push-prefs", s.requireAuth(s.handleGetPushPrefs))
	mux.HandleFunc("PUT /api/v1/me/push-prefs", s.requireAuth(s.handlePutPushPrefs))

	// ws ticket
	mux.HandleFunc("POST /api/v1/ws-ticket", s.requireAuth(s.handleWSTicket))

	// Private map: family members only; MapLibre sends the bearer token itself.
	mux.HandleFunc("GET /map/private/tiles.json", s.requireMember(s.handlePrivateTileJSON))
	mux.HandleFunc("GET /map/private/fonts/{fontstack}/{rng}", s.requireMember(s.handlePrivateFont))
	mux.HandleFunc("GET /map/private/{z}/{x}/{y}", s.requireMember(s.handlePrivateTile))

	// Hearth PWA (embedded build) and the root redirect.
	app := webapp.New(webapp.Options{BaseURL: s.cfg.BaseURL, TileOrigins: s.cfg.MapTileOrigins})
	mux.Handle("GET /app", app)
	mux.Handle("GET /app/", app)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, webapp.Base, http.StatusFound)
	})

	return s.withMiddleware(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	out := healthDTO{Status: "ok", Version: s.cfg.Version, DB: "ok"}
	if err := s.store.Ping(r.Context()); err != nil {
		out.Status = "degraded"
		out.DB = "error"
		writeJSON(w, http.StatusServiceUnavailable, out)
		return
	}
	if !s.dbWritable() { // reads work, writes do not: a held write lock (see db_watchdog.go)
		out.Status = "degraded"
		out.DB = "locked"
		writeJSON(w, http.StatusServiceUnavailable, out)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, serverConfigDTO{
		MinAppVersion:  s.cfg.MinAppVersion,
		HistoryMaxDays: s.cfg.RetentionDays,
		VAPIDPublicKey: s.cfg.VAPIDPublicKey,
		PrivateMap:     s.privateMapInfo(),
		Registration:   s.registrationMode(),
	})
}
