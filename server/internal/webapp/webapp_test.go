package webapp

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const indexHTML = `<!doctype html><html><head><script type="module" src="/app/_app/x.js"></script></head>` +
	`<body><script>boot()</script><script>
	more()
</script></body></html>`

func testHandler() *Handler {
	root := fstest.MapFS{
		"index.html":                  {Data: []byte(indexHTML)},
		"_app/immutable/entry/app.js": {Data: []byte("console.log(1)")},
		"_app/version.json":           {Data: []byte(`{"version":"1"}`)},
		"service-worker.js":           {Data: []byte("self.x=1")},
		"manifest.webmanifest":        {Data: []byte("{}")},
	}
	return newHandler(root, Options{BaseURL: "https://hearth.example.org", TileOrigins: []string{"https://tiles.example.org"}})
}

func get(h http.Handler, method, p string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, p, nil))
	return rec
}

func TestServesShellAndAssetsWithCaching(t *testing.T) {
	h := testHandler()
	cases := []struct {
		path, cache, body string
		code              int
	}{
		{"/app", "no-cache", "boot()", 200},
		{"/app/", "no-cache", "boot()", 200},
		{"/app/members/42", "no-cache", "boot()", 200}, // SPA route
		{"/app/_app/immutable/entry/app.js", "public, max-age=31536000, immutable", "console.log", 200},
		{"/app/_app/version.json", "no-cache", "version", 200},
		{"/app/service-worker.js", "no-cache", "self.x", 200},
		{"/app/_app/immutable/missing.js", "", "", 404},
		{"/app/missing.png", "", "", 404},
		{"/app/../../etc/passwd", "no-cache", "boot()", 200}, // cleaned, never escapes the FS
	}
	for _, c := range cases {
		rec := get(h, "GET", c.path)
		if rec.Code != c.code {
			t.Fatalf("%s: code %d", c.path, rec.Code)
		}
		if c.cache != "" && rec.Header().Get("Cache-Control") != c.cache {
			t.Fatalf("%s: cache %q", c.path, rec.Header().Get("Cache-Control"))
		}
		if !strings.Contains(rec.Body.String(), c.body) {
			t.Fatalf("%s: body %q", c.path, rec.Body.String())
		}
		if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: security headers missing", c.path)
		}
	}
	if rec := get(h, "POST", "/app"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: %d", rec.Code)
	}
	if rec := get(h, "HEAD", "/app/x"); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Fatalf("HEAD: %d %d", rec.Code, rec.Body.Len())
	}
}

func TestCSPHashesInlineScriptsOnly(t *testing.T) {
	csp := testHandler().CSP()
	for _, src := range []string{"boot()", "\n\tmore()\n"} {
		sum := sha256.Sum256([]byte(src))
		want := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !strings.Contains(csp, want) {
			t.Fatalf("csp lacks hash for %q: %s", src, csp)
		}
	}
	if strings.Count(csp, "'sha256-") != 2 {
		t.Fatalf("external script hashed: %s", csp)
	}
	for _, want := range []string{
		"default-src 'self'", "connect-src 'self' wss://hearth.example.org https://tiles.example.org",
		"img-src 'self' data: blob: https://tiles.example.org", "worker-src 'self' blob:",
		"frame-ancestors 'none'", "object-src 'none'",
	} {
		if !strings.Contains(csp, want) {
			t.Fatalf("csp lacks %q: %s", want, csp)
		}
	}
	if strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Fatalf("csp too loose: %s", csp)
	}
}

func TestNotBuiltAndEmbedded(t *testing.T) {
	h := newHandler(fstest.MapFS{"x": {Data: []byte("1")}}, Options{BaseURL: "http://localhost:8080"})
	rec := get(h, "GET", "/app/whatever.js")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "not part of this server build") {
		t.Fatalf("not built: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(h.CSP(), "ws://localhost:8080") {
		t.Fatalf("dev ws origin: %s", h.CSP())
	}
	// The real embedded FS always works (placeholder or a real build).
	if rec := get(New(Options{}), "GET", "/app"); rec.Code != 200 {
		t.Fatalf("embedded: %d", rec.Code)
	}
}
