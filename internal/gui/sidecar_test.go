package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sidecarbridge"
	"github.com/yetone/magpie/internal/sidecarhost"
)

func (f *fakeSidecarMgr) ConfigEditable(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.readOnlyIDs[id]
}

type fakeSidecarMgr struct {
	mu           sync.Mutex
	dir          string
	snaps        map[string]sidecarhost.Snapshot
	mfs          map[string]sidecarhost.Manifest
	startErr     error
	saveErr      error
	closedCalled bool
	readOnlyIDs  map[string]bool
	rawConfig    map[string]string
}

func (f *fakeSidecarMgr) PluginsDir() string { f.mu.Lock(); defer f.mu.Unlock(); return f.dir }
func (f *fakeSidecarMgr) SetDir(ctx context.Context, dir string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dir = dir
	return nil
}
func (f *fakeSidecarMgr) Start(ctx context.Context, id string) (sidecarhost.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		s := f.snaps[id]
		return s, f.startErr
	}
	s := f.snaps[id]
	return s, nil
}
func (f *fakeSidecarMgr) Stop(ctx context.Context, id string) (sidecarhost.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.snaps[id]
	s.State = sidecarhost.StateStopped
	return s, nil
}
func (f *fakeSidecarMgr) AutoStart(ctx context.Context) []error { return nil }

func (f *fakeSidecarMgr) Close(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closedCalled = true
	return nil
}
func (f *fakeSidecarMgr) List() []sidecarhost.Snapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []sidecarhost.Snapshot{}
	for _, s := range f.snaps {
		out = append(out, s)
	}
	return out
}
func (f *fakeSidecarMgr) Get(id string) (sidecarhost.Snapshot, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.snaps[id]
	return s, ok
}
func (f *fakeSidecarMgr) ManifestFor(id string) (sidecarhost.Manifest, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.mfs[id]
	return m, ok
}
func (f *fakeSidecarMgr) SavePrivateConfig(id string, private map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	m := f.mfs[id]
	m.Private = private
	f.mfs[id] = m
	return nil
}
func (f *fakeSidecarMgr) RawConfig(id string) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.mfs[id]
	if !ok {
		return "", "", fmt.Errorf("unknown sidecar plugin %q", id)
	}
	path := filepath.Join(m.Dir, "provider.json")
	if m.Dir == "" {
		path = filepath.Join("/fake", id, "provider.json")
	}
	raw := f.rawConfig[id]
	if raw == "" {
		raw = fmt.Sprintf(`{"id":%q,"name":%q,"api_version":1,"entry":"app.exe"}`, id, m.Name)
	}
	return raw, path, nil
}
func (f *fakeSidecarMgr) SaveConfigJSON(id, content string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	if f.rawConfig == nil {
		f.rawConfig = map[string]string{}
	}
	f.rawConfig[id] = content
	return nil
}
func (f *fakeSidecarMgr) Delete(ctx context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readOnlyIDs[id] {
		return sidecarhost.ErrReadOnlyDir
	}
	if _, ok := f.snaps[id]; !ok {
		return fmt.Errorf("unknown sidecar plugin %q", id)
	}
	delete(f.snaps, id)
	delete(f.mfs, id)
	return nil
}

type fakeSidecarBr struct {
	status         map[string]sidecarbridge.Status
	exposed        map[string][]string
	exposureErr    error
	lastModels     []string
	lastNoMod      bool
	lastMatch      []string
	ownedMap       map[string]string
	noModFlag      map[string]bool
	matchFlag      map[string][]string
	reconcileCalls int
	reconcileHook  func() error
}

