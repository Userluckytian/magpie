package sidecarhost

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

var (
	ErrPortConflict = errors.New("sidecar: port conflict")
	ErrExternalRun  = errors.New("sidecar: plugin already running under another host")
)

func pidSelf() int { return os.Getpid() }

type lineQueue struct {
	mu    sync.Mutex
	items []readyLine
	sig   chan struct{}
}

func newLineQueue() *lineQueue { return &lineQueue{sig: make(chan struct{}, 1)} }

func (q *lineQueue) push(l readyLine) {
	q.mu.Lock()
	q.items = append(q.items, l)
	q.mu.Unlock()
	select {
	case q.sig <- struct{}{}:
	default:
	}
}

func (q *lineQueue) drain() []readyLine {
	q.mu.Lock()
	out := q.items
	q.items = nil
	q.mu.Unlock()
	return out
}

type readyLine struct {
	State   string `json:"state"`
	Port    int    `json:"port"`
	Auth    string `json:"auth"`
	ID      string `json:"id"`
	Hint    string `json:"hint"`
	Error   string `json:"error"`
	Version string `json:"version"`
}

type instance struct {
	id            string
	m             Manifest
	enabledByUser bool
	forceKind     string

	state        string
	port         int
	baseURL      string
	token        string
	pid          int
	tr           *proc.Tree
	errCode      string
	detail       string
	startedAt    time.Time
	restartCount int
	gen          uint64
	wantRun      bool
	cancel       context.CancelFunc
	cycleDone    chan struct{}
}

type Manager struct {
	deps       Deps
	cfgPath    string
	saveConfig func(path string, cfg Config) error

	cfgMu sync.Mutex // guards sidecar.json read-modify-write, never held with m.mu

	mu         sync.Mutex
	dir        string
	items      map[string]*instance
	settings   map[string]PluginSetting
	closed     bool
	scanCancel context.CancelFunc
	scanDone   chan struct{}
	opMu       sync.Mutex // serializes Start / Stop / SetDir / Close control calls

	notifyMu sync.Mutex
}

func NewManager(deps Deps) (*Manager, error) {
	if strings.TrimSpace(deps.ConfigPath) == "" {
		return nil, errors.New("sidecar: ConfigPath is required")
	}
	cfg, err := LoadConfig(deps.ConfigPath)
	if err != nil {
		return nil, err // unknown config: never overwrite it with defaults
	}
	if deps.ReadyTimeout <= 0 {
		deps.ReadyTimeout = 15 * time.Second
	}
	if deps.BackoffBase <= 0 {
		deps.BackoffBase = time.Second
	}
	if deps.BackoffMax <= 0 {
		deps.BackoffMax = 60 * time.Second
	}
	if deps.BackoffMax < deps.BackoffBase {
		deps.BackoffMax = deps.BackoffBase
	}
	if deps.MinStable <= 0 {
		deps.MinStable = 30 * time.Second
	}
	if deps.FindExternal == nil {
		deps.FindExternal = findExternal
	}

	scFn := deps.SaveConfig
	if scFn == nil {
		scFn = SaveConfig
	}
	m := &Manager{
		deps: deps, cfgPath: deps.ConfigPath, saveConfig: scFn, dir: filepath.Clean(cfg.PluginsDir),
		items: map[string]*instance{}, settings: cfg.Plugins,
	}
	if cfg.PluginsDir == "" {
		m.dir = ""
	}
	for id, mft := range scanDirManifests(m.dir) {
		st := cfg.Plugins[id]
		m.items[id] = &instance{
			id: id, m: mft, state: StateStopped,
			enabledByUser: st.EnabledByUser, forceKind: st.ForceKind,
		}
	}
	if deps.ScanInterval > 0 {
		var ctx context.Context
		ctx, m.scanCancel = context.WithCancel(context.Background())
		m.scanDone = make(chan struct{})
		go m.scanLoop(ctx, deps.ScanInterval)
	}
	return m, nil
}

func (m *Manager) scanLoop(ctx context.Context, interval time.Duration) {
	defer close(m.scanDone)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.Rescan()
		}
	}
}

