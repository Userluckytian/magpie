package sidecarbridge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sidecarhost"
	"github.com/yetone/magpie/internal/testenv"
)

type fakeHost struct {
	mu     sync.Mutex
	snaps  map[string]sidecarhost.Snapshot
	manif  map[string]sidecarhost.Manifest
	tokens map[string]string
}

func newFakeHost() *fakeHost {
	return &fakeHost{
		snaps: map[string]sidecarhost.Snapshot{}, manif: map[string]sidecarhost.Manifest{}, tokens: map[string]string{},
	}
}

func (h *fakeHost) List() []sidecarhost.Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]sidecarhost.Snapshot, 0, len(h.snaps))
	for _, s := range h.snaps {
		out = append(out, s)
	}
	return out
}

func (h *fakeHost) ManifestFor(id string) (sidecarhost.Manifest, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	m, ok := h.manif[id]
	return m, ok
}

func (h *fakeHost) BridgeToken(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.tokens[id]
}

func (h *fakeHost) put(s sidecarhost.Snapshot, m sidecarhost.Manifest, token string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.snaps[s.ID] = s
	h.manif[s.ID] = m
	h.tokens[s.ID] = token
}

func isolateProviders(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", testenv.TempDir(t))
	t.Setenv("XDG_CACHE_HOME", testenv.TempDir(t))
	provider.Changed()
	t.Cleanup(func() { provider.Changed() })
}

func newTestBridge(t *testing.T, h ManagerView) *Bridge {
	t.Helper()
	b, err := New(h, Deps{
		StatePath:     filepath.Join(t.TempDir(), "bridge-state.json"),
		ModelsTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("New bridge: %v", err)
	}
	return b
}

func modelServer(t *testing.T, ids ...string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		data := make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			data = append(data, map[string]any{"id": id})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func findByID(id string) (*provider.Provider, bool) {
	for _, p := range provider.All() {
		if p.ID == id {
			c := p
			return &c, true
		}
	}
	return nil, false
}

func TestFilterModelsMatchesCWhitelistSemantics(t *testing.T) {
	ids := []string{"m1", "m2", "m3"}
	if got := FilterModels(sidecarhost.Manifest{ExposeAll: true}, ids); !slices.Equal(got, ids) {
		t.Fatalf("ExposeAll must pass all, got %v", got)
	}
	// C vendors/remote/remote.go filterAllowed: len(AllowedModels)==0 exposes all
	if got := FilterModels(sidecarhost.Manifest{ExposeAll: false, ExposedModels: nil}, ids); !slices.Equal(got, ids) {
		t.Fatalf("ExposeAll=false with empty whitelist exposes all per C filterAllowed, got %v", got)
	}
	m := sidecarhost.Manifest{ID: "plg", ExposeAll: false, ExposedModels: []string{"m2", "plg/m3"}}
	if got := FilterModels(m, []string{"m1", "m2", "plg/m3"}); !slices.Equal(got, []string{"m2", "m3"}) {
		t.Fatalf("whitelist intersection & bare model IDs wrong: %v", got)
	}
}

func TestBridgeProviderIDSlug(t *testing.T) {
	for _, tc := range [][2]string{{"hermes", "sp-hermes"}, {"My_Plugin 2", "sp-my-plugin-2"}, {"__", "sp-"}} {
		got := BridgeProviderID(tc[0])
		if tc[0] == "__" {
			if len(got) < 5 || got[:3] != "sp-" {
				t.Fatalf("fallback ID for '__' must be non-empty sp- slug: %q", got)
			}
			continue
		}
		if got != tc[1] {
			t.Fatalf("BridgeProviderID(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

func TestBridgeLauncherAndEchoServiceNotChatProviders(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	srv := modelServer(t, "echo")

	h.put(sidecarhost.Snapshot{ID: "svc", State: sidecarhost.StateRunning, BaseURL: "http://127.0.0.1:1"},
		sidecarhost.Manifest{ID: "svc", Private: map[string]any{"command": "app/svc.exe"}}, "tok-svc")
	h.put(sidecarhost.Snapshot{ID: "farm", State: sidecarhost.StateRunning, BaseURL: srv.URL},
		sidecarhost.Manifest{ID: "farm", ExposeAll: true, Private: map[string]any{}}, "tok-farm")

	b := newTestBridge(t, h)
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.Status("svc").Kind != "service" || b.Status("farm").Kind != "service" {
		t.Fatalf("expected service kinds: svc=%+v farm=%+v", b.Status("svc"), b.Status("farm"))
	}
	for _, id := range []string{"svc", "farm"} {
		if _, ok := findByID(BridgeProviderID(id)); ok {
			t.Fatalf("service-only sidecar %s must not create a chat provider", id)
		}
	}
}

func TestBridgeRecordsModelContextMetadata(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
			{"id": "plug/m1", "context_window": 128000, "max_output_tokens": 16000},
			{"id": "m2"},
			{"id": "m3", "context_window": 64000},
		}})
	}))
	defer srv.Close()
	h.put(sidecarhost.Snapshot{ID: "plug", Name: "Plug", State: sidecarhost.StateRunning, BaseURL: srv.URL},
		sidecarhost.Manifest{ID: "plug", ExposeAll: true, Private: map[string]any{}}, "tok")
	b := newTestBridge(t, h)
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := b.Status("plug")
	if st.Kind != "chat" || len(st.ModelsDetail) != 2 {
		t.Fatalf("expected two models with metadata, got %+v", st)
	}
	if st.ModelsDetail[0] != (ModelDetail{ID: "m1", ContextWindow: 128000, MaxOutputTokens: 16000}) {
		t.Fatalf("first detail not normalized/parsed: %+v", st.ModelsDetail[0])
	}
	if st.ModelsDetail[1] != (ModelDetail{ID: "m3", ContextWindow: 64000}) {
		t.Fatalf("second detail not normalized/parsed: %+v", st.ModelsDetail[1])
	}
}

