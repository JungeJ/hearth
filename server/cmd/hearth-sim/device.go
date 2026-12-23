package main

import (
	"context"
	"errors"
	"math"
	"math/rand"
	"sync"
	"time"
)

type latLon struct{ lat, lon float64 }

// route is one simulated person's weekly pattern, derived deterministically from the seed.
type route struct {
	home, work  latLon
	leave, back time.Duration // time of day the commute starts (weekdays)
	tripSpeed   float64       // m/s
	walkStart   time.Duration // weekend walk start
	walkRadiusM float64
}

const (
	walkSpeed    = 1.4 // m/s
	movingEvery  = 60 * time.Second
	stationaryHB = 15 * time.Minute // OwnTracks `ping` default in the Hearth profile
	maxQueue     = 20000
)

func newRoute(seed int64) route {
	r := rand.New(rand.NewSource(seed)) // #nosec G404 -- deterministic simulation, not security
	home := latLon{52.09 + (r.Float64()-0.5)*0.2, 5.12 + (r.Float64()-0.5)*0.3}
	dist := 3000 + r.Float64()*12000
	bearing := r.Float64() * 2 * math.Pi
	work := offset(home, dist*math.Cos(bearing), dist*math.Sin(bearing))
	speed := 12.0
	if dist < 6000 {
		speed = 5 // bike
	}
	return route{
		home: home, work: work,
		leave:     7*time.Hour + 20*time.Minute + time.Duration(r.Intn(40))*time.Minute,
		back:      16*time.Hour + 20*time.Minute + time.Duration(r.Intn(60))*time.Minute,
		tripSpeed: speed, walkStart: 10*time.Hour + time.Duration(r.Intn(120))*time.Minute,
		walkRadiusM: 5000 / (2 * math.Pi),
	}
}

// offset moves p by north/east metres.
func offset(p latLon, northM, eastM float64) latLon {
	return latLon{p.lat + northM/111320, p.lon + eastM/(111320*math.Cos(p.lat*math.Pi/180))}
}

func distM(a, b latLon) float64 {
	dn := (b.lat - a.lat) * 111320
	de := (b.lon - a.lon) * 111320 * math.Cos(a.lat*math.Pi/180)
	return math.Hypot(dn, de)
}

func lerp(a, b latLon, f float64) latLon {
	return latLon{a.lat + (b.lat-a.lat)*f, a.lon + (b.lon-a.lon)*f}
}

// at returns the simulated position at sim time t, whether the person is moving, and the speed (m/s).
func (r route) at(t time.Time) (latLon, bool, float64) {
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	tod := t.Sub(day)
	if wd := t.Weekday(); wd == time.Saturday || wd == time.Sunday {
		walkDur := time.Duration(2 * math.Pi * r.walkRadiusM / walkSpeed * float64(time.Second))
		if tod >= r.walkStart && tod < r.walkStart+walkDur {
			// loop that starts and ends at home: circle through home
			a := 2 * math.Pi * float64(tod-r.walkStart) / float64(walkDur)
			c := offset(r.home, r.walkRadiusM, 0)
			return offset(c, -r.walkRadiusM*math.Cos(a), r.walkRadiusM*math.Sin(a)), true, walkSpeed
		}
		return r.home, false, 0
	}
	trip := time.Duration(distM(r.home, r.work) / r.tripSpeed * float64(time.Second))
	switch {
	case tod < r.leave:
		return r.home, false, 0
	case tod < r.leave+trip:
		return lerp(r.home, r.work, float64(tod-r.leave)/float64(trip)), true, r.tripSpeed
	case tod < r.back:
		return r.work, false, 0
	case tod < r.back+trip:
		return lerp(r.work, r.home, float64(tod-r.back)/float64(trip)), true, r.tripSpeed
	default:
		return r.home, false, 0
	}
}

// simClock maps wall time to simulated time (speed-up for shorter runs).
type simClock struct {
	start time.Time
	speed float64
}

func newSimClock(start time.Time, speed float64) simClock {
	if speed <= 0 {
		speed = 1
	}
	return simClock{start, speed}
}

func (c simClock) now() time.Time {
	return c.start.Add(time.Duration(float64(time.Since(c.start)) * c.speed))
}