func (m *Manager) notify() {
	if m.deps.OnChange == nil {
		return
	}
	m.notifyMu.Lock()
	defer m.notifyMu.Unlock()
	m.deps.OnChange()
}

func scanDirManifests(dir string) map[string]Manifest {
	out := map[string]Manifest{}
	if dir == "" {
		return out
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		if st, err := os.Stat(filepath.Join(sub, "provider.json")); err != nil || st.IsDir() {
			continue
		}
		mf, err := LoadManifest(sub)
		if err != nil {
			continue // invalid manifests are skipped (not runnable)
		}
		out[mf.ID] = mf
	}
	return out
}

func (m *Manager) PluginsDir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dir
}

func (m *Manager) SetDir(ctx context.Context, dir string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	clean := ""
	if strings.TrimSpace(dir) != "" {
		if !filepath.IsAbs(dir) {
			return errors.New("sidecar plugins dir must be an absolute path")
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return err
		}
		st, err := os.Stat(abs)
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return errors.New("sidecar plugins dir is not a directory")
		}
		clean = filepath.Clean(abs)
	}

	m.cfgMu.Lock()
	fresh, err := LoadConfig(m.cfgPath)
	if err != nil {
		m.cfgMu.Unlock()
		return err
	}
	fresh.PluginsDir = clean
	if err := m.saveConfig(m.cfgPath, fresh); err != nil {
		m.cfgMu.Unlock()
		return err
	}
	m.cfgMu.Unlock()

	m.mu.Lock()
	changed := m.dir != clean
	m.mu.Unlock()

	if !changed {
		// saving the same directory refreshes manifests only; never stops running sidecars
		m.Rescan()
		m.notify()
		return nil
	}

	// real directory change: stop old instances before swapping m.dir so a
	// concurrent Rescan never pairs the new directory with old instances
	m.stopAllRunning(ctx)
	loaded := scanDirManifests(clean)
	m.mu.Lock()
	m.dir = clean
	m.items = map[string]*instance{}
	for id, mf := range loaded {
		st := m.settings[id]
		m.items[id] = &instance{id: id, m: mf, state: StateStopped, enabledByUser: st.EnabledByUser, forceKind: st.ForceKind}
	}
	m.mu.Unlock()
	m.notify()
	return nil
}

// Rescan re-reads provider.json manifests from PluginsDir without ever
// starting a process.
func (m *Manager) Rescan() {
	m.mu.Lock()
	dir := m.dir
	m.mu.Unlock()
	loaded := scanDirManifests(dir)

	m.mu.Lock()
	if m.dir != dir || m.closed {
		m.mu.Unlock()
		return
	}
	for id, mf := range loaded {
		if it, ok := m.items[id]; ok {
			it.m = mf
		} else {
			st := m.settings[id]
			m.items[id] = &instance{id: id, m: mf, state: StateStopped, enabledByUser: st.EnabledByUser, forceKind: st.ForceKind}
		}
	}
	for id, it := range m.items {
		if _, ok := loaded[id]; !ok && it.state != StateRunning && it.state != StateStarting && it.state != StateNeedConfig {
			delete(m.items, id)
		}
	}
	m.mu.Unlock()
	m.notify()
}

