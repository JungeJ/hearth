package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

// silentEnv: bob's phone has just posted at 12:00 in his own time zone and both members get pushes.
func silentEnv(t *testing.T, platform string) (*coarseEnv, *fakeSender) {
	t.Helper()
	c := newCoarseEnv(t, platform)
	c.enablePush(t)
	fs := &fakeSender{}
	c.api.push = fs
	c.subscribe(t, c.bob, "http://push.invalid/bob")
	c.subscribe(t, c.alice, "http://push.invalid/alice")
	c.atLocal(t, "America/New_York", 12, 0)
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	return c, fs
}

// atLocal sets bob's time zone and the clock to the next hh:mm there.
func (c *coarseEnv) atLocal(t *testing.T, tz string, h, m int) {
	t.Helper()
	loc, err := time.LoadLocation(tz)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.st.UpdateUserTZ(context.Background(), c.bob.User.ID, tz); err != nil {
		t.Fatal(err)
	}
	n := c.now.In(loc)
	at := time.Date(n.Year(), n.Month(), n.Day(), h, m, 0, 0, loc)
	if !at.After(n) {
		at = time.Date(n.Year(), n.Month(), n.Day()+1, h, m, 0, 0, loc)
	}
	c.now = at
}

func (c *coarseEnv) silentAlerts(fs *fakeSender) []string {
	c.t.Helper()
	c.api.checkSilentPhones(context.Background())
	c.api.pushWG.Wait()
	fs.mu.Lock()
	defer fs.mu.Unlock()
	var out []string
	for _, p := range fs.payload {
		if strings.Contains(p, "phone_silent") {
			out = append(out, p)
		}
	}
	return out
}

// Quiet mode by accident: nothing arrives any more. One alert after an hour, to bob only, and a new one
// only after the phone reported again.
func TestSilentPhoneAlertOncePerSilence(t *testing.T) {
	c, fs := silentEnv(t, "android")
	c.now = c.now.Add(59 * time.Minute)
	if got := c.silentAlerts(fs); len(got) != 0 {
		t.Fatalf("too early: %v", got)
	}
	c.now = c.now.Add(2 * time.Minute)
	c.silentAlerts(fs)
	got := c.silentAlerts(fs)
	if len(got) != 1 || !strings.Contains(got[0], silentTitle) || !strings.Contains(got[0], "at 12:00,") ||
		!strings.Contains(got[0], "Significant changes") {
		t.Fatalf("alerts: %v", got)
	}
	c.now = c.now.Add(5 * time.Hour)
	if got = c.silentAlerts(fs); len(got) != 1 {
		t.Fatalf("repeated: %v", got)
	}
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1}) // back at 18:01
	c.now = c.now.Add(61 * time.Minute)
	if got = c.silentAlerts(fs); len(got) != 2 || !strings.Contains(got[1], "at 18:01,") {
		t.Fatalf("no second alert: %v", got)
	}
}

// The 15 min ping of a phone lying still (the same old fix, or any other message) keeps it quiet.
func TestSilentPhonePingsKeepItQuiet(t *testing.T) {
	c, fs := silentEnv(t, "android")
	old := c.now.Unix()
	for i := 0; i < 12; i++ {
		c.now = c.now.Add(20 * time.Minute)
		c.bobNow(52.10, 5.10, 5, map[string]any{"t": "p", "m": 1, "tst": old})
		if got := c.silentAlerts(fs); len(got) != 0 {
			t.Fatalf("alert at %d: %v", i, got)
		}
	}
	c.now = c.now.Add(50 * time.Minute)
	if st, _ := c.otPost("bob", c.bp.Token, map[string]any{"_type": "status"}); st != http.StatusOK {
		t.Fatal(st)
	}
	c.now = c.now.Add(50 * time.Minute)
	if got := c.silentAlerts(fs); len(got) != 0 {
		t.Fatalf("status post ignored: %v", got)
	}
}

// Silent from the evening: no alert at night, one at 07:00.
func TestSilentPhoneNightWaits(t *testing.T) {
	c, fs := silentEnv(t, "android")
	c.atLocal(t, "America/New_York", 21, 30)
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	for _, d := range []time.Duration{time.Hour, 3 * time.Hour, 5*time.Hour + 29*time.Minute} { // 22:30, 01:30, 06:59
		c.now = c.now.Add(d)
		if got := c.silentAlerts(fs); len(got) != 0 {
			t.Fatalf("at night: %v", got)
		}
	}
	c.now = c.now.Add(time.Minute)
	got := c.silentAlerts(fs)
	if len(got) != 1 || !strings.Contains(got[0], " 21:30,") || strings.Contains(got[0], "at 21:30,") { // with the weekday
		t.Fatalf("in the morning: %v", got)
	}
}

