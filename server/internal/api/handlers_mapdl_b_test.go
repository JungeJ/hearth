package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JungeJ/hearth/server/internal/privatemap"
)

// Only the server admin (first registrant) manages the private map; a second family's owner may not.
func TestPrivateMapManagedByAdminOnly(t *testing.T) {
	e, admin, member, loner := mapDLEnv(t, nil)
	if !admin.User.IsAdmin || member.User.IsAdmin {
		t.Fatalf("first registrant must be admin: %+v %+v", admin.User, member.User)
	}
	// Another user founds their own family: owner of a family, but not the admin.
	e.expect(http.StatusCreated, "POST", "/api/v1/families", loner.AccessToken, map[string]string{"name": "Mine"})
	body := map[string]any{"areas": []string{"netherlands"}}
	e.expect(http.StatusForbidden, "POST", "/api/v1/map/private/download", loner.AccessToken, body)
	e.expect(http.StatusForbidden, "DELETE", "/api/v1/map/private/download", loner.AccessToken, nil)
	e.expect(http.StatusForbidden, "DELETE", "/api/v1/map/private", loner.AccessToken, nil)
	// ... while the admin can, and GET /me exposes the flag for the PWA.
	e.expect(http.StatusAccepted, "POST", "/api/v1/map/private/download", admin.AccessToken, body)
	e.waitJob(admin.AccessToken, "done")
	me := decode[struct {
		User struct {
			IsAdmin bool `json:"is_admin"`
		} `json:"user"`
	}](t, e.expect(http.StatusOK, "GET", "/api/v1/me", admin.AccessToken, nil))
	if !me.User.IsAdmin {
		t.Fatal("GET /me must expose user.is_admin")
	}
	me2 := decode[struct {
		User struct {
			IsAdmin bool `json:"is_admin"`
		} `json:"user"`
	}](t, e.expect(http.StatusOK, "GET", "/api/v1/me", member.AccessToken, nil))
	if me2.User.IsAdmin {
		t.Fatal("member is not admin")
	}
}

// Tiles need a family; tiles.json carries a version that changes with each rebuild.
func TestPrivateMapTilesNeedFamilyAndVersioned(t *testing.T) {
	e, admin, member, _ := mapDLEnv(t, nil)
	orphan := e.register("orphan")
	writeTinyPMTiles(t, filepath.Join(e.api.cfg.DataDir, "maps", "private.pmtiles"), []byte("tile"))
	e.expect(http.StatusForbidden, "GET", "/map/private/tiles.json", orphan.AccessToken, nil)
	e.expect(http.StatusForbidden, "GET", "/map/private/0/0/0.pbf", orphan.AccessToken, nil)
	e.expect(http.StatusForbidden, "GET", "/map/private/fonts/Noto/0-255.pbf", orphan.AccessToken, nil)
	e.expect(http.StatusUnauthorized, "GET", "/map/private/tiles.json", "", nil)
	raw := e.expect(http.StatusOK, "GET", "/map/private/tiles.json", member.AccessToken, nil)
	tj := decode[struct {
		Tiles []string `json:"tiles"`
	}](t, raw)
	if len(tj.Tiles) != 1 || !strings.Contains(tj.Tiles[0], "/map/private/{z}/{x}/{y}.pbf?v=") {
		t.Fatalf("tiles url must carry a version: %v", tj.Tiles)
	}
	v1 := tj.Tiles[0]
	// A rebuild (new mtime) changes the URL.
	p := filepath.Join(e.api.cfg.DataDir, "maps", "private.pmtiles")
	future := time.Now().Add(48 * time.Hour)
	if err := os.Chtimes(p, future, future); err != nil {
		t.Fatal(err)
	}
	tj2 := decode[struct {
		Tiles []string `json:"tiles"`
	}](t, e.expect(http.StatusOK, "GET", "/map/private/tiles.json", admin.AccessToken, nil))
	if tj2.Tiles[0] == v1 {
		t.Fatalf("version must change after a rebuild: %s", v1)
	}
	// The versioned URL still serves the tile.
	e.expect(http.StatusOK, "GET", "/map/private/0/0/0.pbf?v=123", member.AccessToken, nil)
}

// Not enough disk -> 507 insufficient_storage with a clear message; and no raw error text leaks.
func TestPrivateMapInsufficientStorage(t *testing.T) {
	e, admin, _, _ := mapDLEnv(t, nil)
	fonts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	t.Cleanup(fonts.Close)
	e.api.pm.Close()
	e.api.pm = privatemap.NewManager(privatemap.Config{DataDir: e.api.cfg.DataDir, FontsURL: fonts.URL,
		DiskFree: func(string) (uint64, error) { return 1 << 30, nil }})
	t.Cleanup(e.api.pm.Close)
	resp, raw := e.do("POST", "/api/v1/map/private/download", admin.AccessToken, map[string]any{"areas": []string{"germany", "france"}}, nil)
	if resp.StatusCode != http.StatusInsufficientStorage {
		t.Fatalf("status %d body %s", resp.StatusCode, raw)
	}
	env := decode[errorEnvelope](t, raw)
	if env.Error.Code != "insufficient_storage" || !strings.Contains(env.Error.Message, "free disk space") {
		t.Fatalf("error: %+v", env)
	}
	if e.mapStatus(admin.AccessToken).Job.State != "idle" {
		t.Fatal("no job may be started")
	}
}