func (m *Manager) List() []Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Snapshot, 0, len(m.items))
	for _, it := range m.items {
		out = append(out, m.snapshotLocked(it))
	}
	slices.SortFunc(out, func(a, b Snapshot) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (m *Manager) Get(id string) (Snapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[id]
	if !ok {
		return Snapshot{}, false
	}
	return m.snapshotLocked(it), true
}

func (m *Manager) snapshotLocked(it *instance) Snapshot {
	purl := ""
	runningBase := ""
	if it.state == StateRunning {
		runningBase = it.baseURL
		purl = it.m.PanelBaseURL(it.baseURL)
	}
	startedAt := ""
	if !it.startedAt.IsZero() {
		startedAt = it.startedAt.Format(time.RFC3339)
	}
	return Snapshot{
		ID: it.id, Name: it.m.Name, Version: it.m.Version, State: it.state,
		Port: it.port, BaseURL: runningBase, PanelURL: purl,
		ErrorCode: it.errCode, Detail: it.detail, PID: it.pid,
		EnabledByUser: it.enabledByUser, ForceKind: it.forceKind,
		ExposeAll: it.m.ExposeAll, ExposedModels: slices.Clone(it.m.ExposedModels),
		StartedAt: startedAt, RestartCount: it.restartCount,
	}
}

func (m *Manager) ManifestFor(id string) (Manifest, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[id]
	if !ok {
		return Manifest{}, false
	}
	c := it.m
	c.ExposedModels = slices.Clone(it.m.ExposedModels)
	p := make(map[string]any, len(it.m.Private))
	for k, v := range it.m.Private {
		p[k] = v
	}
	c.Private = p
	return c, true
}

// BridgeToken returns the live PLUGIN_AUTH_TOKEN for server-internal bridge
// HTTP requests only. Never expose it in API responses or logs.
func (m *Manager) BridgeToken(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[id]
	if !ok || it.state != StateRunning {
		return ""
	}
	return it.token
}

func (m *Manager) persistSetting(id string, enabled bool, forceKind string) error {
	var st PluginSetting
	err := func() error {
		m.cfgMu.Lock()
		defer m.cfgMu.Unlock()
		cfg, err := LoadConfig(m.cfgPath)
		if err != nil {
			return err
		}
		st = cfg.Plugins[id]
		st.EnabledByUser = enabled
		if forceKind != "" {
			st.ForceKind = forceKind
		}
		if cfg.Plugins == nil {
			cfg.Plugins = map[string]PluginSetting{}
		}
		cfg.Plugins[id] = st
		return m.saveConfig(m.cfgPath, cfg)
	}()
	if err != nil {
		return err // cfgMu is released by the inner closure's defer before returning
	}

	// m.mu is acquired only after cfgMu has been released (never nested)
	m.mu.Lock()
	m.settings[id] = st
	if it, ok := m.items[id]; ok {
		it.enabledByUser = enabled
		if st.ForceKind != "" {
			it.forceKind = st.ForceKind
		}
	}
	m.mu.Unlock()
	return nil
}

func (m *Manager) Start(ctx context.Context, id string) (Snapshot, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return Snapshot{}, errors.New("sidecar manager is closed")
	}
	it, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return Snapshot{}, fmt.Errorf("unknown sidecar plugin %q", id)
	}
	if it.wantRun && it.cycleDone != nil {
		// active cycle already running or starting: idempotent
		snap := m.snapshotLocked(it)
		m.mu.Unlock()
		return snap, nil
	}
	// snapshot manifest/settings under m.mu for all lock-free prechecks
	man := it.m
	forceKind := it.forceKind
	// wait for any stale previous cycle to finish before replacing
	oldDone := it.cycleDone
	oldCancel := it.cancel
	oldTr := it.tr
	m.mu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
	if oldTr != nil {
		oldTr.Kill()
	}
	if oldDone != nil {
		select {
		case <-oldDone:
		case <-time.After(8 * time.Second):
		}
	}

	// port conflict precheck (never spawns, never kills anything external)
	for _, p := range PrivatePorts(man) {
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			m.setIdleConflict(it, "port_conflict", fmt.Sprintf("port %d is already in use", p))
			snap, _ := m.Get(id)
			return snap, fmt.Errorf("%w: port %d is already in use", ErrPortConflict, p)
		}
		_ = ln.Close()
	}

	if pid, found := m.deps.FindExternal(man); found && pid > 0 {
		m.setIdleConflict(it, "external_running", fmt.Sprintf("already running under another host (pid %d)", pid))
		snap, _ := m.Get(id)
		return snap, fmt.Errorf("%w: pid %d", ErrExternalRun, pid)
	}

	// persist EnabledByUser before launching so crash restarts see intent
	if err := m.persistSetting(id, true, forceKind); err != nil {
		snap, _ := m.Get(id)
		return snap, err
	}

	cycleCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.mu.Lock()
	it.gen++
	gen := it.gen
	it.wantRun = true
	it.enabledByUser = true
	it.state = StateStarting
	it.port = 0
	it.baseURL = ""
	it.token = ""
	it.pid = 0
	it.tr = nil
	it.errCode = ""
	it.detail = ""
	it.startedAt = time.Time{}
	it.restartCount = 0
	it.cancel = cancel
	it.cycleDone = done
	m.mu.Unlock()
	m.notify()

	go m.supervise(cycleCtx, it, gen, done)
	snap, _ := m.Get(id)
	return snap, nil
}