func (b *fakeSidecarBr) Reconcile(ctx context.Context) error {
	b.reconcileCalls++
	if b.reconcileHook != nil {
		return b.reconcileHook()
	}
	return nil
}
func (b *fakeSidecarBr) Status(id string) sidecarbridge.Status {
	return b.status[id]
}
func (b *fakeSidecarBr) Notify()                 {}
func (b *fakeSidecarBr) Run(ctx context.Context) {}
func (b *fakeSidecarBr) SetModelExposure(id string, models []string, noModels bool, match []string) ([]string, error) {
	if b.exposureErr != nil {
		return nil, b.exposureErr
	}
	b.lastModels, b.lastNoMod, b.lastMatch = models, noModels, match
	out := models
	if noModels && len(models) == 0 {
		out = []string{}
	}
	if b.exposed == nil {
		b.exposed = map[string][]string{}
	}
	b.exposed[id] = out
	return out, nil
}
func (b *fakeSidecarBr) ExposedModelsFor(id string) []string { return b.exposed[id] }
func (b *fakeSidecarBr) OwnedProviderMap() map[string]string {
	out := map[string]string{}
	for k, v := range b.ownedMap {
		out[k] = v
	}
	return out
}
func (b *fakeSidecarBr) ModelExposureFlags(id string) (bool, []string) {
	return b.noModFlag[id], b.matchFlag[id]
}

func newTestSidecarController() (*sidecarController, *fakeSidecarMgr, *fakeSidecarBr) {
	mgr := &fakeSidecarMgr{
		snaps: map[string]sidecarhost.Snapshot{}, mfs: map[string]sidecarhost.Manifest{}, readOnlyIDs: map[string]bool{},
	}
	br := &fakeSidecarBr{status: map[string]sidecarbridge.Status{}}
	return newSidecarController(mgr, br), mgr, br
}

func doSidecarReq(h http.Handler, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	var buf bytes.Buffer
	if body != nil {
		b, _ := json.Marshal(body)
		buf.Write(b)
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var m map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
	}
	return rec, m
}

func TestSidecarRoutesListOmitsTokensAndPrivate(t *testing.T) {
	ctrl, mgr, br := newTestSidecarController()
	mgr.snaps["hermes"] = sidecarhost.Snapshot{
		ID: "hermes", Name: "Hermes", Version: "1.0", State: sidecarhost.StateRunning,
		Port: 58123, BaseURL: "http://127.0.0.1:58123", PanelURL: "http://127.0.0.1:58123/", EnabledByUser: true,
	}
	mgr.mfs["hermes"] = sidecarhost.Manifest{ID: "hermes", Private: map[string]any{"mail_api_key": "SECRET-PRIVATE-VALUE"}}
	br.status["hermes"] = sidecarbridge.Status{Kind: "chat", Models: []string{"m1"}}

	mux := http.NewServeMux()
	ctrl.routes(mux)
	rec, body := doSidecarReq(mux, "GET", "/api/sidecars", nil)
	if rec.Code != 200 {
		t.Fatalf("list status = %d body=%v", rec.Code, body)
	}
	raw := strings.ToLower(rec.Body.String())
	if strings.Contains(raw, "secret-private-value") || strings.Contains(raw, "token") {
		t.Fatalf("list response must not contain tokens or private secrets: %s", rec.Body.String())
	}
	plugins, ok := body["plugins"].([]any)
	if !ok || len(plugins) != 1 {
		t.Fatalf("plugins must be array of 1, got %T %v", body["plugins"], body["plugins"])
	}
	row := plugins[0].(map[string]any)
	if row["kind"] != "chat" || row["panelAvailable"] != true {
		t.Fatalf("row fields wrong: %v", row)
	}
}

