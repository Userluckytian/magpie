package sidecarbridge_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sidecarbridge"
	"github.com/yetone/magpie/internal/sidecarhost"
	"github.com/yetone/magpie/internal/testenv"
)

func buildFakeBin(t *testing.T) string {
	t.Helper()
	goExe, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	name := "fake-provider"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out := filepath.Join(t.TempDir(), name)
	cmd := exec.Command(goExe, "build", "-mod=readonly", "-o", out, "../sidecarhost/testdata/fakesidecar")
	cmd.Env = append(os.Environ(), "GOPROXY=off")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fakesidecar: %v\n%s", err, string(b))
	}
	return out
}

func TestBridgeEndToEndGatewaySurvivesPortAndTokenRotation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", testenv.TempDir(t))
	t.Setenv("XDG_CACHE_HOME", testenv.TempDir(t))
	provider.Changed()
	t.Cleanup(func() { provider.Changed() })

	fakeBin := buildFakeBin(t)
	base := t.TempDir()
	root := filepath.Join(base, "providers")
	pdir := filepath.Join(root, "chatp")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	bb, _ := os.ReadFile(fakeBin)
	if err := os.WriteFile(filepath.Join(pdir, "provider.exe"), bb, 0o755); err != nil {
		t.Fatal(err)
	}
	pm := map[string]any{"id": "chatp", "name": "Chat P", "api_version": 1, "entry": "provider.exe", "provider_private_configs": map[string]any{"panel": "sidecar"}}
	pmb, _ := json.Marshal(pm)
	_ = os.WriteFile(filepath.Join(pdir, "provider.json"), pmb, 0o644)
	cm, _ := json.Marshal(map[string]any{"mode": "ready", "models": []string{"m1", "m2"}})
	_ = os.WriteFile(filepath.Join(pdir, "fake-config.json"), cm, 0o644)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	m, err := sidecarhost.NewManager(sidecarhost.Deps{
		ConfigPath:   filepath.Join(base, "sidecar.json"),
		ReadyTimeout: 4 * time.Second,
		BackoffBase:  100 * time.Millisecond,
		MinStable:    10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background()) })
	if err := m.SetDir(ctx, root); err != nil {
		t.Fatal(err)
	}
	b, err := sidecarbridge.New(m, sidecarbridge.Deps{StatePath: filepath.Join(base, "bridge-state.json")})
	if err != nil {
		t.Fatal(err)
	}

	startAndReconcile := func() sidecarhost.Snapshot {
		t.Helper()
		if _, err := m.Start(ctx, "chatp"); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			g, _ := m.Get("chatp")
			if g.State == sidecarhost.StateRunning {
				if err := b.Reconcile(ctx); err != nil {
					t.Fatalf("Reconcile: %v", err)
				}
				return g
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("sidecar never reached running")
		return sidecarhost.Snapshot{}
	}

	askGateway := func(h http.Handler, model string) int {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}],"stream":false}`))
		req.Header.Set("Authorization", "Bearer "+gateway.Token)
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	readLastChat := func() map[string]any {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(pdir, "chat-requests.jsonl"))
		if err != nil {
			t.Fatalf("read chat log: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		last := lines[len(lines)-1]
		var row map[string]any
		if err := json.Unmarshal([]byte(last), &row); err != nil {
			t.Fatalf("bad chat log line %q: %v", last, err)
		}
		return row
	}

	gw := gateway.New().Handler()
	g1 := startAndReconcile()
	provID := sidecarbridge.BridgeProviderID("chatp")
	tok1 := m.BridgeToken("chatp")
	if tok1 == "" {
		t.Fatal("missing token after first ready")
	}
	code := askGateway(gw, provID+"/m1")
	if code != 200 {
		t.Fatalf("first gateway request failed status=%d", code)
	}
	r1 := readLastChat()
	if r1["model"] != "m1" || r1["auth"] != "Bearer "+tok1 || int(r1["port"].(float64)) != g1.Port {
		t.Fatalf("first upstream request mismatch: %+v", r1)
	}

	// user narrows models and sets Proxy=direct before restart
	p, err := provider.Find(provID)
	if err != nil || p == nil {
		t.Fatalf("bridged provider %s not saved: %v", provID, err)
	}
	p.Proxy = "direct"
	p.Models = []string{"m1"}
	if err := provider.SavePicks(*p); err != nil {
		t.Fatal(err)
	}

	// stop & start sidecar -> new port and new token
	if _, err := m.Stop(ctx, "chatp"); err != nil {
		t.Fatal(err)
	}
	_ = b.Reconcile(ctx) // sidecar stopped -> bridge turns provider autoOff
	g2 := startAndReconcile()
	tok2 := m.BridgeToken("chatp")
	if g2.Port == g1.Port || tok2 == tok1 {
		t.Fatalf("expected new port/token after restart: g1=%d tok1len=%d g2=%d", g1.Port, len(tok1), g2.Port)
	}

	code = askGateway(gw, provID+"/m1")
	if code != 200 {
		t.Fatalf("gateway request after token/port rotation failed status=%d", code)
	}
	r2 := readLastChat()
	if r2["model"] != "m1" || r2["auth"] != "Bearer "+tok2 || int(r2["port"].(float64)) != g2.Port {
		t.Fatalf("second upstream request must hit NEW port with NEW token: %+v", r2)
	}

	pAfter, err := provider.Find(provID)
	if err != nil || pAfter == nil {
		t.Fatal("provider missing after rotation")
	}
	if pAfter.Off {
		t.Fatal("bridge autoOff must restore bridged provider on restart")
	}
	if pAfter.Proxy != "direct" || len(pAfter.Models) != 1 || pAfter.Models[0] != "m1" {
		t.Fatalf("user Proxy/Models edits lost on rotation: %+v", pAfter)
	}
	_ = filepath.Join
}
