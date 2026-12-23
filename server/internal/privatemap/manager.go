package privatemap

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/JungeJ/hearth/server/internal/pmtiles"
)

// Job states.
const (
	StateIdle    = "idle"
	StateRunning = "running"
	StateFailed  = "failed"
	StateDone    = "done"
)

// File names inside $DATA_DIR/maps.
const (
	MapFile   = "private.pmtiles"
	InfoFile  = "private.json"
	FontsDir  = "fonts"
	stageFile = "private-new.pmtiles"
	stageFont = "fonts.new"
	oldFont   = "fonts.old"
)

var (
	// ErrBusy means a download is already running.
	ErrBusy = errors.New("a map download is already running")
	// ErrInsufficientStorage means the data disk lacks room for the chosen areas.
	ErrInsufficientStorage = errors.New("not enough free disk space for these areas")
	errDiskLow             = errors.New("The disk is almost full, so the download was stopped")
)

const (
	// A start needs 2x the estimated size (new file next to the old one) plus this headroom.
	startHeadroom = int64(1) << 30
	// A running download aborts when the disk has less than this left.
	abortFree = int64(512) << 20
)

// Job is the state of the (single) download job.
type Job struct {
	State      string
	Areas      []string
	DoneBytes  int64
	TotalBytes int64
	StartedAt  *time.Time
	Error      string // human-readable, never contains paths
}