// AutoStart starts every sidecar whose saved enabledByUser is true. It is
// called by the desktop app once after launch; NewManager and SetDir still
// never spawn on their own. A plugin held by another host keeps its visible
// conflict detail (already running under another host (pid N)) and retains
// enabledByUser so the next launch tries again.
func (m *Manager) AutoStart(ctx context.Context) []error {
	var errs []error
	for _, s := range m.List() {
		if !s.EnabledByUser {
			continue
		}
		if _, err := m.Start(ctx, s.ID); err != nil {
			if errors.Is(err, ErrPortConflict) || errors.Is(err, ErrExternalRun) {
				if perr := m.persistSetting(s.ID, true, ""); perr != nil {
					errs = append(errs, fmt.Errorf("sidecar %s: keep enabled: %w", s.ID, perr))
				}
			}
			errs = append(errs, fmt.Errorf("sidecar %s: %w", s.ID, err))
		}
	}
	return errs
}

func (m *Manager) setIdleConflict(it *instance, code, detail string) {
	m.mu.Lock()
	it.wantRun = false
	it.state = StateConflict
	it.errCode = code
	it.detail = detail
	it.port = 0
	it.baseURL = ""
	it.token = ""
	it.pid = 0
	fk := it.forceKind
	m.mu.Unlock()
	_ = m.persistSetting(it.id, false, fk)
	m.notify()
}

func (m *Manager) Stop(ctx context.Context, id string) (Snapshot, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.stopOne(ctx, id, true)
}

// stopOne stops one sidecar. persist is the user's Stop: it clears the saved
// enabledByUser. Close passes false so an app exit or version handover keeps
// the intent to auto-start next launch.
func (m *Manager) stopOne(ctx context.Context, id string, persist bool) (Snapshot, error) {
	if persist {
		if err := m.persistSetting(id, false, ""); err != nil {
			// persist failed: still stop running process for safety, but surface error
		}
	}

	m.mu.Lock()
	it, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return Snapshot{}, fmt.Errorf("unknown sidecar plugin %q", id)
	}
	it.wantRun = false
	if persist {
		it.enabledByUser = false
	}
	cancel := it.cancel
	done := it.cycleDone
	tr := it.tr
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if tr != nil {
		tr.Kill()
	}
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
		case <-time.After(8 * time.Second):
		}
	}

	m.mu.Lock()
	// only finalize if no new cycle replaced it meanwhile (opMu already prevents that)
	it.state = StateStopped
	it.port = 0
	it.baseURL = ""
	it.token = ""
	it.pid = 0
	it.tr = nil
	it.cancel = nil
	it.errCode = ""
	it.detail = ""
	snap := m.snapshotLocked(it)
	m.mu.Unlock()
	m.notify()
	return snap, nil
}