func TestSidecarListKeepsAllModelsAndPluginDefaultsSeparate(t *testing.T) {
	ctrl, mgr, br := newTestSidecarController()
	mgr.snaps["xhx"] = sidecarhost.Snapshot{
		ID: "xhx", Name: "XHX", State: sidecarhost.StateRunning,
		Port: 58130, BaseURL: "http://127.0.0.1:58130", PanelURL: "http://127.0.0.1:58130/", EnabledByUser: true,
	}
	mgr.mfs["xhx"] = sidecarhost.Manifest{ID: "xhx", Name: "XHX", ExposeAll: false, ExposedModels: []string{"m1"}, Private: map[string]any{"panel": "sidecar"}}
	br.status["xhx"] = sidecarbridge.Status{Kind: "chat", Models: []string{"m1", "m2", "m3"}, ProviderID: "sp-xhx"}
	br.exposed = map[string][]string{"xhx": {"m1"}}

	mux := http.NewServeMux()
	ctrl.routes(mux)
	rec, body := doSidecarReq(mux, "GET", "/api/sidecars", nil)
	if rec.Code != 200 {
		t.Fatalf("list status = %d body=%v", rec.Code, body)
	}
	rows, _ := body["plugins"].([]any)
	if len(rows) != 1 {
		t.Fatalf("want one row, got %v", body["plugins"])
	}
	row := rows[0].(map[string]any)
	strs := func(key string) []string {
		out := []string{}
		arr, _ := row[key].([]any)
		for _, v := range arr {
			s, _ := v.(string)
			out = append(out, s)
		}
		return out
	}
	if got := strs("models"); !slices.Equal(got, []string{"m1", "m2", "m3"}) {
		t.Fatalf("row.models must list every plugin model for the exposure dialog, got %v", got)
	}
	if got := strs("defaultModels"); !slices.Equal(got, []string{"m1"}) {
		t.Fatalf("row.defaultModels must keep the plugin whitelist defaults, got %v", got)
	}
	if got := strs("exposedModels"); !slices.Equal(got, []string{"m1"}) {
		t.Fatalf("row.exposedModels must keep the user's picks, got %v", got)
	}
}

