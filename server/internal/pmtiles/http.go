package pmtiles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// HTTPOptions tunes a remote archive source. Zero values pick sensible defaults.
type HTTPOptions struct {
	Client         *http.Client
	Retries        int           // extra attempts after the first for transient failures (0 = default 3, negative = none)
	Backoff        time.Duration // first retry delay, doubled each time (default 500 ms)
	RequestTimeout time.Duration // per request (default 2 min)
}

// HTTPSource reads byte ranges of one remote file with HTTP Range requests. It implements
// io.ReaderAt, so NewReaderAt can parse a remote PMTiles archive (header, directories, tiles).
type HTTPSource struct {
	ctx context.Context
	url string
	o   HTTPOptions
}

// NewHTTPSource returns a range reader for url; every request honours ctx.
func NewHTTPSource(ctx context.Context, url string, o HTTPOptions) *HTTPSource {
	if o.Client == nil {
		o.Client = http.DefaultClient
	}
	switch {
	case o.Retries == 0:
		o.Retries = 3
	case o.Retries < 0:
		o.Retries = 0
	}
	if o.Backoff <= 0 {
		o.Backoff = 500 * time.Millisecond
	}
	if o.RequestTimeout <= 0 {
		o.RequestTimeout = 2 * time.Minute
	}
	return &HTTPSource{ctx: ctx, url: url, o: o}
}

// OpenHTTP opens a remote archive: the header and root directory are fetched right away.
func OpenHTTP(ctx context.Context, url string, o HTTPOptions) (*Reader, error) {
	return NewReaderAt(NewHTTPSource(ctx, url, o), nil)
}

type statusError int

func (e statusError) Error() string { return fmt.Sprintf("map source answered HTTP %d", int(e)) }

// ReadAt implements io.ReaderAt with a ranged GET, retrying transient failures with backoff.
func (s *HTTPSource) ReadAt(p []byte, off int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	delay := s.o.Backoff
	var err error
	for attempt := 0; ; attempt++ {
		var retry bool
		var n int
		n, retry, err = s.readOnce(p, off)
		if err == nil {
			return n, nil
		}
		if !retry || attempt >= s.o.Retries || s.ctx.Err() != nil {
			break
		}
		select {
		case <-s.ctx.Done():
			return 0, s.ctx.Err()
		case <-time.After(delay):
		}
		delay *= 2
	}
	if cerr := s.ctx.Err(); cerr != nil {
		return 0, cerr
	}
	return 0, err
}

func (s *HTTPSource) readOnce(p []byte, off int64) (n int, retry bool, err error) {
	ctx, cancel := context.WithTimeout(s.ctx, s.o.RequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return 0, false, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+int64(len(p))-1))
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := s.o.Client.Do(req) // #nosec G704 -- URL comes from server configuration, never from a request
	if err != nil {
		return 0, s.ctx.Err() == nil, fmt.Errorf("map source unreachable: %w", unwrapURLErr(err))
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusPartialContent:
	case resp.StatusCode == http.StatusOK && off == 0:
		// A server that ignores Range sends the whole file: we read just the prefix we asked for.
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestTimeout:
		return 0, true, statusError(resp.StatusCode)
	default:
		return 0, false, statusError(resp.StatusCode)
	}
	n, err = io.ReadFull(resp.Body, p)
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			// Short body: either the file ends before the range (permanent) or the connection dropped.
			return n, resp.StatusCode == http.StatusPartialContent, fmt.Errorf("map source sent a short answer: %w", io.ErrUnexpectedEOF)
		}
		return n, true, fmt.Errorf("map source read failed: %w", err)
	}
	return n, false, nil
}

// unwrapURLErr drops the request URL from net/http errors so messages stay short.
func unwrapURLErr(err error) error {
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) {
		if inner := ue.Unwrap(); inner != nil {
			return inner
		}
	}
	return err
}
