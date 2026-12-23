package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Integration: an OwnTracks fixture post reaches another member live.
func TestOwnTracksPostBroadcastsOverWebSocket(t *testing.T) {
	e := newEnv(t)
	alice := e.register("alice")
	bob := e.register("bob")
	famID := e.family(alice, bob)
	e.expect(http.StatusCreated, "POST", "/api/v1/families/"+famID+"/places", alice.AccessToken, map[string]any{
		"name": "Home", "lat": 52.370216, "lon": 4.895168, "radius_m": 100, "icon": "home",
	})
	bp := e.connectPhone(bob.AccessToken, "android")

	ticket := decode[struct {
		Ticket string `json:"ticket"`
	}](t, e.expect(http.StatusCreated, "POST", "/api/v1/ws-ticket", alice.AccessToken, map[string]string{"family_id": famID}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, strings.Replace(e.srv.URL, "http", "ws", 1)+"/api/v1/ws?ticket="+ticket.Ticket, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer c.Close(websocket.StatusNormalClosure, "")
	if _, first, err := c.Read(ctx); err != nil || !strings.Contains(string(first), `"type":"snapshot"`) {
		t.Fatalf("snapshot: %v %s", err, first)
	}

	m := fixture(t, "location-ios.json") // inside Home
	m["tst"] = e.now.Unix()
	if st, _ := e.otPost("bob", bp.Token, m); st != http.StatusOK {
		t.Fatalf("post: %d", st)
	}

	var gotUpdate, gotPlace bool
	for !(gotUpdate && gotPlace) {
		_, msg, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("ws read (update=%v place=%v): %v", gotUpdate, gotPlace, err)
		}
		s := string(msg)
		gotUpdate = gotUpdate || (strings.Contains(s, `"type":"member_update"`) && strings.Contains(s, bob.User.ID))
		gotPlace = gotPlace || (strings.Contains(s, `"type":"place_event"`) && strings.Contains(s, `"kind":"enter"`))
	}
}
