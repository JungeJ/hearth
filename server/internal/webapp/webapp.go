// Package webapp serves the embedded Hearth PWA at /app: hashed assets are cached
// forever, the app shell and service worker never, and every response carries a strict CSP whose
// script hashes are computed from the build's inline bootstrap scripts.
package webapp

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Base is the path the PWA is served under (SvelteKit paths.base).
const Base = "/app"

// Options configure the CSP.
type Options struct {
	// BaseURL is the public origin (e.g. https://hearth.example.org); its wss:// form is
	// allowed for the WebSocket because Safari does not match ws(s) to 'self'.
	BaseURL string
	// TileOrigins are the map tile/style/glyph origins (e.g. https://tiles.openfreemap.org).
	TileOrigins []string
}

// Handler serves the PWA. root is the embedded dist directory.
type Handler struct {
	root     fs.FS
	index    []byte
	csp      string
	notBuilt bool
}

// New builds the handler from the embedded build.
func New(o Options) *Handler { return newHandler(mustSub(dist, "dist"), o) }

func mustSub(f fs.FS, dir string) fs.FS {
	s, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return s
}

const notBuiltPage = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Hearth</title>` +
	`<meta name="viewport" content="width=device-width, initial-scale=1"></head>` +
	`<body><p>The Hearth app is not part of this server build. Run <code>make web-embed</code> and rebuild.</p></body></html>`

var inlineScript = regexp.MustCompile(`(?s)<script(?:\s[^>]*)?>(.*?)</script>`)
var hasSrc = regexp.MustCompile(`<script[^>]*\ssrc=`)

func newHandler(root fs.FS, o Options) *Handler {
	h := &Handler{root: root}
	idx, err := fs.ReadFile(root, "index.html")
	if err != nil {
		h.notBuilt = true
		idx = []byte(notBuiltPage)
	}
	h.index = idx
	h.csp = buildCSP(idx, o)
	return h
}

// scriptHashes returns 'sha256-…' sources for every inline <script> in html.
func scriptHashes(html []byte) []string {
	var out []string
	for _, m := range inlineScript.FindAllSubmatchIndex(html, -1) {
		tag := html[m[0]:m[1]]
		if hasSrc.Match(tag) {
			continue
		}
		sum := sha256.Sum256(html[m[2]:m[3]])
		out = append(out, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return out
}

func buildCSP(index []byte, o Options) string {
	tiles := strings.Join(o.TileOrigins, " ")
	connect := []string{"'self'"}
	if u, err := url.Parse(o.BaseURL); err == nil && u.Host != "" {
		scheme := "wss"
		if u.Scheme == "http" {
			scheme = "ws"
		}
		connect = append(connect, scheme+"://"+u.Host)
	}
	if tiles != "" {
		connect = append(connect, tiles)
	}
	script := append([]string{"'self'"}, scriptHashes(index)...)
	img := "'self' data: blob:"
	if tiles != "" {
		img += " " + tiles
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src " + strings.Join(script, " "),
		"style-src 'self' 'unsafe-inline'", // Svelte transitions and MapLibre set inline styles
		"img-src " + img,
		"font-src 'self'",
		"connect-src " + strings.Join(connect, " "),
		"worker-src 'self' blob:", // service worker + MapLibre workers
		"manifest-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
}

// CSP returns the Content-Security-Policy sent with the app.
func (h *Handler) CSP() string { return h.csp }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	hdr := w.Header()
	hdr.Set("Content-Security-Policy", h.csp)
	hdr.Set("X-Content-Type-Options", "nosniff")
	hdr.Set("Referrer-Policy", "no-referrer")
	hdr.Set("Permissions-Policy", "geolocation=(self), camera=(), microphone=()")

	rel := strings.TrimPrefix(r.URL.Path, Base)
	rel = strings.TrimPrefix(path.Clean("/"+rel), "/")
	if rel != "" && rel != "index.html" && !h.notBuilt {
		if st, err := fs.Stat(h.root, rel); err == nil && !st.IsDir() {
			switch {
			case strings.HasPrefix(rel, "_app/immutable/"):
				hdr.Set("Cache-Control", "public, max-age=31536000, immutable")
			default: // service worker, manifest, version.json, icons: always revalidate
				hdr.Set("Cache-Control", "no-cache")
			}
			http.ServeFileFS(w, r, h.root, rel) // #nosec G703 -- embedded read-only FS; rel is path.Clean-ed and fs.ValidPath-checked by io/fs
			return
		}
		// Missing hashed assets are real 404s; anything else is a client-side route.
		if strings.HasPrefix(rel, "_app/") || path.Ext(rel) != "" {
			http.NotFound(w, r)
			return
		}
	}
	hdr.Set("Cache-Control", "no-cache")
	hdr.Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(h.index)
}