func TestSidecarOpenPanelURLRules(t *testing.T) {
	ctrl, mgr, br := newTestSidecarController()
	br.status["pop"] = sidecarbridge.Status{Kind: "service", Models: nil}
	br.status["p1"] = sidecarbridge.Status{Kind: "chat", Models: []string{"m1", "m2"}}

	mux := http.NewServeMux()
	ctrl.routes(mux)

	// 1. panel_url wins over dynamic port; panel receives magpie's loopback
	// token, provider-prefixed plugin id and only the effective exposed models
	mgr.snaps["pop"] = sidecarhost.Snapshot{ID: "pop", State: sidecarhost.StateRunning, Port: 58100, BaseURL: "http://127.0.0.1:58100"}
	mgr.mfs["pop"] = sidecarhost.Manifest{ID: "pop", Private: map[string]any{"panel": "sidecar", "panel_url": "http://127.0.0.1:28000/"}}
	rec, body := doSidecarReq(mux, "POST", "/api/sidecar/open-panel", map[string]any{"id": "pop"})
	if rec.Code != 200 {
		t.Fatalf("panel_url open failed: %d %v", rec.Code, body)
	}
	u, _ := body["url"].(string)
	if !strings.HasPrefix(u, "http://127.0.0.1:28000/") {
		t.Fatalf("panel_url should be used directly without 302, got %q", u)
	}
	parsed, err := url.Parse(u)
	if err != nil {
		t.Fatalf("panel URL parse: %v", err)
	}
	q := parsed.Query()
	if got, want := q.Get("key"), gateway.Token; got != want {
		t.Fatalf("panel key = %q, want the local gateway token %q", got, want)
	}
	if got, want := q.Get("plugin"), sidecarbridge.BridgeProviderID("pop"); got != want {
		t.Fatalf("panel plugin prefix = %q, want provider id %q", got, want)
	}

	// 2. non-loopback panel_url rejected with no fallback to dynamic port
	mgr.snaps["bad"] = sidecarhost.Snapshot{ID: "bad", State: sidecarhost.StateRunning, Port: 58101, BaseURL: "http://127.0.0.1:58101"}
	mgr.mfs["bad"] = sidecarhost.Manifest{ID: "bad", Private: map[string]any{"panel": "sidecar", "panel_url": "http://192.168.1.99:28000/"}}
	rec2, body2 := doSidecarReq(mux, "POST", "/api/sidecar/open-panel", map[string]any{"id": "bad"})
	if rec2.Code != 409 || body2["code"] != "panel_unavailable" {
		t.Fatalf("non-loopback panel_url must be rejected 409 panel_unavailable: %d %v", rec2.Code, body2)
	}

	// 3. sidecar dynamic port always fresh from live state (latest port on click)
	mgr.snaps["p1"] = sidecarhost.Snapshot{ID: "p1", State: sidecarhost.StateRunning, Port: 58110, BaseURL: "http://127.0.0.1:58110"}
	mgr.mfs["p1"] = sidecarhost.Manifest{ID: "p1", Private: map[string]any{"panel": "sidecar"}}
	br.exposed = map[string][]string{"p1": {"m1"}}
	_, b3 := doSidecarReq(mux, "POST", "/api/sidecar/open-panel", map[string]any{"id": "p1"})
	u3, _ := b3["url"].(string)
	if !strings.HasPrefix(u3, "http://127.0.0.1:58110/") {
		t.Fatalf("sidecar panel should use live dynamic port: %q", u3)
	}
	parsed3, _ := url.Parse(u3)
	q3 := parsed3.Query()
	if got, want := q3.Get("models"), sidecarbridge.BridgeProviderID("p1")+"/m1"; got != want {
		t.Fatalf("panel models = %q, want only exposed provider-prefixed models %q", got, want)
	}
	mgr.snaps["p1"] = sidecarhost.Snapshot{ID: "p1", State: sidecarhost.StateRunning, Port: 58111, BaseURL: "http://127.0.0.1:58111"}
	_, b4 := doSidecarReq(mux, "POST", "/api/sidecar/open-panel", map[string]any{"id": "p1"})
	u4, _ := b4["url"].(string)
	if !strings.HasPrefix(u4, "http://127.0.0.1:58111/") {
		t.Fatalf("sidecar panel must re-read latest port on click, got %q", u4)
	}

	// 4. panel_port fallback
	mgr.snaps["mmx"] = sidecarhost.Snapshot{ID: "mmx", State: sidecarhost.StateRunning, Port: 58120, BaseURL: "http://127.0.0.1:58120"}
	mgr.mfs["mmx"] = sidecarhost.Manifest{ID: "mmx", Private: map[string]any{"panel_port": float64(11455)}}
	_, b5 := doSidecarReq(mux, "POST", "/api/sidecar/open-panel", map[string]any{"id": "mmx"})
	if u5, _ := b5["url"].(string); !strings.HasPrefix(u5, "http://127.0.0.1:11455/") {
		t.Fatalf("panel_port URL wrong: %q", u5)
	}

	// 5. stopped plugin -> panel_unavailable 409
	mgr.snaps["p1"] = sidecarhost.Snapshot{ID: "p1", State: sidecarhost.StateStopped}
	rec6, body6 := doSidecarReq(mux, "POST", "/api/sidecar/open-panel", map[string]any{"id": "p1"})
	if rec6.Code != 409 || body6["code"] != "panel_unavailable" {
		t.Fatalf("stopped sidecar panel must be unavailable: %d %v", rec6.Code, body6)
	}

	// 6. client supplied url rejected
	mgr.snaps["p1"] = sidecarhost.Snapshot{ID: "p1", State: sidecarhost.StateRunning, Port: 58111, BaseURL: "http://127.0.0.1:58111"}
	rec7, body7 := doSidecarReq(mux, "POST", "/api/sidecar/open-panel", map[string]any{"id": "p1", "url": "http://127.0.0.1:9999/"})
	if rec7.Code != 400 || rec7.Body.String() == "" || strings.Contains(rec7.Body.String(), "9999") {
		t.Fatalf("client-supplied url must be rejected without echoing it: %d %v", rec7.Code, body7)
	}
}