func (m *Manager) stopAllRunning(ctx context.Context) {
	m.mu.Lock()
	ids := []string{}
	for id, it := range m.items {
		if it.cycleDone != nil {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	for _, id := range ids {
		_, _ = m.stopOne(ctx, id, true)
	}
}

func (m *Manager) Close(ctx context.Context) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	scanCancel := m.scanCancel
	scanDone := m.scanDone
	m.mu.Unlock()

	if scanCancel != nil {
		scanCancel()
	}
	if scanDone != nil {
		select {
		case <-scanDone:
		case <-time.After(2 * time.Second):
		}
	}

	m.mu.Lock()
	ids := []string{}
	for id, it := range m.items {
		if it.cycleDone != nil {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	for _, id := range ids {
		// an app exit (or the old process of a version handover) stops the
		// processes but keeps enabledByUser, so the next launch auto-starts them
		_, _ = m.stopOne(ctx, id, false)
	}
	return nil
}

// ConfigEditable reports whether private config for id can be saved in place
// (false for Program Files or readOnlyRoots directories and unknown ids).
func (m *Manager) ConfigEditable(id string) bool {
	m.mu.Lock()
	it, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return false
	}
	dir := it.m.Dir
	m.mu.Unlock()
	return PrivateConfigEditable(dir, m.deps.ReadOnlyRoots)
}

func (m *Manager) SavePrivateConfig(id string, private map[string]any) error {
	m.mu.Lock()
	it, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("unknown sidecar plugin %q", id)
	}
	dir := it.m.Dir
	m.mu.Unlock()

	if err := SavePrivateConfig(dir, private, m.deps.ReadOnlyRoots); err != nil {
		return err
	}
	mf, err := LoadManifest(dir)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if it, ok := m.items[id]; ok {
		it.m = mf
	}
	m.mu.Unlock()
	m.notify()
	return nil
}

// RawConfig returns the plugin's provider.json text (BOM stripped) and its
// absolute path for the Edit dialog. Callers must only expose it after an
// explicit user click, as it contains provider_private_configs.
func (m *Manager) RawConfig(id string) (string, string, error) {
	m.mu.Lock()
	it, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return "", "", fmt.Errorf("unknown sidecar plugin %q", id)
	}
	dir := it.m.Dir
	m.mu.Unlock()
	target := filepath.Join(dir, "provider.json")
	b, err := os.ReadFile(target)
	if err != nil {
		return "", target, fmt.Errorf("read provider.json: %w", err)
	}
	b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	return string(b), target, nil
}

// SaveConfigJSON writes a full edited provider.json (opencode2api-style Edit)
// after validating it, then refreshes the in-memory manifest.
// Delete stops the plugin (if running) and removes its whole directory. It
// refuses Program Files and readOnlyRoots like every other write path.
func (m *Manager) Delete(ctx context.Context, id string) error {
	m.opMu.Lock()
	defer m.opMu.Unlock()

	m.mu.Lock()
	it, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("unknown sidecar plugin %q", id)
	}
	dir := it.m.Dir
	m.mu.Unlock()
	if !PrivateConfigEditable(dir, m.deps.ReadOnlyRoots) {
		return ErrReadOnlyDir
	}
	if _, err := m.stopOne(ctx, id, true); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("delete plugin directory: %w", err)
	}
	if err := m.removeSetting(id); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.items, id)
	delete(m.settings, id)
	m.mu.Unlock()
	m.notify()
	return nil
}

func (m *Manager) removeSetting(id string) error {
	m.cfgMu.Lock()
	defer m.cfgMu.Unlock()
	fresh, err := LoadConfig(m.cfgPath)
	if err != nil {
		return err
	}
	delete(fresh.Plugins, id)
	if fresh.Plugins == nil {
		fresh.Plugins = map[string]PluginSetting{}
	}
	return m.saveConfig(m.cfgPath, fresh)
}

func (m *Manager) SaveConfigJSON(id, content string) error {
	m.mu.Lock()
	it, ok := m.items[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("unknown sidecar plugin %q", id)
	}
	dir := it.m.Dir
	m.mu.Unlock()

	if err := SaveConfigJSON(dir, content, m.deps.ReadOnlyRoots); err != nil {
		return err
	}
	mf, err := LoadManifest(dir)
	if err != nil {
		return err
	}
	m.mu.Lock()
	if cur, ok := m.items[id]; ok {
		cur.m = mf
	}
	m.mu.Unlock()
	m.notify()
	return nil
}

func (m *Manager) wantRunCurrent(it *instance, gen uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.items[it.id] == it && it.gen == gen && it.wantRun && !m.closed
}

type childResult struct {
	kind    string // running-return reason: stopped, exited, fatal, timeout, startfail
	detail  string
	uptime  time.Duration
	readyOK bool
}