func TestBridgeModelsFetchFailureIsUnknownNotService(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	good := modelServer(t, "m1", "m2")

	h.put(sidecarhost.Snapshot{ID: "p1", Name: "P1", State: sidecarhost.StateRunning, BaseURL: good.URL},
		sidecarhost.Manifest{ID: "p1", ExposeAll: true, Private: map[string]any{}}, "tok1")
	b := newTestBridge(t, h)
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	provID := BridgeProviderID("p1")
	p, ok := findByID(provID)
	if !ok || p.Off {
		t.Fatalf("initial chat provider must exist and be on: %+v", p)
	}

	// now /v1/models endpoint starts failing HTTP 500 -> unknown, must NOT reclassify or disable
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer bad.Close()
	h.put(sidecarhost.Snapshot{ID: "p1", Name: "P1", State: sidecarhost.StateRunning, BaseURL: bad.URL},
		sidecarhost.Manifest{ID: "p1", ExposeAll: true, Private: map[string]any{}}, "tok1")

	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatalf("models fetch failure should be recorded per-item, not fail whole batch: %v", err)
	}
	st := b.Status("p1")
	if st.Kind != "chat" || st.ModelsError == "" {
		t.Fatalf("failed models read must stay kind=chat with ModelsError recorded: %+v", st)
	}
	p2, _ := findByID(provID)
	if p2 == nil || p2.Off {
		t.Fatal("unknown model list must never turn provider off as if service")
	}
}

