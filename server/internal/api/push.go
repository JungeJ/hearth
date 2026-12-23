package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/JungeJ/hearth/server/internal/config"
	"github.com/JungeJ/hearth/server/internal/store"
)

// pushSender delivers one encrypted Web Push message and returns the push service's HTTP status.
type pushSender interface {
	Send(ctx context.Context, sub *store.PushSubscription, payload []byte, urgent bool) (status int, err error)
}

const (
	pushTTLSeconds  = 3600
	pushMaxInflight = 8
	pushSendTimeout = 15 * time.Second
)

const pingPushBody = "Your location will be shared automatically. Tap to share it right now."

// pushGroup maps a notification kind to the mute group of the user's push settings; "" = never pushed.
func pushGroup(kind string) string {
	switch kind {
	case "place_enter", "place_exit", "join", "leave":
		return "arrivals"
	case "ping_request":
		return "pings"
	case "battery_low":
		return "battery"
	}
	return ""
}

type webPushSender struct {
	pub, priv, subject string
	client             *http.Client
}

func newWebPushSender(cfg *config.Config) pushSender {
	if cfg.VAPIDPublicKey == "" || cfg.VAPIDPrivateKey == "" {
		return nil
	}
	return &webPushSender{
		pub: cfg.VAPIDPublicKey, priv: cfg.VAPIDPrivateKey, subject: cfg.VAPIDSubject,
		client: &http.Client{Timeout: pushSendTimeout},
	}
}

func (w *webPushSender) Send(ctx context.Context, sub *store.PushSubscription, payload []byte, urgent bool) (int, error) {
	urgency := webpush.UrgencyNormal
	if urgent {
		urgency = webpush.UrgencyHigh
	}
	resp, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
		Endpoint: sub.Endpoint,
		Keys:     webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth},
	}, &webpush.Options{
		HTTPClient: w.client, Subscriber: w.subject, VAPIDPublicKey: w.pub, VAPIDPrivateKey: w.priv,
		TTL: pushTTLSeconds, Urgency: urgency,
	})
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

// pushNotification fans a feed notification out as Web Push to the family's subscribed devices
// except the actor's. Asynchronous and bounded; never blocks ingest. Payload carries no coordinates.
// Per-user per-kind mute toggles are honoured in the subscription query (store.push_prefs);
// a ping request goes to the pinged member only.
func (s *Server) pushNotification(ctx context.Context, familyID string, n *store.Notification) {
	if s.push == nil {
		return
	}
	group := pushGroup(n.Kind)
	if group == "" {
		return
	}
	actor := ""
	if n.ActorUserID != nil {
		actor = *n.ActorUserID
	}
	extra := map[string]any{}
	_ = json.Unmarshal([]byte(n.Payload), &extra)
	only := ""
	if n.Kind == "ping_request" {
		only, _ = extra["target_user_id"].(string)
		if only == "" {
			return
		}
	}
	subs, err := s.store.ListPushSubscriptionsFiltered(ctx, familyID, actor, only, group)
	if err != nil || len(subs) == 0 {
		return
	}
	body := map[string]any{
		"kind": n.Kind, "message": n.Message, "title": n.Message, "body": "",
		"family_id": familyID, "notification_id": n.ID, "actor_id": actor,
	}
	for _, k := range []string{"place_id", "ping_id", "battery_pct"} {
		if v, ok := extra[k]; ok {
			body[k] = v
		}
	}
	if n.Kind == "ping_request" {
		body["body"] = pingPushBody
	}
	payload, _ := json.Marshal(body)
	urgent := n.Kind == "ping_request"
	for _, sub := range subs {
		s.pushWG.Add(1)
		go func(sub *store.PushSubscription) {
			defer s.pushWG.Done()
			s.pushSem <- struct{}{}
			defer func() { <-s.pushSem }()
			s.pushOne(sub, payload, urgent)
		}(sub)
	}
}

func (s *Server) pushOne(sub *store.PushSubscription, payload []byte, urgent bool) {
	// Detached from the request context: the HTTP response is already on its way.
	ctx, cancel := context.WithTimeout(context.Background(), pushSendTimeout)
	defer cancel()
	status, err := s.push.Send(ctx, sub, payload, urgent)
	switch {
	case err != nil:
		s.log.Warn("web push send failed", "sub", sub.ID)
	case status == http.StatusNotFound || status == http.StatusGone:
		_ = s.store.DeletePushSubscriptionByID(ctx, sub.ID)
		s.log.Info("web push subscription pruned", "sub", sub.ID, "status", status)
	case status >= 200 && status < 300:
		_ = s.store.MarkPushOK(ctx, sub.ID, s.now().Unix())
	default:
		s.log.Warn("web push rejected", "sub", sub.ID, "status", status)
	}
}

type pushSubscriptionReq struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

func validB64(v string, maxLen int) bool {
	if v == "" || len(v) > maxLen {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(v, "="))
	if err != nil {
		_, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(v, "="))
	}
	return err == nil
}

// pushHosts are the push services browsers hand out endpoints for. Anything else is refused so a
// client cannot make the server POST to an arbitrary host (SSRF). A leading "*." matches subdomains.
var pushHosts = []string{
	"fcm.googleapis.com",
	"android.googleapis.com",
	"web.push.apple.com",
	"*.push.apple.com",
	"updates.push.services.mozilla.com",
	"*.push.services.mozilla.com",
	"*.notify.windows.com",
}

// allowedPushHost reports whether host (no port) is on the push-service allow-list.
func allowedPushHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, h := range pushHosts {
		if suffix, ok := strings.CutPrefix(h, "*"); ok {
			if strings.HasSuffix(host, suffix) && len(host) > len(suffix) {
				return true
			}
		} else if host == h {
			return true
		}
	}
	return false
}

func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request) {
	var req pushSubscriptionReq
	if !decodeJSON(w, r, &req) {
		return
	}
	u, err := url.Parse(req.Endpoint)
	okScheme := err == nil && (u.Scheme == "https" || (u.Scheme == "http" && s.cfg.AllowPlainHTTP))
	if req.Endpoint == "" || len(req.Endpoint) > 1024 || !okScheme || u.Host == "" ||
		!validB64(req.Keys.P256dh, 200) || !validB64(req.Keys.Auth, 100) {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid push subscription")
		return
	}
	// ALLOW_PLAIN_HTTP (tests/smoke only) also lifts the host list: the fake push service is on localhost.
	if !s.cfg.AllowPlainHTTP && (u.Scheme != "https" || u.User != nil || !allowedPushHost(u.Hostname())) {
		writeErr(w, http.StatusBadRequest, "bad_request", "push endpoint must be https on a known push service (FCM, Apple, Mozilla, Windows)")
		return
	}
	ua := r.UserAgent()
	if len(ua) > 200 {
		ua = ua[:200]
	}
	if err := s.store.UpsertPushSubscription(r.Context(), &store.PushSubscription{
		ID: newID(), UserID: userIDFrom(r.Context()), Endpoint: req.Endpoint,
		P256dh: req.Keys.P256dh, Auth: req.Keys.Auth, UA: ua,
	}, s.now().Unix()); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Endpoint == "" || len(req.Endpoint) > 1024 {
		writeErr(w, http.StatusBadRequest, "bad_request", "endpoint required")
		return
	}
	if err := s.store.DeletePushSubscription(r.Context(), userIDFrom(r.Context()), req.Endpoint); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "db error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