func (m *Manager) supervise(ctx context.Context, it *instance, gen uint64, done chan struct{}) {
	defer close(done)
	backoff := m.deps.BackoffBase

	for ctx.Err() == nil && m.wantRunCurrent(it, gen) {
		m.mu.Lock()
		man := it.m
		m.mu.Unlock()

		res := m.runChildOnce(ctx, it, gen, man)
		if ctx.Err() != nil || !m.wantRunCurrent(it, gen) || res.kind == "stopped" {
			m.mu.Lock()
			if m.items[it.id] == it && it.gen == gen {
				it.state = StateStopped
				it.port = 0
				it.baseURL = ""
				it.token = ""
				it.pid = 0
				it.tr = nil
				it.cancel = nil
				it.errCode = ""
				it.detail = ""
				it.startedAt = time.Time{}
			}
			m.mu.Unlock()
			m.notify()
			return
		}

		m.mu.Lock()
		if m.items[it.id] == it && it.gen == gen {
			it.state = StateError
			it.errCode = res.kind
			it.detail = res.detail
			it.port = 0
			it.baseURL = ""
			it.token = ""
			it.pid = 0
			it.tr = nil
			it.startedAt = time.Time{}
			if res.kind != "startfail" {
				it.restartCount++
			}
		}
		m.mu.Unlock()
		m.notify()

		d := backoff
		if res.uptime >= m.deps.MinStable {
			backoff = m.deps.BackoffBase
			d = m.deps.BackoffBase
		} else {
			backoff *= 2
			if backoff > m.deps.BackoffMax {
				backoff = m.deps.BackoffMax
			}
		}
		timer := time.NewTimer(d)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}

type ringTail struct {
	mu  sync.Mutex
	buf []byte
}

func (r *ringTail) add(p []byte) {
	r.mu.Lock()
	r.buf = append(r.buf, p...)
	if len(r.buf) > 65536 {
		r.buf = append([]byte(nil), r.buf[len(r.buf)-65536:]...)
	}
	r.mu.Unlock()
}

func (r *ringTail) str() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return string(r.buf)
}