func TestBridgeStaleExposureWhitelistKeepsChatProviderOn(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	srv := modelServer(t, "cn:a", "cn:b")

	const id = "bh"
	provID := BridgeProviderID(id)
	base := sidecarhost.Snapshot{ID: id, Name: "BuddyHub", State: sidecarhost.StateRunning, BaseURL: srv.URL}
	h.put(base, sidecarhost.Manifest{ID: id, Name: "BuddyHub", ExposeAll: true, Private: map[string]any{}}, "tok-1")

	b := newTestBridge(t, h)
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p, ok := findByID(provID); !ok || p.Off {
		t.Fatalf("initial chat provider missing or off: %+v", p)
	}

	// The plugin stops: the bridge auto-offs its provider and remembers it.
	h.put(sidecarhost.Snapshot{ID: id, State: sidecarhost.StateStopped},
		sidecarhost.Manifest{ID: id, Name: "BuddyHub", ExposeAll: true, Private: map[string]any{}}, "")
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p, _ := findByID(provID); p == nil || !p.Off {
		t.Fatalf("stopped sidecar should auto-off its provider: %+v", p)
	}

	// It starts again with models, but the plugin manifest's whitelist still
	// names only models it no longer lists (e.g. global:* while only cn:* are
	// served). The full model list is non-empty, so it is still a chat plugin:
	// classification must not use the stale whitelist and keep the provider off.
	stale := sidecarhost.Manifest{ID: id, Name: "BuddyHub", ExposeAll: false,
		ExposedModels: []string{"global:gone"}, Private: map[string]any{}}
	h.put(base, stale, "tok-2")
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := b.Status(id)
	if st.Kind != "chat" || !slices.Equal(st.Models, []string{"cn:a", "cn:b"}) {
		t.Fatalf("stale whitelist must not reclassify a plugin that lists models as service: %+v", st)
	}
	p2, ok := findByID(provID)
	if !ok || p2.Off {
		t.Fatalf("auto-off provider must be restored when the sidecar lists real models: %+v", p2)
	}
	if p2.Key != "tok-2" {
		t.Fatalf("provider token must follow the restarted sidecar: %+v", p2)
	}
}

func TestBridgeDoesNotHijackUserProviderWithSameID(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	srv := modelServer(t, "m1")

	provID := BridgeProviderID("hermes")
	userP := provider.Provider{ID: provID, Name: "User Manual", Key: "user-key", Chat: "http://127.0.0.1:9/v1", Models: []string{"mine"}}
	if err := provider.Save(userP); err != nil {
		t.Fatal(err)
	}

	h.put(sidecarhost.Snapshot{ID: "hermes", Name: "Hermes", State: sidecarhost.StateRunning, BaseURL: srv.URL},
		sidecarhost.Manifest{ID: "hermes", Name: "Hermes", ExposeAll: true, Private: map[string]any{}}, "sidecar-tok")
	b := newTestBridge(t, h)
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, _ := findByID(provID)
	if got == nil || got.Chat != "http://127.0.0.1:9/v1" || got.Key != "user-key" || got.Name != "User Manual" {
		t.Fatalf("unowned user provider must never be overwritten: %+v", got)
	}
	if b.Status("hermes").ErrorCode != "provider_id_conflict" {
		t.Fatalf("conflict status expected: %+v", b.Status("hermes"))
	}
}

