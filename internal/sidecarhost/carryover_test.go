package sidecarhost

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagerConfigSaveFailureDoesNotDeadlock(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	makeFakePlugin(t, root, "cfglock", nil, nil)

	var failWrites atomic.Bool
	var writes atomic.Int32
	deps := testDeps(t, base)
	deps.ScanInterval = 0
	deps.SaveConfig = func(path string, cfg Config) error {
		if failWrites.Load() {
			return errors.New("injected disk write failure")
		}
		writes.Add(1)
		return SaveConfig(path, cfg)
	}
	m, err := NewManager(deps)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	// single non-blocking guard cleanup so even a deadlocked manager never hangs test binary
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() { _ = m.Close(context.Background()); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.SetDir(ctx, root); err != nil {
		t.Fatal(err)
	}
	failWrites.Store(true)
	if _, err := m.Start(ctx, "cfglock"); err == nil {
		t.Fatal("Start must return error when SaveConfig fails")
	}

	// persistSetting failed -> Stop and a following Start must both complete within deadline, not deadlock on cfgMu
	for _, op := range []struct {
		name string
		fn   func() error
	}{
		{"Stop", func() error { _, err := m.Stop(ctx, "cfglock"); return err }},
		{"Start", func() error { _, err := m.Start(ctx, "cfglock"); return err }},
	} {
		done := make(chan error, 1)
		go func(f func() error) { done <- f() }(op.fn)
		select {
		case <-done:
		case <-time.After(1 * time.Second):
			t.Fatalf("DEADLOCK: %s blocked over 1s after a failed SaveConfig (cfgMu left locked)", op.name)
		}
	}
}

func TestManagerConcurrentRescanAndStartRace(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	for _, id := range []string{"race-a", "race-b", "race-c"} {
		makeFakePlugin(t, root, id, nil, nil)
	}
	deps := testDeps(t, base)
	deps.ScanInterval = 5 * time.Millisecond
	deps.ReadyTimeout = 2 * time.Second
	m := newTestManager(t, deps)
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() { _ = m.Close(context.Background()); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := m.SetDir(ctx, root); err != nil {
		t.Fatal(err)
	}

	stopAt := time.Now().Add(600 * time.Millisecond)
	var wg sync.WaitGroup
	// concurrent Rescan loops (explicit + background ticker) mutate it.m under m.mu
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(stopAt) {
				m.Rescan()
			}
		}()
	}
	// concurrent Start/Stop cycles take Start through its precheck path that reads it.m
	for g := 0; g < 3; g++ {
		id := []string{"race-a", "race-b", "race-c"}[g]
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			for time.Now().Before(stopAt) {
				sctx, scancel := context.WithTimeout(context.Background(), 2*time.Second)
				_, _ = m.Start(sctx, id)
				scancel()
				time.Sleep(5 * time.Millisecond)
			}
		}(id)
	}
	wg.Wait()

	// settle and stop all cleanly
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopCancel()
	for _, id := range []string{"race-a", "race-b", "race-c"} {
		_, _ = m.Stop(stopCtx, id)
	}
}

func TestManagerSameDirSetDirKeepsRunningProcess(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	dir := makeFakePlugin(t, root, "same", nil, nil)
	m := newTestManager(t, testDeps(t, base))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.SetDir(ctx, root); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(ctx, "same"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 4*time.Second, "running", func() bool { g, _ := m.Get("same"); return g.State == StateRunning })
	before, _ := m.Get("same")

	// saving the exact same directory must NOT stop the running process
	if err := m.SetDir(ctx, root); err != nil {
		t.Fatalf("second SetDir: %v", err)
	}
	after, _ := m.Get("same")
	if after.State != StateRunning || after.PID != before.PID || !after.EnabledByUser {
		t.Fatalf("C3: same-dir SetDir stopped or disabled running plugin: before=%+v after=%+v", before, after)
	}
	if spawnCount(dir) != 1 {
		t.Fatalf("C3: same-dir SetDir caused respawn, spawns=%d", spawnCount(dir))
	}
	cfg, err := LoadConfig(m.cfgPath)
	if err != nil || !cfg.Plugins["same"].EnabledByUser {
		t.Fatalf("C3: persisted enabledByUser must stay true: cfg=%+v err=%v", cfg.Plugins["same"], err)
	}

	// changing directory for real MUST stop the old instance cleanly
	otherRoot := filepath.Join(base, "other-providers")
	makeFakePlugin(t, otherRoot, "other", nil, nil)
	if err := m.SetDir(ctx, otherRoot); err != nil {
		t.Fatal(err)
	}
	g2, _ := m.Get("same")
	if g2.ID != "" || after.Port <= 0 {
		t.Fatalf("unexpected state after dir switch: %+v", g2)
	}
	waitUntil(t, 3*time.Second, "old instance port closed after real dir change", func() bool { return !portReachable(before.Port) })
}