func (m *Manager) runChildOnce(ctx context.Context, it *instance, gen uint64, man Manifest) childResult {
	started := time.Now()
	token, err := newToken()
	if err != nil {
		return childResult{kind: "startfail", detail: err.Error()}
	}
	entry := man.EntryPath()
	cmd := proc.Command(entry, "--provider-serve", "--port", "0")
	cmd.Dir = man.Dir
	cmd.Env = mergeEnv(os.Environ(), map[string]string{
		"PROVIDER_DIR":      man.Dir,
		"PROVIDER_CONFIG":   filepath.Join(man.Dir, "provider.json"),
		"PLUGIN_AUTH_TOKEN": token,
	})

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return childResult{kind: "startfail", detail: err.Error(), uptime: time.Since(started)}
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdout.Close()
		return childResult{kind: "startfail", detail: err.Error(), uptime: time.Since(started)}
	}

	tr, err := proc.StartTree(cmd)
	if err != nil {
		_ = stdout.Close()
		_ = stderr.Close()
		return childResult{kind: "startfail", detail: cleanDetail(err.Error(), token), uptime: time.Since(started)}
	}

	m.mu.Lock()
	if it.gen != gen || !it.wantRun || m.closed {
		m.mu.Unlock()
		tr.Kill()
		go func() { _ = tr.Wait() }()
		return childResult{kind: "stopped", uptime: time.Since(started)}
	}
	it.tr = tr
	it.pid = cmd.Process.Pid
	m.mu.Unlock()

	q := newLineQueue()
	outDone := make(chan struct{})
	go func() {
		defer close(outDone)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 4096), 1024*1024)
		for sc.Scan() {
			line := bytesTrimSpace(sc.Bytes())
			if len(line) == 0 || line[0] != '{' {
				continue
			}
			var rl readyLine
			if err := json.Unmarshal(line, &rl); err != nil {
				continue
			}
			if rl.State != "ready" && rl.State != "need_config" && rl.State != "fatal" {
				continue
			}
			q.push(rl)
		}
	}()

	tail := &ringTail{}
	go func() {
		buf := make([]byte, 16384)
		for {
			n, err := stderr.Read(buf)
			if n > 0 {
				tail.add(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()

	waitCh := make(chan error, 1)
	go func() { waitCh <- tr.Wait() }()
	waited := false
	reap := func(maxWait time.Duration) {
		if waited {
			return
		}
		if maxWait <= 0 {
			select {
			case <-waitCh:
				waited = true
			default:
			}
			return
		}
		timer := time.NewTimer(maxWait)
		defer timer.Stop()
		select {
		case <-waitCh:
			waited = true
		case <-timer.C:
		}
	}
	waitOutDone := func(maxWait time.Duration) {
		timer := time.NewTimer(maxWait)
		defer timer.Stop()
		select {
		case <-outDone:
		case <-timer.C:
		}
	}

	timer := time.NewTimer(m.deps.ReadyTimeout)
	var timerC <-chan time.Time
	// armed only until first ready or need_config arrives
	timerC = timer.C
	defer func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}()

	sanitize := func(s string) string { return cleanDetail(s, token) }

	for {
		select {
		case <-ctx.Done():
			tr.Kill()
			reap(8 * time.Second)
			waitOutDone(2 * time.Second)
			return childResult{kind: "stopped", detail: "stopped", uptime: time.Since(started)}

		case <-q.sig:
			lines := q.drain()
			for _, l := range lines {
				switch l.State {
				case "ready":
					if l.Auth != token || (l.ID != "" && l.ID != man.ID) || l.Port < 1 || l.Port > 65535 {
						continue // invalid ready ignored
					}
					m.mu.Lock()
					if it.gen == gen && it.wantRun && !m.closed {
						it.state = StateRunning
						it.port = l.Port
						it.baseURL = "http://127.0.0.1:" + strconv.Itoa(l.Port)
						it.token = token
						it.errCode = ""
						it.detail = ""
						it.startedAt = time.Now()
					}
					m.mu.Unlock()
					if timerC != nil {
						timer.Stop()
						timerC = nil
					}
					m.notify()

				case "need_config":
					m.mu.Lock()
					if it.gen == gen && it.wantRun && !m.closed {
						if it.state != StateRunning {
							it.state = StateNeedConfig
						}
						it.errCode = "need_config"
						it.detail = cleanDetail(l.Hint, token)
						if it.detail == "" {
							it.detail = "plugin needs configuration"
						}
					}
					m.mu.Unlock()
					if timerC != nil {
						timer.Stop()
						timerC = nil // stay alive waiting for config indefinitely
					}
					m.notify()

				case "fatal":
					m.mu.Lock()
					if it.gen == gen {
						it.state = StateError
						it.errCode = "fatal"
						it.detail = sanitize(l.Error)
					}
					m.mu.Unlock()
					m.notify()
					tr.Kill()
					reap(8 * time.Second)
					waitOutDone(2 * time.Second)
					return childResult{kind: "fatal", detail: sanitize(l.Error), uptime: time.Since(started)}
				}
			}

		case <-timerC:
			tr.Kill()
			reap(8 * time.Second)
			waitOutDone(2 * time.Second)
			det := fmt.Sprintf("ready timeout after %s (stderr: %s)", m.deps.ReadyTimeout, sanitize(lastTail(tail.str(), 300)))
			return childResult{kind: "timeout", detail: det, uptime: time.Since(started)}

		case werr := <-waitCh:
			_ = werr
			waited = true
			waitOutDone(2 * time.Second)
			// process state handled by supervise error state below (unless ctx stopped)
			m.mu.Lock()
			detail := fmt.Sprintf("process exited (stderr: %s)", sanitize(lastTail(tail.str(), 300)))
			if ctx.Err() != nil {
				detail = "stopped"
			}
			m.mu.Unlock()
			if ctx.Err() != nil {
				return childResult{kind: "stopped", detail: detail, uptime: time.Since(started)}
			}
			return childResult{kind: "exited", detail: detail, uptime: time.Since(started)}
		}
	}
}

func bytesTrimSpace(b []byte) []byte { return []byte(strings.TrimSpace(string(b))) }

func cleanDetail(s, token string) string {
	if token != "" {
		s = strings.ReplaceAll(s, token, "***")
	}
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > 500 {
		r = r[:500]
	}
	return string(r)
}

func lastTail(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > max {
		r = r[len(r)-max:]
	}
	return string(r)
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
