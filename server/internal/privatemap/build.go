package privatemap

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/JungeJ/hearth/server/internal/pmtiles"
)

// DefaultBuildURL is the Protomaps daily world build index.
const DefaultBuildURL = "https://build.protomaps.com"

// DefaultFontsURL hosts the Protomaps glyph PBFs.
const DefaultFontsURL = "https://protomaps.github.io/basemaps-assets/fonts"

// DiscoverBuild returns the URL and name of the newest world build. A base ending in ".pmtiles"
// is used as-is; otherwise <base>/YYYYMMDD.pmtiles is probed (ranged GET of the header) for today
// and the seven days before (UTC) until one answers with a valid header.
func DiscoverBuild(ctx context.Context, client *http.Client, base string, now time.Time) (srcURL, name string, err error) {
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, ".pmtiles") {
		return base, strings.TrimSuffix(path.Base(base), ".pmtiles"), nil
	}
	for back := 0; back <= 7; back++ {
		day := now.UTC().AddDate(0, 0, -back).Format("20060102")
		u := base + "/" + day + ".pmtiles"
		hb := make([]byte, pmtiles.HeaderLen)
		_, rerr := pmtiles.NewHTTPSource(ctx, u, pmtiles.HTTPOptions{Client: client, Retries: 1, Backoff: 200 * time.Millisecond}).ReadAt(hb, 0)
		if cerr := ctx.Err(); cerr != nil {
			return "", "", cerr
		}
		if rerr != nil {
			continue
		}
		if _, perr := pmtiles.ParseHeader(hb); perr != nil {
			continue
		}
		return u, day, nil
	}
	return "", "", errors.New("no recent map build found at the map source")
}