func TestBridgePreservesUserEditsOnTokenRotationAndClearsDir(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	s1 := modelServer(t, "m1", "m2")
	s2 := modelServer(t, "m1", "m2")

	mf := sidecarhost.Manifest{ID: "lob", Name: "Lob", ExposeAll: true, Private: map[string]any{"panel": "sidecar"}}
	h.put(sidecarhost.Snapshot{ID: "lob", Name: "Lob", State: sidecarhost.StateRunning, BaseURL: s1.URL, PanelURL: "http://127.0.0.1:1/"}, mf, "tok-1")
	b := newTestBridge(t, h)
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	provID := BridgeProviderID("lob")
	p, _ := findByID(provID)
	if p == nil || p.Chat != s1.URL+"/v1" || p.Key != "tok-1" {
		t.Fatalf("initial bridge provider wrong: %+v", p)
	}

	// user edits Proxy, Models picks and sets own Off? first test non-Off user fields:
	p.Proxy = "direct"
	p.Models = []string{"m1"} // user unticked m2
	if err := provider.SavePicks(*p); err != nil {
		t.Fatal(err)
	}

	// sidecar restarted: new port & token
	h.put(sidecarhost.Snapshot{ID: "lob", Name: "Lob", State: sidecarhost.StateRunning, BaseURL: s2.URL, PanelURL: s2.URL + "/"}, mf, "tok-2")
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	p2, _ := findByID(provID)
	if p2.Chat != s2.URL+"/v1" || p2.Key != "tok-2" {
		t.Fatalf("bridge must update Chat and Key on reconnect: %+v", p2)
	}
	if p2.Proxy != "direct" || !slices.Equal(p2.Models, []string{"m1"}) {
		t.Fatalf("user Proxy/Models edits must be preserved: %+v", p2)
	}

	// user manually turns provider Off -> bridge must never auto-turn-on on reconcile or restart
	p2.Off = true
	if err := provider.Save(*p2); err != nil {
		t.Fatal(err)
	}
	// bridge sees provider stopped via sidecar state stopped, then started again:
	h.put(sidecarhost.Snapshot{ID: "lob", State: sidecarhost.StateStopped}, mf, "")
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	h.put(sidecarhost.Snapshot{ID: "lob", Name: "Lob", State: sidecarhost.StateRunning, BaseURL: s2.URL, PanelURL: s2.URL + "/"}, mf, "tok-3")
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	p3, _ := findByID(provID)
	if p3 == nil || !p3.Off {
		t.Fatal("user manual Off must stay Off even after sidecar stop/start")
	}
	if p3.Key != "tok-3" {
		t.Fatalf("even a manually Off provider should track latest token for when user re-enables: %+v", p3)
	}

	// user re-enables, then sidecar stops -> bridge autoOff turns it off and restores on start
	p3.Off = false
	if err := provider.Save(*p3); err != nil {
		t.Fatal(err)
	}
	h.put(sidecarhost.Snapshot{ID: "lob", State: sidecarhost.StateStopped}, mf, "")
	_ = b.Reconcile(context.Background())
	p4, _ := findByID(provID)
	if p4 == nil || !p4.Off {
		t.Fatal("bridge should turn bridged provider Off when sidecar stopped")
	}
	// user cleared plugins dir (List returns empty) too:
	h.mu.Lock()
	delete(h.snaps, "lob")
	h.mu.Unlock()
	_ = b.Reconcile(context.Background())
	h.put(sidecarhost.Snapshot{ID: "lob", Name: "Lob", State: sidecarhost.StateRunning, BaseURL: s2.URL}, mf, "tok-4")
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	p5, _ := findByID(provID)
	if p5 == nil || p5.Off {
		t.Fatal("bridge autoOff should restore provider on start (when user had not manually turned off)")
	}
}

func TestBridgeDefaultClientNeverFollowsCrossOriginRedirect(t *testing.T) {
	isolateProviders(t)
	sawBToken := false
	var mu sync.Mutex
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if r.Header.Get("Authorization") != "" {
			sawBToken = true
		}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "m1"}}})
	}))
	defer srvB.Close()

	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srvB.URL+"/v1/models", http.StatusFound)
	}))
	defer srvA.Close()

	h := newFakeHost()
	h.put(sidecarhost.Snapshot{ID: "redir", Name: "Redir", State: sidecarhost.StateRunning, BaseURL: srvA.URL},
		sidecarhost.Manifest{ID: "redir", ExposeAll: true, Private: map[string]any{}}, "secret-sidecar-token")
	b, err := New(h, Deps{StatePath: filepath.Join(t.TempDir(), "state.json"), ModelsTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	leaked := sawBToken
	mu.Unlock()
	if leaked {
		t.Fatal("default bridge client must NOT follow cross-origin redirect to another port with Bearer token")
	}
	if b.Status("redir").ModelsError == "" {
		t.Fatal("302 response (not followed) should be recorded as models fetch failure (HTTP 302)")
	}
}

func TestBridgeCorruptStateFileRefusesToTouchProviders(t *testing.T) {
	isolateProviders(t)
	srv := modelServer(t, "m1")
	h := newFakeHost()
	mf := sidecarhost.Manifest{ID: "p", Name: "P", ExposeAll: true, Private: map[string]any{}}
	h.put(sidecarhost.Snapshot{ID: "p", Name: "P", State: sidecarhost.StateRunning, BaseURL: srv.URL}, mf, "tok")

	stPath := filepath.Join(t.TempDir(), "bridge-state.json")
	if err := os.WriteFile(stPath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(h, Deps{StatePath: stPath}); err == nil {
		t.Fatal("New must fail on corrupt state file (unknown) rather than reset ownership")
	}
}
