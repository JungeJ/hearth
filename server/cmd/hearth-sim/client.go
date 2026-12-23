package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type client struct {
	base string
	hc   *http.Client
}

type httpError struct {
	Status int
	Body   string
}

func (e *httpError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body) }

// do sends a JSON request; bearer and basic are optional auth.
func (c *client) do(ctx context.Context, method, path, bearer string, basic *[2]string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if basic != nil {
		req.SetBasicAuth(basic[0], basic[1])
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		return &httpError{resp.StatusCode, strings.TrimSpace(string(b))}
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

type tokenResp struct {
	AccessToken string `json:"access_token"`
}

func (c *client) login(ctx context.Context, user, pass string) (string, error) {
	var t tokenResp
	err := c.do(ctx, "POST", "/api/v1/auth/login", "", nil, map[string]string{"username": user, "password": pass}, &t)
	return t.AccessToken, err
}

// session caches an access token per account and re-logs in before it expires (15 min TTL).
type session struct {
	mu      sync.Mutex
	user    string
	pass    string
	token   string
	fetched time.Time
}

func (s *session) get(ctx context.Context, c *client) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Since(s.fetched) < 10*time.Minute {
		return s.token, nil
	}
	t, err := c.login(ctx, s.user, s.pass)
	if err != nil {
		return "", err
	}
	s.token, s.fetched = t, time.Now()
	return t, nil
}

// ------------------------------------------------------------------ accounts (state file)

type account struct {
	Username string `json:"username"`
	Password string `json:"password"`
	UserID   string `json:"user_id"`
	sess     *session
}

func (a *account) session() *session {
	if a.sess == nil {
		a.sess = &session{user: a.Username, pass: a.Password}
	}
	return a.sess
}

type family struct {
	ID    string  `json:"id"`
	Owner account `json:"owner"`
}

type state struct {
	Base     string   `json:"base"`
	Families []family `json:"families"`
	Devices  []device `json:"devices"`
}

func loadOrCreateState(ctx context.Context, c *client, o options) (*state, error) {
	if b, err := os.ReadFile(o.state); err == nil {
		var st state
		if err := json.Unmarshal(b, &st); err != nil {
			return nil, err
		}
		if st.Base != c.base {
			return nil, fmt.Errorf("%s was created for %s, not %s", o.state, st.Base, c.base)
		}
		for i := range st.Devices {
			st.Devices[i].init(i)
		}
		return &st, nil
	}
	st := &state{Base: c.base}
	run := time.Now().UTC().Format("0102-1504")
	pass := "sim-" + randHex(12)
	const perFamily = 5
	nf := (o.devices + perFamily - 1) / perFamily
	if nf == 0 && o.viewers > 0 {
		nf = 1
	}
	register := func(name string) (account, error) {
		a := account{Username: name, Password: pass}
		var t tokenResp
		if err := c.do(ctx, "POST", "/api/v1/auth/register", "", nil,
			map[string]string{"username": name, "password": pass, "display_name": name}, &t); err != nil {
			return a, fmt.Errorf("register %s: %w", name, err)
		}
		var me struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		if err := c.do(ctx, "GET", "/api/v1/me", t.AccessToken, nil, nil, &me); err != nil {
			return a, err
		}
		a.UserID = me.User.ID
		a.sess = &session{user: name, pass: pass, token: t.AccessToken, fetched: time.Now()}
		return a, nil
	}
	for f := 0; f < nf; f++ {
		owner, err := register(fmt.Sprintf("sim-%s-owner%d", run, f))
		if err != nil {
			return nil, err
		}
		tok, _ := owner.session().get(ctx, c)
		var fam struct {
			ID string `json:"id"`
		}
		if err := c.do(ctx, "POST", "/api/v1/families", tok, nil, map[string]string{"name": fmt.Sprintf("Sim family %d", f)}, &fam); err != nil {
			return nil, fmt.Errorf("create family: %w", err)
		}
		st.Families = append(st.Families, family{ID: fam.ID, Owner: owner})
	}
	for i := 0; i < o.devices; i++ {
		fam := &st.Families[i/perFamily]
		ownerTok, err := fam.Owner.session().get(ctx, c)
		if err != nil {
			return nil, err
		}
		var inv struct {
			Code string `json:"invite_code"`
		}
		if err := c.do(ctx, "POST", "/api/v1/families/"+fam.ID+"/invite", ownerTok, nil, nil, &inv); err != nil {
			return nil, fmt.Errorf("invite: %w", err)
		}
		a, err := register(fmt.Sprintf("sim-%s-dev%02d", run, i))
		if err != nil {
			return nil, err
		}
		tok, _ := a.session().get(ctx, c)
		if err := c.do(ctx, "POST", "/api/v1/families/join", tok, nil, map[string]string{"invite_code": inv.Code}, nil); err != nil {
			return nil, fmt.Errorf("join: %w", err)
		}
		platform := []string{"android", "ios"}[i%2]
		var dt struct {
			Token string `json:"token"`
		}
		if err := c.do(ctx, "POST", "/api/v1/me/device-tokens", tok, nil, map[string]string{"platform": platform, "label": "sim"}, &dt); err != nil {
			return nil, fmt.Errorf("device token: %w", err)
		}
		d := device{Account: a, FamilyIdx: i / perFamily, Platform: platform, OTToken: dt.Token, Seed: int64(i + 1)}
		d.init(i)
		st.Devices = append(st.Devices, d)
	}
	// Places for each family at the devices' homes/works, so arrivals/departures and notifications run too.
	for i := range st.Devices {
		d := &st.Devices[i]
		fam := &st.Families[d.FamilyIdx]
		tok, err := fam.Owner.session().get(ctx, c)
		if err != nil {
			return nil, err
		}
		for _, p := range []struct {
			name string
			at   latLon
			icon string
		}{{"Home " + d.Account.Username[len(d.Account.Username)-2:], d.route.home, "home"}, {"Work " + d.Account.Username[len(d.Account.Username)-2:], d.route.work, "work"}} {
			_ = c.do(ctx, "POST", "/api/v1/families/"+fam.ID+"/places", tok, nil, map[string]any{
				"name": p.name, "lat": p.at.lat, "lon": p.at.lon, "radius_m": 150, "icon": p.icon}, nil)
		}
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(o.state, b, 0o600); err != nil {
		return nil, err
	}
	return st, nil
}