func (c simClock) real(d time.Duration) time.Duration {
	r := time.Duration(float64(d) / c.speed)
	if r < time.Second {
		r = time.Second // keeps every device under the server's 90 posts/min ingest limit
	}
	return r
}

// ------------------------------------------------------------------ device

type otMsg struct {
	Type string  `json:"_type"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Tst  int64   `json:"tst"`
	Acc  int     `json:"acc"`
	Vel  int     `json:"vel"`
	Batt int     `json:"batt"`
	BS   int     `json:"bs"`
	T    string  `json:"t,omitempty"`
}

type device struct {
	Account   account `json:"account"`
	FamilyIdx int     `json:"family_idx"`
	Platform  string  `json:"platform"`
	OTToken   string  `json:"ot_token"`
	Seed      int64   `json:"seed"`

	route   route
	mu      *sync.Mutex
	queue   []otMsg
	lastTst int64
	battery float64
}

func (d *device) init(int) {
	d.route = newRoute(d.Seed)
	d.mu = &sync.Mutex{}
	d.battery = 60 + float64(d.Seed%40)
}

func runDevice(ctx context.Context, c *client, d *device, clock simClock, l *ledger, s *stats) {
	var lastSim time.Time
	var wasMoving bool
	first := true
	wake := time.NewTicker(clock.real(movingEvery))
	defer wake.Stop()
	for {
		now := clock.now()
		pos, moving, speed := d.route.at(now)
		due := first || moving != wasMoving ||
			(moving && now.Sub(lastSim) >= movingEvery) ||
			(!moving && now.Sub(lastSim) >= stationaryHB)
		if due {
			trigger := "t"
			if !moving && !first && moving == wasMoving {
				trigger = "p" // heartbeat ping
			}
			d.enqueue(pos, moving, speed, trigger, now.Sub(lastSim), s)
			lastSim, wasMoving, first = now, moving, false
		}
		d.flush(ctx, c, l, s)
		select {
		case <-ctx.Done():
			return
		case <-wake.C:
		}
	}
}

func (d *device) enqueue(p latLon, moving bool, speed float64, trigger string, simElapsed time.Duration, s *stats) {
	d.mu.Lock()
	defer d.mu.Unlock()
	tst := time.Now().Unix()
	if tst <= d.lastTst {
		tst = d.lastTst + 1 // unique per device, like a real phone's timestamps
	}
	d.lastTst = tst
	// battery: -0.4 %/h moving, -0.1 %/h still, charge at home overnight
	h := simElapsed.Hours()
	if moving {
		d.battery -= 0.4 * h
	} else {
		d.battery -= 0.1 * h
	}
	bs := 1
	if hour := time.Unix(tst, 0).Hour(); !moving && (hour >= 23 || hour < 6) {
		d.battery, bs = math.Min(100, d.battery+30*h), 2
	}
	d.battery = math.Max(5, d.battery)
	acc := 8
	if !moving {
		acc = 25
	}
	d.queue = append(d.queue, otMsg{Type: "location", Lat: round6(p.lat), Lon: round6(p.lon), Tst: tst, Acc: acc,
		Vel: int(speed * 3.6), Batt: int(d.battery), BS: bs, T: trigger})
	if len(d.queue) > maxQueue {
		d.queue = d.queue[len(d.queue)-maxQueue:]
		s.dropped(1)
	}
	s.queued(1)
}

// flush posts queued points oldest first, one per request (OwnTracks HTTP mode); stops at the first
// failure and keeps the rest for the next attempt — the same contract a phone's offline queue has.
func (d *device) flush(ctx context.Context, c *client, l *ledger, s *stats) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for len(d.queue) > 0 {
		m := d.queue[0]
		start := time.Now()
		var resp []any
		err := c.do(ctx, "POST", "/api/v1/owntracks", "", &[2]string{d.Account.Username, d.OTToken}, m, &resp)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				s.postErr()
			}
			return
		}
		s.postOK(time.Since(start))
		l.Add(d.Account.UserID, m.Tst, m.Lat, m.Lon)
		d.queue = d.queue[1:]
		s.queued(-1)
	}
}

func round6(f float64) float64 { return math.Round(f*1e6) / 1e6 }