func TestSidecarRefreshModelsReconcilesAndReturnsUpdatedRow(t *testing.T) {
	ctrl, mgr, br := newTestSidecarController()
	mgr.snaps["hermes"] = sidecarhost.Snapshot{
		ID: "hermes", Name: "Hermes", State: sidecarhost.StateRunning,
		Port: 58123, BaseURL: "http://127.0.0.1:58123", PanelURL: "http://127.0.0.1:58123/", EnabledByUser: true,
	}
	mgr.mfs["hermes"] = sidecarhost.Manifest{ID: "hermes", Name: "Hermes", ExposeAll: true, Private: map[string]any{"panel": "sidecar"}}
	br.status["hermes"] = sidecarbridge.Status{Kind: "chat", Models: []string{"m1"}, ProviderID: "sp-hermes"}
	br.exposed = map[string][]string{"hermes": {"m1"}}
	br.reconcileHook = func() error {
		br.status["hermes"] = sidecarbridge.Status{Kind: "chat", Models: []string{"m1", "m2"}, ProviderID: "sp-hermes"}
		br.exposed["hermes"] = []string{"m1", "m2"}
		return nil
	}

	mux := http.NewServeMux()
	ctrl.routes(mux)
	rec, body := doSidecarReq(mux, "POST", "/api/sidecar/refresh-models", map[string]any{"id": "hermes"})
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh-models status = %d body=%v", rec.Code, body)
	}
	if br.reconcileCalls != 1 {
		t.Fatalf("refresh-models must reconcile once, got %d calls", br.reconcileCalls)
	}
	row, _ := body["plugin"].(map[string]any)
	models, _ := row["models"].([]any)
	if len(models) != 2 || models[1] != "m2" {
		t.Fatalf("refresh-models must return refreshed plugin models, got %v", row["models"])
	}
	exposed, _ := row["exposedModels"].([]any)
	if len(exposed) != 2 || exposed[0] != "m1" || exposed[1] != "m2" {
		t.Fatalf("refresh-models must return refreshed exposed models, got %v", row["exposedModels"])
	}

	mgr.snaps["stopped"] = sidecarhost.Snapshot{ID: "stopped", State: sidecarhost.StateStopped}
	rec2, body2 := doSidecarReq(mux, "POST", "/api/sidecar/refresh-models", map[string]any{"id": "stopped"})
	if rec2.Code != http.StatusConflict || body2["code"] != "plugin_not_running" {
		t.Fatalf("stopped plugin refresh must be 409 plugin_not_running, got %d %v", rec2.Code, body2)
	}
}

func TestSidecarConfigAndStartErrorCodes(t *testing.T) {
	ctrl, mgr, _ := newTestSidecarController()
	mgr.snaps["p"] = sidecarhost.Snapshot{ID: "p", Name: "P", State: sidecarhost.StateStopped}
	mgr.mfs["p"] = sidecarhost.Manifest{ID: "p", Private: map[string]any{"panel": "sidecar", "k": "v1"}}
	mgr.saveErr = sidecarhost.ErrReadOnlyDir
	mgr.readOnlyIDs = map[string]bool{"p": true}
	mgr.startErr = fmt.Errorf("%w: 11455", sidecarhost.ErrPortConflict)
	mgr.snaps["p"] = sidecarhost.Snapshot{ID: "p", State: sidecarhost.StateConflict, ErrorCode: "port_conflict"}

	mux := http.NewServeMux()
	ctrl.routes(mux)

	rec, body := doSidecarReq(mux, "POST", "/api/sidecar/config", map[string]any{"id": "p", "private": map[string]any{"k": "v2"}})
	if rec.Code != http.StatusForbidden || body["code"] != "readonly_dir" {
		t.Fatalf("Program Files readonly should be 403 readonly_dir, got %d %v", rec.Code, body)
	}

	rec2, body2 := doSidecarReq(mux, "POST", "/api/sidecar/start", map[string]any{"id": "p"})
	if rec2.Code != http.StatusConflict || body2["code"] != "port_conflict" {
		t.Fatalf("port conflict should be 409 port_conflict, got %d %v", rec2.Code, body2)
	}

	// read private config for editor returns private map plus full JSON/path
	rec3, body3 := doSidecarReq(mux, "GET", "/api/sidecar/config?id=p", nil)
	if rec3.Code != 200 || body3["private"].(map[string]any)["k"] != "v1" {
		t.Fatalf("config read failed: %d %v", rec3.Code, body3)
	}
	if !strings.Contains(fmt.Sprint(body3["providerJson"]), `"id":"p"`) || body3["editable"] != false {
		t.Fatalf("config read must include providerJson and editable: %v", body3)
	}

	// full provider.json save uses the same readonly guard
	rec4, body4 := doSidecarReq(mux, "POST", "/api/sidecar/config", map[string]any{"id": "p", "provider_json": `{"id":"p","name":"P"}`})
	if rec4.Code != http.StatusForbidden || body4["code"] != "readonly_dir" {
		t.Fatalf("full provider.json save should be 403 readonly_dir, got %d %v", rec4.Code, body4)
	}
	mgr.saveErr = nil
	rec5, body5 := doSidecarReq(mux, "POST", "/api/sidecar/config", map[string]any{"id": "p", "provider_json": `{"id":"p","name":"P2"}`})
	if rec5.Code != 200 || body5["ok"] != true {
		t.Fatalf("full provider.json save failed: %d %v", rec5.Code, body5)
	}
	if !strings.Contains(mgr.rawConfig["p"], `"name":"P2"`) {
		t.Fatalf("full provider.json save did not store content: %q", mgr.rawConfig["p"])
	}
}