// The wait follows the check-in interval of the phone's settings; Live wants Move mode.
func TestSilentPhoneFollowsSettings(t *testing.T) {
	c, fs := silentEnv(t, "android")
	c.otSettingsPut(c.bob.AccessToken, c.bp.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "battery"})
	c.now = c.now.Add(119 * time.Minute)
	if got := c.silentAlerts(fs); len(got) != 0 {
		t.Fatalf("battery saver, too early: %v", got)
	}
	c.now = c.now.Add(2 * time.Minute)
	if got := c.silentAlerts(fs); len(got) != 1 {
		t.Fatalf("battery saver: %v", got)
	}
	c.bobNow(52.10, 5.10, 5, map[string]any{"vel": 0, "m": 1})
	c.otSettingsPut(c.bob.AccessToken, c.bp.DeviceToken.ID, http.StatusOK, map[string]any{"preset": "live", "live_hours": 8})
	c.now = c.now.Add(61 * time.Minute)
	if got := c.silentAlerts(fs); len(got) != 2 || !strings.Contains(got[1], "on the map is Move ") {
		t.Fatalf("live: %v", got)
	}
}

// No alert for an iPhone, a paused member (until sharing resumes) or a removed phone, nor
// a second one after the Move-mode alert of the same silence.
func TestSilentPhoneExceptions(t *testing.T) {
	t.Run("iphone", func(t *testing.T) {
		c, fs := silentEnv(t, "ios")
		c.now = c.now.Add(3 * time.Hour)
		if got := c.silentAlerts(fs); len(got) != 0 {
			t.Fatal(got)
		}
	})
	t.Run("paused", func(t *testing.T) {
		c, fs := silentEnv(t, "android")
		c.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", c.bob.AccessToken, map[string]any{"paused": true})
		c.now = c.now.Add(3 * time.Hour)
		if got := c.silentAlerts(fs); len(got) != 0 {
			t.Fatal(got)
		}
		c.expect(http.StatusNoContent, "PUT", "/api/v1/me/sharing", c.bob.AccessToken, map[string]any{"paused": false})
		if got := c.silentAlerts(fs); len(got) != 1 {
			t.Fatal(got)
		}
	})
	t.Run("removed", func(t *testing.T) {
		c, fs := silentEnv(t, "android")
		if _, err := c.st.DB.Exec(`UPDATE device_tokens SET revoked_at = ? WHERE id = ?`, c.now.Unix(), c.bp.DeviceToken.ID); err != nil {
			t.Fatal(err)
		}
		c.now = c.now.Add(3 * time.Hour)
		if got := c.silentAlerts(fs); len(got) != 0 {
			t.Fatal(got)
		}
	})
	t.Run("move alert", func(t *testing.T) {
		c, fs := silentEnv(t, "android")
		if _, err := c.st.DB.Exec(`UPDATE devices SET chain_move_alert_at = ? WHERE id = ?`, c.now.Unix()+360, c.bp.DeviceToken.DeviceID); err != nil {
			t.Fatal(err)
		}
		c.now = c.now.Add(3 * time.Hour)
		if got := c.silentAlerts(fs); len(got) != 0 {
			t.Fatal(got)
		}
	})
}

// After a server start the phones first get time to check in.
func TestSilentPhoneGraceAfterStart(t *testing.T) {
	c, fs := silentEnv(t, "android")
	c.now = c.now.Add(3 * time.Hour)
	started := c.now
	c.now = c.now.Add(silentGrace - time.Minute)
	c.api.phoneWatchTick(context.Background(), started)
	c.api.pushWG.Wait()
	if len(fs.payload) != 0 {
		t.Fatalf("in the grace time: %v", fs.payload)
	}
	c.now = c.now.Add(time.Minute)
	c.api.phoneWatchTick(context.Background(), started)
	c.api.pushWG.Wait()
	if len(fs.payload) != 1 {
		t.Fatalf("after it: %v", fs.payload)
	}
}
