package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/privatemap"
)

type mapStatus struct {
	Available bool        `json:"available"`
	Areas     []string    `json:"areas"`
	Bounds    *[4]float64 `json:"bounds"`
	UpdatedAt *string     `json:"updated_at"`
	SizeBytes int64       `json:"size_bytes"`
	Build     *string     `json:"build"`
	Job       struct {
		State      string   `json:"state"`
		Areas      []string `json:"areas"`
		DoneBytes  int64    `json:"done_bytes"`
		TotalBytes int64    `json:"total_bytes"`
		StartedAt  *string  `json:"started_at"`
		Error      *string  `json:"error"`
	} `json:"job"`
	Catalogue []struct {
		ID       string     `json:"id"`
		Name     string     `json:"name"`
		Bounds   [4]float64 `json:"bounds"`
		EstBytes int64      `json:"est_bytes"`
	} `json:"catalogue"`
}

// mapDLEnv wires a Manager whose extraction step is fake (writes a tiny archive) and whose font
// source is a local server, so the handlers can be driven end to end without the network.
func mapDLEnv(t *testing.T, extract privatemap.ExtractFunc) (*testEnv, tokenResp, tokenResp, tokenResp) {
	t.Helper()
	e := newEnv(t)
	fonts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("glyphs")) }))
	t.Cleanup(fonts.Close)
	if extract == nil {
		extract = func(_ context.Context, _ string, _ [][4]float64, _ int, out string, progress func(int64, int64)) error {
			progress(0, 10)
			writeTinyPMTiles(t, out, []byte("tile-bytes"))
			progress(10, 10)
			return nil
		}
	}
	e.api.pm.Close()
	e.api.pm = privatemap.NewManager(privatemap.Config{
		DataDir: e.api.cfg.DataDir, BuildURL: "http://builds.invalid/20261214.pmtiles", FontsURL: fonts.URL,
		Extract: extract, DiskFree: func(string) (uint64, error) { return 1 << 50, nil }, Now: func() time.Time { return time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC) },
	})
	t.Cleanup(e.api.pm.Close)
	owner := e.register("olive")
	fam := decode[familyResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families", owner.AccessToken, map[string]string{"name": "Maps"}))
	inv := decode[inviteResp](t, e.expect(http.StatusCreated, "POST", "/api/v1/families/"+fam.ID+"/invite", owner.AccessToken, nil))
	member := e.register("mick")
	e.expect(http.StatusOK, "POST", "/api/v1/families/join", member.AccessToken, map[string]string{"invite_code": inv.Code})
	loner := e.register("lone") // belongs to no family
	return e, owner, member, loner
}

func (e *testEnv) mapStatus(token string) mapStatus {
	e.t.Helper()
	return decode[mapStatus](e.t, e.expect(http.StatusOK, "GET", "/api/v1/map/private", token, nil))
}

