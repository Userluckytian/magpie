package sidecarhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

func makeFakePlugin(t *testing.T, root, id string, cfg map[string]any, private map[string]any) string {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(fakeSidecarBin)
	if err != nil {
		t.Fatalf("read built fake binary: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "provider.exe"), b, 0o755); err != nil {
		t.Fatal(err)
	}
	p := map[string]any{"panel": "sidecar"}
	for k, v := range private {
		p[k] = v
	}
	m := map[string]any{
		"id": id, "name": "Fake " + id, "version": "1.0.0", "api_version": 1,
		"entry": "provider.exe", "provider_private_configs": p,
	}
	mb, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, "provider.json"), mb, 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg != nil {
		cb, _ := json.Marshal(cfg)
		if err := os.WriteFile(filepath.Join(dir, "fake-config.json"), cb, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func testDeps(t *testing.T, dir string) Deps {
	t.Helper()
	return Deps{
		ConfigPath:   filepath.Join(dir, "sidecar.json"),
		ReadyTimeout: 2 * time.Second,
		BackoffBase:  60 * time.Millisecond,
		BackoffMax:   300 * time.Millisecond,
		MinStable:    10 * time.Second,
		ScanInterval: 0,
	}
}

func newTestManager(t *testing.T, deps Deps) *Manager {
	t.Helper()
	m, err := NewManager(deps)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = m.Close(ctx)
	})
	return m
}

func waitUntil(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	end := time.Now().Add(timeout)
	for time.Now().Before(end) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !cond() {
		t.Fatalf("timed out waiting for %s", what)
	}
}

func spawnCount(dir string) int {
	b, err := os.ReadFile(filepath.Join(dir, "start-count.txt"))
	if err != nil {
		return 0
	}
	n := 0
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

func portReachable(port int) bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 150*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func TestManagerDoesNotAutoStartOnNewOrSetDir(t *testing.T) {
	base := t.TempDir()
	root1 := filepath.Join(base, "root1")
	root2 := filepath.Join(base, "root2")
	p1 := makeFakePlugin(t, root1, "plug-a", nil, nil)
	p2 := makeFakePlugin(t, root2, "plug-b", nil, nil)

	deps := testDeps(t, base)
	// pre-seed config pointing to root1 with enabledByUser=true to ensure restart never auto-spawns
	if err := SaveConfig(deps.ConfigPath, Config{PluginsDir: root1, Plugins: map[string]PluginSetting{"plug-a": {EnabledByUser: true}}}); err != nil {
		t.Fatal(err)
	}
	m := newTestManager(t, deps)
	time.Sleep(250 * time.Millisecond)
	if spawnCount(p1) != 0 {
		t.Fatalf("NewManager must not auto-spawn, spawned %d times", spawnCount(p1))
	}
	if err := m.SetDir(context.Background(), root2); err != nil {
		t.Fatalf("SetDir: %v", err)
	}
	time.Sleep(250 * time.Millisecond)
	if spawnCount(p2) != 0 || spawnCount(p1) != 0 {
		t.Fatal("SetDir must scan manifests without spawning")
	}
	if len(m.List()) != 1 || m.List()[0].ID != "plug-b" {
		t.Fatalf("SetDir should rescan to new directory manifests, got %+v", m.List())
	}
}

func TestManagerAutoStartStartsOnlyEnabled(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	onDir := makeFakePlugin(t, root, "plug-on", nil, nil)
	offDir := makeFakePlugin(t, root, "plug-off", nil, nil)
	deps := testDeps(t, base)
	if err := SaveConfig(deps.ConfigPath, Config{PluginsDir: root, Plugins: map[string]PluginSetting{
		"plug-on": {EnabledByUser: true}, "plug-off": {EnabledByUser: false},
	}}); err != nil {
		t.Fatal(err)
	}
	m := newTestManager(t, deps)
	if errs := m.AutoStart(context.Background()); len(errs) != 0 {
		t.Fatalf("AutoStart: %v", errs)
	}
	waitUntil(t, 4*time.Second, "plug-on running", func() bool {
		s, _ := m.Get("plug-on")
		return s.State == StateRunning
	})
	if spawnCount(onDir) == 0 {
		t.Fatal("enabled plugin must be started by AutoStart")
	}
	if spawnCount(offDir) != 0 {
		t.Fatal("disabled plugin must not be started by AutoStart")
	}
}

func TestManagerAutoStartKeepsIntentOnExternalConflict(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	edir := makeFakePlugin(t, root, "extp", nil, nil)
	deps := testDeps(t, base)
	deps.FindExternal = func(Manifest) (int, bool) { return 47352, true }
	if err := SaveConfig(deps.ConfigPath, Config{PluginsDir: root, Plugins: map[string]PluginSetting{
		"extp": {EnabledByUser: true},
	}}); err != nil {
		t.Fatal(err)
	}
	m := newTestManager(t, deps)
	errs := m.AutoStart(context.Background())
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "pid 47352") {
		t.Fatalf("want one external conflict error with pid 47352, got %v", errs)
	}
	s, _ := m.Get("extp")
	if s.State != StateConflict || s.ErrorCode != "external_running" ||
		s.Detail != "already running under another host (pid 47352)" {
		t.Fatalf("external conflict snapshot wrong: %+v", s)
	}
	if spawnCount(edir) != 0 {
		t.Fatal("external_running must not spawn a plugin")
	}
	cfg, err := LoadConfig(deps.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Plugins["extp"].EnabledByUser {
		t.Fatal("AutoStart conflict must keep saved enabledByUser for the next launch")
	}
}

// Closing the manager (the app exiting, or the old process of a version
// handover) stops running sidecars without clearing enabledByUser: the next
// launch reads the same setting and auto-starts them. The user's own Stop
// still saves enabledByUser=false.
func TestManagerCloseKeepsEnabledSettingForNextLaunch(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	dir := makeFakePlugin(t, root, "keep-on", nil, nil)
	deps := testDeps(t, base)
	if err := SaveConfig(deps.ConfigPath, Config{PluginsDir: root, Plugins: map[string]PluginSetting{
		"keep-on": {EnabledByUser: true},
	}}); err != nil {
		t.Fatal(err)
	}
	m := newTestManager(t, deps)
	if errs := m.AutoStart(context.Background()); len(errs) != 0 {
		t.Fatalf("AutoStart: %v", errs)
	}
	waitUntil(t, 4*time.Second, "keep-on running", func() bool {
		s, _ := m.Get("keep-on")
		return s.State == StateRunning
	})
	portSnap, _ := m.Get("keep-on")
	closeCtx, closeCancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer closeCancel()
	if err := m.Close(closeCtx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	cfg, err := LoadConfig(deps.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Plugins["keep-on"].EnabledByUser {
		t.Fatal("Close must keep enabledByUser so the next launch auto-starts the sidecar")
	}
	if s, _ := m.Get("keep-on"); s.State != StateStopped || !s.EnabledByUser {
		t.Fatalf("after Close snapshot = %+v, want stopped with enabledByUser still true", s)
	}
	waitUntil(t, 3*time.Second, "port closed after Close", func() bool { return !portReachable(portSnap.Port) })

	// The next launch reads the kept setting and starts the sidecar again.
	m2 := newTestManager(t, deps)
	if errs := m2.AutoStart(context.Background()); len(errs) != 0 {
		t.Fatalf("AutoStart after Close: %v", errs)
	}
	waitUntil(t, 4*time.Second, "keep-on running after Close", func() bool {
		s, _ := m2.Get("keep-on")
		return s.State == StateRunning
	})
	if spawnCount(dir) != 2 {
		t.Fatalf("want 2 spawns across Close and restart, got %d", spawnCount(dir))
	}
	// A user Stop still clears the saved intent.
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer stopCancel()
	if _, err := m2.Stop(stopCtx, "keep-on"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	cfg, err = LoadConfig(deps.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Plugins["keep-on"].EnabledByUser {
		t.Fatal("user Stop must save enabledByUser=false")
	}
}

func TestManagerReadyTokenAuthAndIdempotentStart(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	dir := makeFakePlugin(t, root, "hermes", nil, nil)
	m := newTestManager(t, testDeps(t, base))

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := m.SetDir(ctx, root); err != nil {
		t.Fatal(err)
	}
	s, err := m.Start(ctx, "hermes")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitUntil(t, 4*time.Second, "running", func() bool { g, _ := m.Get("hermes"); return g.State == StateRunning })
	g, _ := m.Get("hermes")
	if g.Port < 1024 || g.BaseURL != "http://127.0.0.1:"+strconv.Itoa(g.Port) {
		t.Fatalf("unexpected BaseURL: %+v", g)
	}
	if g.PanelURL != g.BaseURL+"/" {
		t.Fatalf("sidecar panel URL should follow dynamic port: %+v", g)
	}
	tok := m.BridgeToken("hermes")
	if tok == "" {
		t.Fatal("BridgeToken must return live token to internal bridge")
	}

	// HTTP /v1/models requires Bearer token
	resp, err := http.Get(g.BaseURL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without token must be 401, got %d", resp.StatusCode)
	}
	req, _ := http.NewRequest("GET", g.BaseURL+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	resp2, err := (&http.Client{Transport: &http.Transport{Proxy: nil}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("with token must be 200, got %d", resp2.StatusCode)
	}

	// second Start while running is idempotent (same PID)
	s2, err := m.Start(ctx, "hermes")
	if err != nil || s2.PID != g.PID || s2.Port != g.Port {
		t.Fatalf("idempotent Start must reuse running instance: %+v err=%v", s2, err)
	}
	_ = s

	if _, err := m.Stop(ctx, "hermes"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if g2, _ := m.Get("hermes"); g2.State != StateStopped {
		t.Fatalf("after Stop state = %q, want stopped", g2.State)
	}
	waitUntil(t, 2*time.Second, "port closed after Stop", func() bool { return !portReachable(g.Port) })
	if m.BridgeToken("hermes") != "" {
		t.Fatal("token must be cleared after Stop")
	}
	if spawnCount(dir) != 1 {
		t.Fatalf("expected exactly 1 spawn before manual restart, got %d", spawnCount(dir))
	}
}

func TestManagerNoisyStderrAndNonStatusLines(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	makeFakePlugin(t, root, "noisy", map[string]any{"mode": "noisy"}, nil)
	m := newTestManager(t, testDeps(t, base))
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := m.SetDir(ctx, root); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(ctx, "noisy"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 4*time.Second, "noisy sidecar running", func() bool { g, _ := m.Get("noisy"); return g.State == StateRunning })
	g, _ := m.Get("noisy")
	time.Sleep(400 * time.Millisecond) // let trailing non-status JSON heartbeats arrive
	g2, _ := m.Get("noisy")
	if g2.State != StateRunning || g2.PID != g.PID || spawnCount(dirOf(m, "noisy")) != 1 {
		t.Fatalf("non-status JSON lines must not restart process: before=%+v after=%+v", g, g2)
	}
}

func dirOf(m *Manager, id string) string {
	mf, _ := m.ManifestFor(id)
	return mf.Dir
}

func TestManagerNeedConfigKeepsAliveThenReady(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	makeFakePlugin(t, root, "nc", map[string]any{"mode": "need_config", "needConfigMs": 400}, nil)
	m := newTestManager(t, testDeps(t, base))
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := m.SetDir(ctx, root); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(ctx, "nc"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 2*time.Second, "need_config state", func() bool { g, _ := m.Get("nc"); return g.State == StateNeedConfig })
	ncSnap, _ := m.Get("nc")
	if ncSnap.Detail == "" {
		t.Fatalf("need_config hint must be in Detail: %+v", ncSnap)
	}
	waitUntil(t, 4*time.Second, "later ready", func() bool { g, _ := m.Get("nc"); return g.State == StateRunning })
	rSnap, _ := m.Get("nc")
	if rSnap.PID != ncSnap.PID {
		t.Fatalf("need_config must keep same process alive: nc pid=%d running pid=%d", ncSnap.PID, rSnap.PID)
	}
	if got := spawnCount(dirOf(m, "nc")); got != 1 {
		t.Fatalf("need_config must not restart process, spawns=%d", got)
	}
}

func TestManagerBadAuthNotRunning(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	makeFakePlugin(t, root, "bad", map[string]any{"mode": "badauth"}, nil)
	deps := testDeps(t, base)
	deps.ReadyTimeout = 500 * time.Millisecond
	m := newTestManager(t, deps)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = m.SetDir(ctx, root)
	_, _ = m.Start(ctx, "bad")
	end := time.Now().Add(900 * time.Millisecond)
	for time.Now().Before(end) {
		if g, _ := m.Get("bad"); g.State == StateRunning {
			t.Fatalf("wrong auth echo must never enter running state")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestManagerCrashRestartAndStopStopsRestarts(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	dir := makeFakePlugin(t, root, "crashy", map[string]any{"mode": "crash", "crashAfterMs": 180}, nil)
	m := newTestManager(t, testDeps(t, base))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = m.SetDir(ctx, root)
	_, _ = m.Start(ctx, "crashy")
	waitUntil(t, 5*time.Second, "at least 2 crash respawns", func() bool { return spawnCount(dir) >= 2 })

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer stopCancel()
	if _, err := m.Stop(stopCtx, "crashy"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	c1 := spawnCount(dir)
	time.Sleep(400 * time.Millisecond)
	if c2 := spawnCount(dir); c2 != c1 {
		t.Fatalf("after Stop no respawn allowed: count went %d -> %d", c1, c2)
	}
	if g, _ := m.Get("crashy"); g.State != StateStopped {
		t.Fatalf("after crash Stop state = %s, want stopped", g.State)
	}
}

func TestManagerStopKillsGrandchildTree(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	dir := makeFakePlugin(t, root, "tree", map[string]any{"mode": "ready", "withGrandchild": true}, nil)
	m := newTestManager(t, testDeps(t, base))
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_ = m.SetDir(ctx, root)
	_, _ = m.Start(ctx, "tree")
	waitUntil(t, 4*time.Second, "running", func() bool { g, _ := m.Get("tree"); return g.State == StateRunning })
	waitUntil(t, 4*time.Second, "grandchild file", func() bool {
		_, err := os.Stat(filepath.Join(dir, "grandchild.json"))
		return err == nil
	})
	var gc struct {
		Port int `json:"port"`
		PID  int `json:"pid"`
	}
	b, _ := os.ReadFile(filepath.Join(dir, "grandchild.json"))
	if err := json.Unmarshal(b, &gc); err != nil || gc.PID <= 0 {
		t.Fatalf("bad grandchild.json: %s %v", string(b), err)
	}
	if !portReachable(gc.Port) {
		t.Fatal("grandchild listener must be reachable before Stop")
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer stopCancel()
	if _, err := m.Stop(stopCtx, "tree"); err != nil {
		t.Fatalf("Stop tree: %v", err)
	}
	waitUntil(t, 3*time.Second, "grandchild listener closed", func() bool { return !portReachable(gc.Port) })

	// PID also gone from system process table (Windows native Toolhelp via proc.List)
	pctx, pcancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer pcancel()
	ps, err := proc.List(pctx, filepath.Base(fakeSidecarBin))
	if err == nil {
		for _, p := range ps {
			if p.PID == gc.PID {
				t.Fatalf("grandchild PID %d still present in process list: %s", gc.PID, p.Args)
			}
		}
	}
}

func TestManagerConflictRefusesWithoutSpawnOrKill(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	usedPort := ln.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, e := ln.Accept()
			if e != nil {
				return
			}
			_ = c.Close()
		}
	}()

	pdir := makeFakePlugin(t, root, "fixedp", nil, map[string]any{"panel_port": usedPort})
	m := newTestManager(t, testDeps(t, base))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = m.SetDir(ctx, root)
	s, err := m.Start(ctx, "fixedp")
	if !errors.Is(err, ErrPortConflict) {
		t.Fatalf("want ErrPortConflict, got %v", err)
	}
	if s.State != StateConflict || s.ErrorCode != "port_conflict" {
		t.Fatalf("conflict snapshot wrong: %+v", s)
	}
	time.Sleep(200 * time.Millisecond)
	if spawnCount(pdir) != 0 {
		t.Fatal("port conflict must not spawn plugin")
	}
	if !portReachable(usedPort) {
		t.Fatal("external listener must remain alive (never killed by sidecarhost)")
	}

	// external process detection via injected FindExternal
	root2 := filepath.Join(base, "root2")
	edir := makeFakePlugin(t, root2, "extp", nil, nil)
	deps2 := testDeps(t, filepath.Join(base, "m2"))
	deps2.FindExternal = func(man Manifest) (int, bool) { return 54321, true }
	m2 := newTestManager(t, deps2)
	_ = m2.SetDir(ctx, root2)
	s2, err2 := m2.Start(ctx, "extp")
	if !errors.Is(err2, ErrExternalRun) || s2.ErrorCode != "external_running" {
		t.Fatalf("external running must refuse start: s=%+v err=%v", s2, err2)
	}
	if spawnCount(edir) != 0 {
		t.Fatal("external_running conflict must not spawn")
	}
}

func TestManagerSavePrivateConfigLiveAndSnapshotNoToken(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	dir := makeFakePlugin(t, root, "cfgp", nil, map[string]any{"client_id": "a"})
	m := newTestManager(t, testDeps(t, base))
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	_ = m.SetDir(ctx, root)
	_, _ = m.Start(ctx, "cfgp")
	waitUntil(t, 4*time.Second, "running", func() bool { g, _ := m.Get("cfgp"); return g.State == StateRunning })
	tok := m.BridgeToken("cfgp")
	pid := func() int { g, _ := m.Get("cfgp"); return g.PID }()

	if err := m.SavePrivateConfig("cfgp", map[string]any{"client_id": "b", "keep": float64(7)}); err != nil {
		t.Fatalf("SavePrivateConfig: %v", err)
	}
	mf, _ := m.ManifestFor("cfgp")
	if mf.Private["client_id"] != "b" {
		t.Fatalf("in-memory manifest must refresh after SavePrivateConfig: %v", mf.Private)
	}
	b, _ := json.Marshal(m.List())
	if strings.Contains(string(b), tok) {
		t.Fatal("serialized snapshots must NEVER include PLUGIN_AUTH_TOKEN")
	}
	g, _ := m.Get("cfgp")
	if g.PID != pid {
		t.Fatal("private config save must not restart sidecar process")
	}
	// also verify on-disk provider.json kept id & entry
	raw, _ := os.ReadFile(filepath.Join(dir, "provider.json"))
	if !strings.Contains(string(raw), `"entry": "provider.exe"`) && !strings.Contains(string(raw), `"entry":"provider.exe"`) {
		t.Fatalf("provider.json lost entry: %s", fmt.Sprint(string(raw)))
	}
}