func TestSidecarDeleteRouteGuardsReadOnlyAndUnknown(t *testing.T) {
	ctrl, mgr, _ := newTestSidecarController()
	mgr.snaps["ro"] = sidecarhost.Snapshot{ID: "ro", Name: "RO", State: sidecarhost.StateStopped}
	mgr.snaps["local"] = sidecarhost.Snapshot{ID: "local", Name: "Local", State: sidecarhost.StateStopped}
	mgr.mfs["ro"] = sidecarhost.Manifest{ID: "ro", Private: map[string]any{}}
	mgr.mfs["local"] = sidecarhost.Manifest{ID: "local", Private: map[string]any{}}
	mgr.readOnlyIDs = map[string]bool{"ro": true}

	mux := http.NewServeMux()
	ctrl.routes(mux)

	rec, body := doSidecarReq(mux, "POST", "/api/sidecar/delete", map[string]any{"id": "ro"})
	if rec.Code != http.StatusForbidden || body["code"] != "readonly_dir" {
		t.Fatalf("readonly delete must be 403 readonly_dir, got %d %v", rec.Code, body)
	}
	if _, ok := mgr.snaps["ro"]; !ok {
		t.Fatal("readonly delete must keep the plugin")
	}

	rec2, body2 := doSidecarReq(mux, "POST", "/api/sidecar/delete", map[string]any{"id": "nope"})
	if rec2.Code != http.StatusNotFound || body2["code"] != "unknown_plugin" {
		t.Fatalf("unknown delete must be 404 unknown_plugin, got %d %v", rec2.Code, body2)
	}

	rec3, body3 := doSidecarReq(mux, "POST", "/api/sidecar/delete", map[string]any{"id": "local"})
	if rec3.Code != 200 || body3["ok"] != true {
		t.Fatalf("local delete failed: %d %v", rec3.Code, body3)
	}
	if _, ok := mgr.snaps["local"]; ok {
		t.Fatal("local delete must remove the plugin row")
	}
}

