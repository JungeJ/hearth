package privatemap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Fonts and glyph ranges fetched for the private map (Latin plus extended Latin; the Protomaps
// style uses these stacks).
var (
	FontNames   = []string{"Noto Sans Regular", "Noto Sans Medium", "Noto Sans Italic"}
	GlyphRanges = []string{"0-255", "256-511", "512-767", "768-1023", "7680-7935", "8192-8447"}
)

const maxGlyphBytes = 4 << 20

// glyphBackoff is the pause before a glyph retry (times the attempt number).
var glyphBackoff = 500 * time.Millisecond

// fetchFonts downloads every font/range into dir (an os.Root over an empty directory).
func fetchFonts(ctx context.Context, client *http.Client, baseURL string, dir *os.Root) error {
	if client == nil {
		client = http.DefaultClient
	}
	base := strings.TrimRight(baseURL, "/")
	for _, font := range FontNames {
		if err := dir.MkdirAll(font, 0o750); err != nil {
			return err
		}
		for _, rng := range GlyphRanges {
			if err := fetchGlyph(ctx, client, base+"/"+url.PathEscape(font)+"/"+rng+".pbf", dir, font+"/"+rng+".pbf"); err != nil {
				return fmt.Errorf("glyphs %s %s: %w", font, rng, err)
			}
		}
	}
	return nil
}

func fetchGlyph(ctx context.Context, client *http.Client, u string, dir *os.Root, rel string) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * glyphBackoff):
			}
		}
		var retry bool
		if retry, err = fetchGlyphOnce(ctx, client, u, dir, rel); err == nil || !retry || ctx.Err() != nil {
			break
		}
	}
	if cerr := ctx.Err(); cerr != nil {
		return cerr
	}
	return err
}

func fetchGlyphOnce(ctx context.Context, client *http.Client, u string, dir *os.Root, rel string) (retry bool, err error) {
	rctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, u, nil)
	if err != nil {
		return false, err
	}
	resp, err := client.Do(req) // #nosec G704 -- URL is built from server configuration and fixed font names
	if err != nil {
		return true, errors.New("font source unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests, fmt.Errorf("font source answered HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxGlyphBytes+1))
	if err != nil {
		return true, errors.New("font download was interrupted")
	}
	if len(b) == 0 || len(b) > maxGlyphBytes {
		return false, errors.New("font file has an unexpected size")
	}
	return false, dir.WriteFile(rel, b, 0o600)
}