func (e *testEnv) waitJob(token string, states ...string) mapStatus {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st := e.mapStatus(token)
		for _, s := range states {
			if st.Job.State == s {
				return st
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.t.Fatalf("timed out waiting for %v", states)
	return mapStatus{}
}

func TestPrivateMapStatusShape(t *testing.T) {
	e, owner, member, loner := mapDLEnv(t, nil)
	e.expect(http.StatusUnauthorized, "GET", "/api/v1/map/private", "", nil)
	// Everyone signed in may read the status, including someone without a family.
	for _, tok := range []string{owner.AccessToken, member.AccessToken, loner.AccessToken} {
		st := e.mapStatus(tok)
		if st.Available || st.Areas == nil || len(st.Areas) != 0 || st.Bounds != nil || st.UpdatedAt != nil || st.SizeBytes != 0 || st.Build != nil {
			t.Fatalf("empty status: %+v", st)
		}
		if st.Job.State != "idle" || st.Job.Areas == nil || st.Job.StartedAt != nil || st.Job.Error != nil || st.Job.DoneBytes != 0 || st.Job.TotalBytes != 0 {
			t.Fatalf("idle job: %+v", st.Job)
		}
		if len(st.Catalogue) != 11 || st.Catalogue[0].ID != "netherlands" || st.Catalogue[0].EstBytes <= 0 || st.Catalogue[0].Bounds[0] >= st.Catalogue[0].Bounds[2] {
			t.Fatalf("catalogue: %+v", st.Catalogue)
		}
	}
	// The raw JSON uses explicit nulls and empty arrays.
	raw := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/map/private", owner.AccessToken, nil))
	for _, k := range []string{"available", "areas", "bounds", "updated_at", "size_bytes", "build", "job", "catalogue"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
	if raw["bounds"] != nil || raw["build"] != nil {
		t.Errorf("want nulls: %v", raw)
	}
}

func TestPrivateMapDownloadFlow(t *testing.T) {
	e, owner, member, loner := mapDLEnv(t, nil)
	e.expect(http.StatusUnauthorized, "POST", "/api/v1/map/private/download", "", map[string]any{"areas": []string{"netherlands"}})
	// Owner only.
	for _, tok := range []string{member.AccessToken, loner.AccessToken} {
		e.expect(http.StatusForbidden, "POST", "/api/v1/map/private/download", tok, map[string]any{"areas": []string{"netherlands"}})
		e.expect(http.StatusForbidden, "DELETE", "/api/v1/map/private/download", tok, nil)
		e.expect(http.StatusForbidden, "DELETE", "/api/v1/map/private", tok, nil)
	}
	// Bad requests.
	e.expect(http.StatusBadRequest, "POST", "/api/v1/map/private/download", owner.AccessToken, map[string]any{"areas": []string{}})
	e.expect(http.StatusBadRequest, "POST", "/api/v1/map/private/download", owner.AccessToken, map[string]any{})
	e.expect(http.StatusBadRequest, "POST", "/api/v1/map/private/download", owner.AccessToken, map[string]any{"areas": []string{"netherlands", "atlantis"}})
	e.expect(http.StatusBadRequest, "POST", "/api/v1/map/private/download", owner.AccessToken, "{not json")
	if st := e.mapStatus(owner.AccessToken); st.Job.State != "idle" {
		t.Fatalf("bad requests started a job: %+v", st.Job)
	}

	st := decode[mapStatus](t, e.expect(http.StatusAccepted, "POST", "/api/v1/map/private/download", owner.AccessToken, map[string]any{"areas": []string{"netherlands", "belgium"}}))
	if st.Job.State != "running" && st.Job.State != "done" {
		t.Fatalf("after start: %+v", st.Job)
	}
	done := e.waitJob(member.AccessToken, "done", "failed")
	if done.Job.State != "done" || done.Job.TotalBytes != 10 || done.Job.DoneBytes != 10 || done.Job.StartedAt == nil || done.Job.Error != nil {
		t.Fatalf("job: %+v", done.Job)
	}
	if !done.Available || len(done.Areas) != 2 || done.Areas[0] != "netherlands" || done.Areas[1] != "belgium" ||
		done.Bounds == nil || done.UpdatedAt == nil || done.SizeBytes <= 0 || done.Build == nil || *done.Build != "20261214" {
		t.Fatalf("status after job: %+v", done)
	}
	if *done.Job.StartedAt != "2026-12-14T09:00:00Z" {
		t.Fatalf("started_at %s", *done.Job.StartedAt)
	}
	// The served map and /config reflect it.
	cfg := decode[map[string]any](t, e.expect(http.StatusOK, "GET", "/api/v1/config", "", nil))
	if cfg["private_map"].(map[string]any)["available"] != true {
		t.Fatalf("config %v", cfg)
	}
	if got := e.expect(http.StatusOK, "GET", "/map/private/fonts/Noto%20Sans%20Regular/0-255.pbf", member.AccessToken, nil); string(got) != "glyphs" {
		t.Fatalf("font %q", got)
	}
	// Cancel with nothing running is a harmless 200.
	if st := decode[mapStatus](t, e.expect(http.StatusOK, "DELETE", "/api/v1/map/private/download", owner.AccessToken, nil)); st.Job.State != "done" && st.Job.State != "idle" {
		t.Fatalf("cancel idle: %+v", st.Job)
	}
	// Remove.
	gone := decode[mapStatus](t, e.expect(http.StatusOK, "DELETE", "/api/v1/map/private", owner.AccessToken, nil))
	if gone.Available || len(gone.Areas) != 0 || gone.SizeBytes != 0 || gone.Job.State != "idle" {
		t.Fatalf("after delete: %+v", gone)
	}
	e.expect(http.StatusNotFound, "GET", "/map/private/tiles.json", owner.AccessToken, nil)
	e.expect(http.StatusOK, "DELETE", "/api/v1/map/private", owner.AccessToken, nil) // idempotent
}

func TestPrivateMapConflictAndCancel(t *testing.T) {
	started := make(chan struct{}, 1)
	e, owner, member, _ := mapDLEnv(t, func(ctx context.Context, _ string, _ [][4]float64, _ int, _ string, progress func(int64, int64)) error {
		progress(25, 100)
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
	e.expect(http.StatusAccepted, "POST", "/api/v1/map/private/download", owner.AccessToken, map[string]any{"areas": []string{"luxembourg"}})
	<-started
	e.expect(http.StatusConflict, "POST", "/api/v1/map/private/download", owner.AccessToken, map[string]any{"areas": []string{"belgium"}})
	e.expect(http.StatusConflict, "DELETE", "/api/v1/map/private", owner.AccessToken, nil)
	st := e.mapStatus(member.AccessToken)
	if st.Job.State != "running" || st.Job.DoneBytes != 25 || st.Job.TotalBytes != 100 || len(st.Job.Areas) != 1 || st.Job.Areas[0] != "luxembourg" {
		t.Fatalf("running: %+v", st.Job)
	}
	if st := decode[mapStatus](t, e.expect(http.StatusOK, "DELETE", "/api/v1/map/private/download", owner.AccessToken, nil)); st.Job.State != "idle" || st.Available {
		t.Fatalf("after cancel: %+v", st)
	}
	// A new job can start after the cancel.
	e.expect(http.StatusAccepted, "POST", "/api/v1/map/private/download", owner.AccessToken, map[string]any{"areas": []string{"belgium"}})
	<-started
}

func TestPrivateMapFailedJobReportsError(t *testing.T) {
	e, owner, _, _ := mapDLEnv(t, func(context.Context, string, [][4]float64, int, string, func(int64, int64)) error {
		return errors.New("the map source answered HTTP 503")
	})
	e.expect(http.StatusAccepted, "POST", "/api/v1/map/private/download", owner.AccessToken, map[string]any{"areas": []string{"denmark"}})
	st := e.waitJob(owner.AccessToken, "failed", "done")
	if st.Job.State != "failed" || st.Job.Error == nil || *st.Job.Error != "The map source answered HTTP 503" || st.Available {
		t.Fatalf("failed: %+v", st)
	}
}

func TestPrivateMapStatusHandPlacedFile(t *testing.T) {
	e, owner, _, _ := mapDLEnv(t, nil)
	writeTinyPMTiles(t, filepath.Join(e.api.cfg.DataDir, "maps", "private.pmtiles"), []byte("t"))
	st := e.mapStatus(owner.AccessToken)
	if !st.Available || len(st.Areas) != 0 || st.Build != nil || st.UpdatedAt == nil || st.SizeBytes == 0 || st.Bounds == nil {
		t.Fatalf("%+v", st)
	}
}