func TestSidecarRoutesFramedAndWindowKeyProtection(t *testing.T) {
	ctrl, mgr, _ := newTestSidecarController()
	mgr.snaps["p1"] = sidecarhost.Snapshot{ID: "p1", State: sidecarhost.StateRunning, Port: 58110, BaseURL: "http://127.0.0.1:58110"}
	mgr.mfs["p1"] = sidecarhost.Manifest{ID: "p1", Private: map[string]any{"panel": "sidecar"}}

	mux := http.NewServeMux()
	ctrl.routes(mux)
	chain := appPageOnly("window-secret", noFramedAPI(mux))

	// valid app window write
	req := httptest.NewRequest("POST", "/api/sidecar/open-panel", strings.NewReader(`{"id":"p1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(windowNameHeader, "main")
	req.Header.Set(windowKeyHeader, "window-secret")
	rec := httptest.NewRecorder()
	chain.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("legitimate window write should pass: %d %s", rec.Code, rec.Body.String())
	}

	// sandboxed plugin iframe (Origin: null)
	r2 := httptest.NewRequest("POST", "/api/sidecar/open-panel", strings.NewReader(`{"id":"p1"}`))
	r2.Header.Set(windowNameHeader, "main")
	r2.Header.Set(windowKeyHeader, "window-secret")
	r2.Header.Set("Origin", "null")
	rec2 := httptest.NewRecorder()
	chain.ServeHTTP(rec2, r2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("Origin:null iframe must be forbidden: got %d", rec2.Code)
	}

	// write without window key (plugin page in same origin without key)
	r3 := httptest.NewRequest("POST", "/api/sidecar/open-panel", strings.NewReader(`{"id":"p1"}`))
	r3.Header.Set(windowNameHeader, "main")
	rec3 := httptest.NewRecorder()
	chain.ServeHTTP(rec3, r3)
	if rec3.Code != http.StatusForbidden {
		t.Fatalf("write without window key must be forbidden: got %d", rec3.Code)
	}
}

func TestSidecarRealManagerDirRouteValidation(t *testing.T) {
	mgr, err := sidecarhost.NewManager(sidecarhost.Deps{
		ConfigPath:   filepath.Join(t.TempDir(), "sidecar.json"),
		ScanInterval: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	br, err := sidecarbridge.New(mgr, sidecarbridge.Deps{StatePath: filepath.Join(t.TempDir(), "bridge-state.json")})
	if err != nil {
		t.Fatal(err)
	}
	ctrl := newSidecarController(mgr, br)
	mux := http.NewServeMux()
	ctrl.routes(mux)

	// relative dir rejected 400 and pluginsDir stays ""
	rec, _ := doSidecarReq(mux, "POST", "/api/sidecar/dir", map[string]any{"dir": "relative/dir"})
	if rec.Code != 400 {
		t.Fatalf("relative dir must return 400, got %d", rec.Code)
	}
	_, lbody := doSidecarReq(mux, "GET", "/api/sidecars", nil)
	if lbody["pluginsDir"] != "" || len(lbody["plugins"].([]any)) != 0 {
		t.Fatalf("pluginsDir must remain empty after rejected dir: %v", lbody)
	}

	// valid temp dir accepted without spawning anything
	vdir := t.TempDir()
	rec2, _ := doSidecarReq(mux, "POST", "/api/sidecar/dir", map[string]any{"dir": vdir})
	if rec2.Code != 200 {
		t.Fatalf("valid dir should return 200, got %d body=%s", rec2.Code, rec2.Body.String())
	}

	// close controller stops manager cleanly
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctrl.close(ctx)
	ctrl2, mgr2, _ := newTestSidecarController()
	ctrl2.close(ctx)
	if !mgr2.closedCalled {
		t.Fatal("controller close must close underlying manager")
	}
}

func TestSidecarModelsRouteAndExposureFields(t *testing.T) {
	ctrl, mgr, br := newTestSidecarController()
	mgr.snaps["hermes"] = sidecarhost.Snapshot{ID: "hermes", Name: "Hermes", State: sidecarhost.StateRunning, Port: 58130, BaseURL: "http://127.0.0.1:58130", PanelURL: "http://127.0.0.1:58130/", EnabledByUser: true}
	mgr.mfs["hermes"] = sidecarhost.Manifest{ID: "hermes", Private: map[string]any{}}
	mgr.readOnlyIDs["hermes"] = true
	mgr.snaps["p2"] = sidecarhost.Snapshot{ID: "p2", Name: "P2", State: sidecarhost.StateStopped}
	mgr.mfs["p2"] = sidecarhost.Manifest{ID: "p2", Private: map[string]any{}}
	br.status["hermes"] = sidecarbridge.Status{Kind: "chat", Models: []string{"m1", "m2"}, ProviderID: sidecarbridge.BridgeProviderID("hermes")}
	br.exposed = map[string][]string{"hermes": {"m2"}}

	mux := http.NewServeMux()
	ctrl.routes(mux)

	_, body := doSidecarReq(mux, "GET", "/api/sidecars", nil)
	rows := body["plugins"].([]any)
	byID := map[string]map[string]any{}
	for _, r := range rows {
		m := r.(map[string]any)
		byID[m["id"].(string)] = m
	}
	hr := byID["hermes"]
	if hr["configEditable"] != false {
		t.Fatalf("hermes must have configEditable=false, got %v", hr["configEditable"])
	}
	if byID["p2"]["configEditable"] != true {
		t.Fatalf("p2 must default to configEditable=true, got %v", byID["p2"]["configEditable"])
	}
	if hr["exposedNoModels"] != false || hr["exposedMatch"] == nil {
		t.Fatalf("exposedNoModels/exposedMatch must be present (match non-nil empty array): %v", hr)
	}
	if hr["exposedCount"] != float64(1) || hr["exposedModels"] == nil {
		t.Fatalf("exposedCount/exposedModels wrong on row: %v", hr)
	}
	if byID["p2"]["exposedModels"] == nil || byID["p2"]["exposedCount"] != float64(0) {
		t.Fatalf("stopped p2 must serialize non-nil empty exposedModels and 0 count: %v", byID["p2"])
	}

	rec, sb := doSidecarReq(mux, "POST", "/api/sidecar/models", map[string]any{"id": "hermes", "models": []string{"m1"}, "noModels": false, "match": []string{"m3"}})
	if rec.Code != 200 || sb["ok"] != true || sb["exposedCount"] != float64(1) {
		t.Fatalf("valid exposure save failed: %d %v", rec.Code, sb)
	}
	if !slices.Equal(br.lastModels, []string{"m1"}) || br.lastNoMod || !slices.Equal(br.lastMatch, []string{"m3"}) {
		t.Fatalf("bridge SetModelExposure got wrong args: %v %v %v", br.lastModels, br.lastNoMod, br.lastMatch)
	}

	recN, _ := doSidecarReq(mux, "POST", "/api/sidecar/models", map[string]any{"id": "hermes", "models": []string{}, "noModels": true})
	if recN.Code != 200 || !br.lastNoMod {
		t.Fatalf("select none must pass noModels=true: %d lastNoMod=%v", recN.Code, br.lastNoMod)
	}

	br.exposureErr = sidecarbridge.ErrNotOwned
	recU, bodyU := doSidecarReq(mux, "POST", "/api/sidecar/models", map[string]any{"id": "hermes", "models": []string{"m1"}})
	if recU.Code != http.StatusConflict || bodyU["code"] != "provider_not_owned" {
		t.Fatalf("unowned save must be 409 provider_not_owned, got %d %v", recU.Code, bodyU)
	}
	br.exposureErr = nil

	rec404, _ := doSidecarReq(mux, "POST", "/api/sidecar/models", map[string]any{"id": "missing", "models": []string{"m1"}})
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("unknown plugin must be 404, got %d", rec404.Code)
	}

	rec400, _ := doSidecarReq(mux, "POST", "/api/sidecar/models", map[string]any{"models": []string{"m1"}})
	if rec400.Code != http.StatusBadRequest {
		t.Fatalf("empty id must be 400, got %d", rec400.Code)
	}

	chain := appPageOnly("window-secret", noFramedAPI(mux))
	rFrame := httptest.NewRequest("POST", "/api/sidecar/models", strings.NewReader(`{"id":"hermes","models":["m1"]}`))
	rFrame.Header.Set("Content-Type", "application/json")
	rFrame.Header.Set(windowNameHeader, "main")
	rFrame.Header.Set(windowKeyHeader, "window-secret")
	rFrame.Header.Set("Origin", "null")
	recFrame := httptest.NewRecorder()
	chain.ServeHTTP(recFrame, rFrame)
	if recFrame.Code != http.StatusForbidden {
		t.Fatalf("framed exposure save must be 403, got %d", recFrame.Code)
	}
	rNoKey := httptest.NewRequest("POST", "/api/sidecar/models", strings.NewReader(`{"id":"hermes","models":["m1"]}`))
	rNoKey.Header.Set(windowNameHeader, "main")
	recNoKey := httptest.NewRecorder()
	chain.ServeHTTP(recNoKey, rNoKey)
	if recNoKey.Code != http.StatusForbidden {
		t.Fatalf("missing window key exposure save must be 403, got %d", recNoKey.Code)
	}
}
func TestSidecarTableResolvesControllerLazily(t *testing.T) {
	ctrl, _, _ := newTestSidecarController()
	calls := 0
	mux := http.NewServeMux()
	sidecarRouteTable(mux, func() *sidecarController { calls++; return ctrl })
	if calls != 0 {
		t.Fatalf("registering routes must not resolve controller, calls=%d", calls)
	}
	rec, _ := doSidecarReq(mux, "GET", "/api/sidecars", nil)
	if rec.Code != 200 || calls != 1 {
		t.Fatalf("first request should resolve once: status=%d calls=%d", rec.Code, calls)
	}
}
