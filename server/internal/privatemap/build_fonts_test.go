package privatemap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDiscoverBuildProbesBackwards(t *testing.T) {
	data := planet(t)
	now := time.Date(2026, 12, 14, 23, 59, 0, 0, time.UTC)
	var probes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probes = append(probes, r.URL.Path)
		switch r.URL.Path {
		case "/20261212.pmtiles": // newest real build is 2 days old
			http.ServeContent(w, r, "x", time.Time{}, strings.NewReader(string(data)))
		case "/20261213.pmtiles": // garbage header: skipped
			_, _ = w.Write(make([]byte, 500))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u, name, err := DiscoverBuild(context.Background(), nil, srv.URL+"/", now)
	if err != nil || name != "20261212" || u != srv.URL+"/20261212.pmtiles" {
		t.Fatalf("%q %q %v", u, name, err)
	}
	if len(probes) != 3 || probes[0] != "/20261214.pmtiles" {
		t.Fatalf("probes %v", probes)
	}
}

func TestDiscoverBuildLimitsAndDirectURL(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	if _, _, err := DiscoverBuild(context.Background(), nil, srv.URL, now); err == nil || n.Load() != 8 {
		t.Fatalf("err %v after %d probes", err, n.Load())
	}
	u, name, err := DiscoverBuild(context.Background(), nil, "http://mirror.local/maps/test-build.pmtiles", now)
	if err != nil || u != "http://mirror.local/maps/test-build.pmtiles" || name != "test-build" {
		t.Fatalf("%q %q %v", u, name, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := DiscoverBuild(ctx, nil, srv.URL, now); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("cancelled: %v", err)
	}
}

func TestFetchFonts(t *testing.T) {
	var flaky atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "Medium/256-511") && flaky.Add(1) == 1 {
			http.Error(w, "try later", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("pbf"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := fetchFonts(context.Background(), nil, srv.URL+"/", root); err != nil {
		t.Fatal(err)
	}
	for _, f := range FontNames {
		for _, r := range GlyphRanges {
			if _, err := os.Stat(filepath.Join(dir, f, r+".pbf")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if flaky.Load() < 2 {
		t.Fatal("the 503 should have been retried")
	}
}

func TestFetchFontsFailures(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"404":   http.NotFound,
		"500":   func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "x", 500) },
		"empty": func(w http.ResponseWriter, _ *http.Request) {},
		"huge":  func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, maxGlyphBytes+10)) },
	} {
		srv := httptest.NewServer(h)
		root, _ := os.OpenRoot(t.TempDir())
		err := fetchFonts(context.Background(), srv.Client(), srv.URL, root)
		srv.Close()
		root.Close()
		if err == nil || !strings.Contains(err.Error(), "Noto Sans Regular") {
			t.Errorf("%s: %v", name, err)
		}
	}
	dead := httptest.NewServer(nil)
	u := dead.URL
	dead.Close()
	root, _ := os.OpenRoot(t.TempDir())
	defer root.Close()
	if err := fetchFonts(context.Background(), nil, u, root); err == nil {
		t.Error("dead server accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := fetchFonts(ctx, nil, u, root); err == nil {
		t.Error("cancelled context accepted")
	}
}

func TestCatalogue(t *testing.T) {
	c := Catalogue()
	if len(c) != 11 || c[0].ID != "netherlands" {
		t.Fatalf("%v", c)
	}
	seen := map[string]bool{}
	for _, a := range c {
		if seen[a.ID] || a.Name == "" || a.EstBytes <= 0 || !(a.Bounds[0] < a.Bounds[2] && a.Bounds[1] < a.Bounds[3]) {
			t.Fatalf("bad area %+v", a)
		}
		seen[a.ID] = true
		if _, err := neededIDs([][4]float64{a.Bounds}, MaxZoom); err != nil {
			t.Fatalf("%s at z%d: %v", a.ID, MaxZoom, err)
		}
	}
	c[0].ID = "mutated"
	if Catalogue()[0].ID != "netherlands" {
		t.Fatal("catalogue exposed")
	}
	as, err := Resolve([]string{"belgium", "netherlands", "belgium"})
	if err != nil || len(as) != 2 || as[0].ID != "netherlands" || IDs(as)[1] != "belgium" || len(BBoxes(as)) != 2 {
		t.Fatalf("%v %v", as, err)
	}
}