// Info describes the map currently on disk (private.json).
type Info struct {
	Areas     []string  `json:"areas"`
	Build     string    `json:"build"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ExtractFunc is the tile extraction step (replaceable in tests).
type ExtractFunc func(ctx context.Context, srcURL string, bboxes [][4]float64, maxZoom int, out string, progress func(done, total int64)) error

// Config configures a Manager.
type Config struct {
	DataDir  string
	BuildURL string // default DefaultBuildURL; ending in .pmtiles it is used as-is
	FontsURL string // default DefaultFontsURL
	Client   *http.Client
	Log      *slog.Logger
	Now      func() time.Time
	Extract  ExtractFunc // default Extract
	// DiskFree reports the free bytes of the filesystem holding dir (default: statfs).
	DiskFree func(dir string) (uint64, error)
}

// Manager runs one map download at a time.
type Manager struct {
	cfg  Config
	dir  string
	base context.Context
	stop context.CancelFunc

	mu     sync.Mutex
	job    Job
	cancel context.CancelFunc
	done   chan struct{}

	lastCheck time.Time
	lowDisk   bool
}

// NewManager prepares $DATA_DIR/maps and removes leftovers of a job that died with the server.
func NewManager(cfg Config) *Manager {
	if cfg.BuildURL == "" {
		cfg.BuildURL = DefaultBuildURL
	}
	if cfg.FontsURL == "" {
		cfg.FontsURL = DefaultFontsURL
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{}
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Extract == nil {
		cfg.Extract = Extract
	}
	if cfg.DiskFree == nil {
		cfg.DiskFree = diskFree
	}
	m := &Manager{cfg: cfg, dir: filepath.Join(cfg.DataDir, "maps"), job: Job{State: StateIdle, Areas: []string{}}}
	m.base, m.stop = context.WithCancel(context.Background())
	m.cleanLeftovers()
	return m
}

// cleanLeftovers deletes partial files from a download that was running when the server stopped.
func (m *Manager) cleanLeftovers() {
	root, err := os.OpenRoot(m.dir)
	if err != nil {
		return
	}
	defer root.Close()
	if ents, err := fs.ReadDir(root.FS(), "."); err == nil {
		for _, e := range ents {
			n := e.Name()
			if strings.HasSuffix(n, ".part") || n == stageFile ||
				(strings.HasPrefix(n, pmtiles.ScratchPrefix) && strings.HasSuffix(n, pmtiles.ScratchSuffix)) {
				_ = root.Remove(n)
			}
		}
	}
	_ = root.RemoveAll(stageFont)
	// A crash between the two renames of a font swap leaves the old set behind.
	if _, err := root.Stat(FontsDir); err != nil {
		if _, oerr := root.Stat(oldFont); oerr == nil {
			_ = root.Rename(oldFont, FontsDir)
		}
	}
	_ = root.RemoveAll(oldFont)
}

// Status returns a copy of the current job state.
func (m *Manager) Status() Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.job
	j.Areas = append([]string{}, j.Areas...)
	return j
}

// Current returns what private.json says about the map on disk.
func (m *Manager) Current() (Info, bool) {
	root, err := os.OpenRoot(m.dir)
	if err != nil {
		return Info{}, false
	}
	defer root.Close()
	b, err := root.ReadFile(InfoFile)
	if err != nil {
		return Info{}, false
	}
	var in Info
	if json.Unmarshal(b, &in) != nil {
		return Info{}, false
	}
	if in.Areas == nil {
		in.Areas = []string{}
	}
	return in, true
}

// Size returns the byte size of the map file, 0 when absent.
func (m *Manager) Size() int64 {
	root, err := os.OpenRoot(m.dir)
	if err != nil {
		return 0
	}
	defer root.Close()
	fi, err := root.Stat(MapFile)
	if err != nil || !fi.Mode().IsRegular() {
		return 0
	}
	return fi.Size()
}

// Start begins a download of the given area ids. It returns ErrBusy while one is running, or
// ErrNoAreas / ErrUnknownArea for a bad request.
func (m *Manager) Start(ids []string) error {
	areas, err := Resolve(ids)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job.State == StateRunning {
		return ErrBusy
	}
	if err := os.MkdirAll(m.dir, 0o750); err != nil {
		return errors.New("cannot prepare the maps folder")
	}
	var est int64
	for _, a := range areas {
		est += a.EstBytes
	}
	if free, err := m.cfg.DiskFree(m.dir); err == nil && int64(min(free, 1<<62)) < est*2+startHeadroom { // #nosec G115 -- clamped
		return ErrInsufficientStorage
	}
	ctx, cancel := context.WithCancel(m.base)
	started := m.cfg.Now().UTC()
	m.lowDisk, m.lastCheck = false, time.Time{}
	m.job = Job{State: StateRunning, Areas: IDs(areas), StartedAt: &started}
	m.cancel, m.done = cancel, make(chan struct{})
	go m.run(ctx, areas, m.done)
	return nil
}

// Cancel stops a running job and waits (briefly) for it to wind down. It reports whether a job ran.
func (m *Manager) Cancel() bool {
	m.mu.Lock()
	cancel, done := m.cancel, m.done
	running := m.job.State == StateRunning
	m.mu.Unlock()
	if !running {
		return false
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
	return true
}

// Close cancels any running job and waits for it; the manager is unusable afterwards.
func (m *Manager) Close() {
	m.stop()
	m.mu.Lock()
	done := m.done
	m.mu.Unlock()
	if done != nil {
		<-done
	}
}

// Delete removes the map, its glyphs and its record. ErrBusy while a download runs.
func (m *Manager) Delete() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job.State == StateRunning {
		return ErrBusy
	}
	root, err := os.OpenRoot(m.dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			m.job = Job{State: StateIdle, Areas: []string{}}
			return nil
		}
		return errors.New("cannot open the maps folder")
	}
	defer root.Close()
	for _, n := range []string{MapFile, InfoFile} {
		if err := root.Remove(n); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return errors.New("cannot remove the map file")
		}
	}
	if err := root.RemoveAll(FontsDir); err != nil {
		return errors.New("cannot remove the map fonts")
	}
	m.job = Job{State: StateIdle, Areas: []string{}}
	return nil
}

func (m *Manager) progress(done, total int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.job.DoneBytes, m.job.TotalBytes = done, total
	// Abort before the disk fills up (the data volume also holds the database).
	if now := time.Now(); now.Sub(m.lastCheck) >= time.Second && m.cancel != nil {
		m.lastCheck = now
		if free, err := m.cfg.DiskFree(m.dir); err == nil && int64(min(free, 1<<62)) < abortFree { // #nosec G115 -- clamped
			m.lowDisk = true
			m.cancel()
		}
	}
}

func (m *Manager) run(ctx context.Context, areas []Area, finished chan struct{}) {
	defer close(finished)
	build, err := m.download(ctx, areas)
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.lowDisk && err != nil:
		m.job.State, m.job.Error = StateFailed, errDiskLow.Error()
		m.cfg.Log.Warn("private map download stopped: disk almost full")
	case err == nil:
		m.job.State, m.job.Error = StateDone, ""
		m.job.DoneBytes = m.job.TotalBytes
		m.cfg.Log.Info("private map ready", "areas", m.job.Areas, "build", build, "bytes", m.job.TotalBytes)
	case ctx.Err() != nil:
		m.job = Job{State: StateIdle, Areas: []string{}}
		m.cfg.Log.Info("private map download cancelled")
	default:
		m.job.State, m.job.Error = StateFailed, friendly(err)
		m.cfg.Log.Warn("private map download failed", "err", err)
	}
}

func (m *Manager) download(ctx context.Context, areas []Area) (string, error) {
	srcURL, build, err := DiscoverBuild(ctx, m.cfg.Client, m.cfg.BuildURL, m.cfg.Now())
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(m.dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	stage := filepath.Join(m.dir, stageFile)
	defer func() { _ = root.Remove(stageFile) }()
	if err := m.cfg.Extract(ctx, srcURL, BBoxes(areas), MaxZoom, stage, m.progress); err != nil {
		return "", err
	}

	// Glyphs next, into a staging folder; only when both parts are complete does anything change.
	_ = root.RemoveAll(stageFont)
	defer func() { _ = root.RemoveAll(stageFont) }()
	if err := root.Mkdir(stageFont, 0o750); err != nil {
		return "", err
	}
	fr, err := root.OpenRoot(stageFont)
	if err != nil {
		return "", err
	}
	err = fetchFonts(ctx, m.cfg.Client, m.cfg.FontsURL, fr)
	_ = fr.Close()
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	// Swap in: fonts first (the old map keeps working with either set), then the tiles.
	_ = root.RemoveAll(oldFont)
	if _, err := root.Stat(FontsDir); err == nil {
		if err := root.Rename(FontsDir, oldFont); err != nil {
			return "", err
		}
	}
	if err := root.Rename(stageFont, FontsDir); err != nil {
		return "", err
	}
	_ = root.RemoveAll(oldFont)
	if err := root.Rename(stageFile, MapFile); err != nil {
		return "", err
	}
	info, err := json.Marshal(Info{Areas: IDs(areas), Build: build, UpdatedAt: m.cfg.Now().UTC()})
	if err == nil {
		if err = root.WriteFile(InfoFile+".tmp", info, 0o600); err == nil {
			err = root.Rename(InfoFile+".tmp", InfoFile)
		}
	}
	if err != nil {
		m.cfg.Log.Warn("private map: writing the record failed", "err", err)
	}
	return build, nil
}

// friendly turns an error into one line without local paths.
func friendly(err error) string {
	var pe *fs.PathError
	var ue *url.Error
	switch {
	case errors.As(err, &pe):
		return "Could not write the map: " + pe.Err.Error()
	case errors.As(err, &ue):
		return "Could not reach the map source: " + ue.Err.Error()
	}
	msg := err.Error()
	if len(msg) > 200 {
		msg = msg[:200]
	}
	if msg == "" {
		return "The download failed"
	}
	return strings.ToUpper(msg[:1]) + msg[1:]
}
