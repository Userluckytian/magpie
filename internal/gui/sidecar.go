package gui

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sidecarbridge"
	"github.com/yetone/magpie/internal/sidecarhost"
)

var errPanelUnavailable = errors.New("panel_unavailable")

type sidecarManager interface {
	PluginsDir() string
	SetDir(ctx context.Context, dir string) error
	Start(ctx context.Context, id string) (sidecarhost.Snapshot, error)
	Stop(ctx context.Context, id string) (sidecarhost.Snapshot, error)
	AutoStart(ctx context.Context) []error
	Close(ctx context.Context) error
	List() []sidecarhost.Snapshot
	Get(id string) (sidecarhost.Snapshot, bool)
	ManifestFor(id string) (sidecarhost.Manifest, bool)
	RawConfig(id string) (string, string, error)
	SaveConfigJSON(id, content string) error
	SavePrivateConfig(id string, private map[string]any) error
	Delete(ctx context.Context, id string) error
	ConfigEditable(id string) bool
}

type sidecarBridge interface {
	Reconcile(ctx context.Context) error
	Status(id string) sidecarbridge.Status
	Notify()
	Run(ctx context.Context)
	SetModelExposure(id string, models []string, noModels bool, match []string) ([]string, error)
	ExposedModelsFor(id string) []string
	ModelExposureFlags(id string) (bool, []string)
	OwnedProviderMap() map[string]string
}

type sidecarController struct {
	mgr     sidecarManager
	bridge  sidecarBridge
	initErr error

	cancelRun context.CancelFunc
	closeOnce sync.Once
}

func newSidecarController(mgr sidecarManager, br sidecarBridge) *sidecarController {
	return &sidecarController{mgr: mgr, bridge: br}
}

func newProductionSidecarController() (*sidecarController, error) {
	cfgDir := appdir.Config()
	var brPtr atomic.Pointer[sidecarbridge.Bridge]
	mgr, err := sidecarhost.NewManager(sidecarhost.Deps{
		ConfigPath:   filepath.Join(cfgDir, "sidecar.json"),
		ScanInterval: 3 * time.Second,
		OnChange: func() {
			if b := brPtr.Load(); b != nil {
				b.Notify()
			}
		},
	})
	if err != nil {
		return nil, err
	}
	br, err := sidecarbridge.New(mgr, sidecarbridge.Deps{StatePath: filepath.Join(cfgDir, "sidecar-bridge.json")})
	if err != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = mgr.Close(ctx)
		cancel()
		return nil, err
	}
	brPtr.Store(br)
	ctx, cancel := context.WithCancel(context.Background())
	c := &sidecarController{mgr: mgr, bridge: br, cancelRun: cancel}
	go br.Run(ctx)
	return c, nil
}

var sidecarGlobalState struct {
	mu   sync.Mutex
	once sync.Once
	ctrl *sidecarController
}

// sidecarOwnedProvidersSnapshot reads bridge-owned providers from an already
// running controller without ever initializing the global singleton.
func sidecarOwnedProvidersSnapshot() map[string]string {
	sidecarGlobalState.mu.Lock()
	ctrl := sidecarGlobalState.ctrl
	sidecarGlobalState.mu.Unlock()
	if ctrl == nil || ctrl.initErr != nil || ctrl.bridge == nil {
		return nil
	}
	return ctrl.bridge.OwnedProviderMap()
}

// markSidecarProviderJSON tags providerInfo rows owned by bridge without
// changing provider.Provider or unowned user rows.
func markSidecarProviderJSON(info *providerJSON, byProv map[string]string) {
	if info == nil || len(byProv) == 0 {
		return
	}
	if sid, ok := byProv[info.ID]; ok && sid != "" {
		info.Sidecar = true
		info.SidecarID = sid
	}
}

// sidecarOwnedByProviderID maps bridge-owned provider id -> sidecar id.
func sidecarOwnedByProviderID() map[string]string {
	byP := map[string]string{}
	for sid, pid := range sidecarOwnedProvidersSnapshot() {
		if pid != "" && sid != "" {
			byP[pid] = sid
		}
	}
	return byP
}

func globalSidecarController() *sidecarController {
	sidecarGlobalState.once.Do(func() {
		ctrl, err := newProductionSidecarController()
		if err != nil {
			ctrl = &sidecarController{initErr: err}
		}
		sidecarGlobalState.mu.Lock()
		sidecarGlobalState.ctrl = ctrl
		sidecarGlobalState.mu.Unlock()
	})
	sidecarGlobalState.mu.Lock()
	defer sidecarGlobalState.mu.Unlock()
	return sidecarGlobalState.ctrl
}

// startEnabled starts sidecars the user left enabled. Failures remain on
// each plugin's snapshot (for example conflict/external_running with the
// external pid) and are returned for the app log.
func (c *sidecarController) startEnabled(ctx context.Context) []error {
	if c.initErr != nil {
		return []error{c.initErr}
	}
	if c.mgr == nil {
		return nil
	}
	return c.mgr.AutoStart(ctx)
}

// autoStartSidecars starts saved-enabled sidecars once the app has settled.
// A short delay lets a version handover's old process finish stopping its
// process trees; if another host still holds a plugin, Start reports the
// usual "already running under another host (pid N)" conflict.
func autoStartSidecars(after time.Duration) {
	select {
	case <-time.After(after):
	case <-backendCtx.Done():
		return
	}
	c := globalSidecarController()
	if c.initErr != nil {
		log.Printf("sidecar auto-start: %v", c.initErr)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, err := range c.startEnabled(ctx) {
		log.Printf("sidecar auto-start: %v", err)
	}
	if c.bridge != nil {
		c.bridge.Notify()
	}
}

// shutdownSidecars stops owned sidecar process trees without ever creating
// the singleton if it was never used. Bounded so app exit never hangs.
func shutdownSidecars() {
	sidecarGlobalState.mu.Lock()
	ctrl := sidecarGlobalState.ctrl
	sidecarGlobalState.mu.Unlock()
	if ctrl == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ctrl.close(ctx)
}

func (c *sidecarController) close(ctx context.Context) {
	c.closeOnce.Do(func() {
		if c.cancelRun != nil {
			c.cancelRun()
		}
		if c.mgr != nil {
			_ = c.mgr.Close(ctx)
		}
	})
}

func sidecarRoutes(mux *http.ServeMux) {
	sidecarRouteTable(mux, globalSidecarController)
}

func (c *sidecarController) routes(mux *http.ServeMux) {
	sidecarRouteTable(mux, func() *sidecarController { return c })
}

// sidecarRouteTable resolves the controller per request so registering
// providerRoutes (as ~150 GUI tests do) never creates background goroutines.
func sidecarRouteTable(mux *http.ServeMux, get func() *sidecarController) {
	mux.HandleFunc("GET /api/sidecars", func(w http.ResponseWriter, r *http.Request) { get().handleList(w, r) })
	mux.HandleFunc("POST /api/sidecar/dir", func(w http.ResponseWriter, r *http.Request) { get().handleDir(w, r) })
	mux.HandleFunc("POST /api/sidecar/start", func(w http.ResponseWriter, r *http.Request) { get().handleStart(w, r) })
	mux.HandleFunc("POST /api/sidecar/stop", func(w http.ResponseWriter, r *http.Request) { get().handleStop(w, r) })
	mux.HandleFunc("GET /api/sidecar/config", func(w http.ResponseWriter, r *http.Request) { get().handleConfigRead(w, r) })
	mux.HandleFunc("POST /api/sidecar/config", func(w http.ResponseWriter, r *http.Request) { get().handleConfigSave(w, r) })
	mux.HandleFunc("POST /api/sidecar/open-panel", func(w http.ResponseWriter, r *http.Request) { get().handleOpenPanel(w, r) })
	mux.HandleFunc("POST /api/sidecar/models", func(w http.ResponseWriter, r *http.Request) { get().handleModelsSave(w, r) })
	mux.HandleFunc("POST /api/sidecar/refresh-models", func(w http.ResponseWriter, r *http.Request) { get().handleRefreshModels(w, r) })
	mux.HandleFunc("POST /api/sidecar/delete", func(w http.ResponseWriter, r *http.Request) { get().handleDelete(w, r) })
}

type sidecarRow struct {
	ID              string                      `json:"id"`
	Name            string                      `json:"name"`
	Version         string                      `json:"version"`
	Kind            string                      `json:"kind"`
	State           string                      `json:"state"`
	Port            int                         `json:"port"`
	BaseURL         string                      `json:"baseUrl,omitempty"`
	PanelURL        string                      `json:"panelUrl,omitempty"`
	PanelAvailable  bool                        `json:"panelAvailable"`
	ErrorCode       string                      `json:"errorCode,omitempty"`
	Detail          string                      `json:"detail,omitempty"`
	EnabledByUser   bool                        `json:"enabledByUser"`
	Models          []string                    `json:"models,omitempty"`
	ModelsDetail    []sidecarbridge.ModelDetail `json:"modelsDetail,omitempty"`
	DefaultModels   []string                    `json:"defaultModels"`
	ModelsError     string                      `json:"modelsError,omitempty"`
	ProviderID      string                      `json:"providerId,omitempty"`
	Path            string                      `json:"path,omitempty"`
	StartedAt       string                      `json:"startedAt,omitempty"`
	RestartCount    int                         `json:"restartCount"`
	ConfigEditable  bool                        `json:"configEditable"`
	ExposedModels   []string                    `json:"exposedModels"`
	ExposedCount    int                         `json:"exposedCount"`
	ExposedNoModels bool                        `json:"exposedNoModels"`
	ExposedMatch    []string                    `json:"exposedMatch"`
	ProviderExists  bool                        `json:"providerExists"`
}

func (c *sidecarController) failedInit(w http.ResponseWriter) bool {
	if c.initErr != nil {
		writeSidecarError(w, http.StatusInternalServerError, "init_failed", c.initErr.Error())
		return true
	}
	return false
}

func (c *sidecarController) handleList(w http.ResponseWriter, r *http.Request) {
	if c.failedInit(w) {
		return
	}
	snaps := c.mgr.List()
	rows := make([]sidecarRow, 0, len(snaps))
	for _, s := range snaps {
		rows = append(rows, c.rowOf(s))
	}
	writeJSON(w, map[string]any{"pluginsDir": c.mgr.PluginsDir(), "plugins": rows})
}

func (c *sidecarController) rowOf(s sidecarhost.Snapshot) sidecarRow {
	st := c.bridge.Status(s.ID)
	kind := st.Kind
	if kind == "" {
		kind = "chat"
	}
	exp := c.bridge.ExposedModelsFor(s.ID)
	if exp == nil {
		exp = []string{}
	}
	exNo, exMatch := c.bridge.ModelExposureFlags(s.ID)
	if exMatch == nil {
		exMatch = []string{}
	}
	provExists := false
	if st.ProviderID != "" {
		if _, err := provider.Find(st.ProviderID); err == nil {
			provExists = true
		}
	}
	defaults := append([]string{}, st.Models...)
	path := ""
	if mf, ok := c.mgr.ManifestFor(s.ID); ok {
		path = mf.Dir
		defaults = sidecarbridge.FilterModels(mf, st.Models)
	}
	if defaults == nil {
		defaults = []string{}
	}
	return sidecarRow{
		ID: s.ID, Name: s.Name, Version: s.Version, Kind: kind, State: s.State,
		Port: s.Port, BaseURL: s.BaseURL, PanelURL: s.PanelURL,
		PanelAvailable: s.State == sidecarhost.StateRunning && s.PanelURL != "",
		ErrorCode:      s.ErrorCode, Detail: s.Detail, EnabledByUser: s.EnabledByUser,
		Models: st.Models, ModelsDetail: st.ModelsDetail, DefaultModels: defaults,
		ModelsError: st.ModelsError, ProviderID: st.ProviderID, Path: path,
		StartedAt: s.StartedAt, RestartCount: s.RestartCount,
		ConfigEditable: c.mgr.ConfigEditable(s.ID), ExposedModels: exp, ExposedCount: len(exp),
		ExposedNoModels: exNo, ExposedMatch: exMatch, ProviderExists: provExists,
	}
}

func (c *sidecarController) handleDir(w http.ResponseWriter, r *http.Request) {
	if c.failedInit(w) {
		return
	}
	var in struct {
		Dir string `json:"dir"`
	}
	if !decodeSidecarBody(w, r, &in) {
		return
	}
	if err := c.mgr.SetDir(r.Context(), in.Dir); err != nil {
		writeSidecarError(w, http.StatusBadRequest, "invalid_dir", err.Error())
		return
	}
	// reconcile right away so providers from a previous directory turn off
	if err := c.bridge.Reconcile(r.Context()); err != nil {
		writeSidecarError(w, http.StatusInternalServerError, "reconcile_failed", err.Error())
		return
	}
	c.bridge.Notify()
	writeJSON(w, map[string]bool{"ok": true})
}

func (c *sidecarController) handleStart(w http.ResponseWriter, r *http.Request) {
	if c.failedInit(w) {
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if !decodeSidecarBody(w, r, &in) || in.ID == "" {
		writeSidecarError(w, http.StatusBadRequest, "bad_request", "")
		return
	}
	s, err := c.mgr.Start(r.Context(), in.ID)
	if err != nil {
		switch {
		case errors.Is(err, sidecarhost.ErrPortConflict):
			writeSidecarError(w, http.StatusConflict, "port_conflict", firstNonEmpty(s.Detail, err.Error()))
		case errors.Is(err, sidecarhost.ErrExternalRun):
			writeSidecarError(w, http.StatusConflict, "external_running", firstNonEmpty(s.Detail, err.Error()))
		default:
			writeSidecarError(w, http.StatusBadRequest, "start_failed", err.Error())
		}
		return
	}
	c.bridge.Notify()
	writeJSON(w, s)
}

func (c *sidecarController) handleStop(w http.ResponseWriter, r *http.Request) {
	if c.failedInit(w) {
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if !decodeSidecarBody(w, r, &in) || in.ID == "" {
		writeSidecarError(w, http.StatusBadRequest, "bad_request", "")
		return
	}
	s, err := c.mgr.Stop(r.Context(), in.ID)
	if err != nil {
		writeSidecarError(w, http.StatusBadRequest, "stop_failed", err.Error())
		return
	}
	c.bridge.Notify()
	writeJSON(w, s)
}

func (c *sidecarController) handleConfigRead(w http.ResponseWriter, r *http.Request) {
	if c.failedInit(w) {
		return
	}
	id := r.URL.Query().Get("id")
	mf, ok := c.mgr.ManifestFor(id)
	if !ok {
		writeSidecarError(w, http.StatusNotFound, "unknown_plugin", "")
		return
	}
	raw, path, err := c.mgr.RawConfig(id)
	if err != nil {
		writeSidecarError(w, http.StatusInternalServerError, "read_failed", err.Error())
		return
	}
	writeJSON(w, map[string]any{
		"id": id, "name": mf.Name, "version": mf.Version, "path": path,
		"private": mf.Private, "providerJson": raw, "editable": c.mgr.ConfigEditable(id),
	})
}

func (c *sidecarController) handleConfigSave(w http.ResponseWriter, r *http.Request) {
	if c.failedInit(w) {
		return
	}
	var in struct {
		ID           string         `json:"id"`
		Private      map[string]any `json:"private"`
		ProviderJSON *string        `json:"provider_json"`
	}
	if !decodeSidecarBody(w, r, &in) || in.ID == "" {
		writeSidecarError(w, http.StatusBadRequest, "bad_config", "")
		return
	}
	if _, ok := c.mgr.ManifestFor(in.ID); !ok {
		writeSidecarError(w, http.StatusNotFound, "unknown_plugin", "")
		return
	}
	var err error
	switch {
	case in.ProviderJSON != nil:
		err = c.mgr.SaveConfigJSON(in.ID, *in.ProviderJSON)
	case in.Private != nil:
		err = c.mgr.SavePrivateConfig(in.ID, in.Private)
	default:
		writeSidecarError(w, http.StatusBadRequest, "bad_config", "")
		return
	}
	if err != nil {
		if errors.Is(err, sidecarhost.ErrReadOnlyDir) {
			writeSidecarError(w, http.StatusForbidden, "readonly_dir", "")
			return
		}
		writeSidecarError(w, http.StatusBadRequest, "save_failed", err.Error())
		return
	}
	c.bridge.Notify()
	s, _ := c.mgr.Get(in.ID)
	writeJSON(w, map[string]any{"ok": true, "plugin": c.rowOf(s)})
}

func (c *sidecarController) handleOpenPanel(w http.ResponseWriter, r *http.Request) {
	if c.failedInit(w) {
		return
	}
	var in struct {
		ID  string  `json:"id"`
		URL *string `json:"url"`
	}
	if !decodeSidecarBody(w, r, &in) || in.ID == "" {
		writeSidecarError(w, http.StatusBadRequest, "bad_request", "")
		return
	}
	if in.URL != nil {
		writeSidecarError(w, http.StatusBadRequest, "url_not_allowed", "")
		return
	}
	u, err := buildSidecarPanelURL(c.mgr, c.bridge, in.ID)
	if err != nil {
		if errors.Is(err, errPanelUnavailable) {
			writeSidecarError(w, http.StatusConflict, "panel_unavailable", "")
			return
		}
		writeSidecarError(w, http.StatusBadRequest, "panel_invalid", "")
		return
	}
	writeJSON(w, map[string]string{"url": u})
}

// handleRefreshModels re-reads the plugin's /v1/models now (same path as
// opencode2api's "刷新模型") instead of waiting for the bridge's 15s poll.
// Reconcile rebuilds the catalog and preserves the user's exposure picks.
func (c *sidecarController) handleRefreshModels(w http.ResponseWriter, r *http.Request) {
	if c.failedInit(w) {
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if !decodeSidecarBody(w, r, &in) || strings.TrimSpace(in.ID) == "" {
		writeSidecarError(w, http.StatusBadRequest, "bad_request", "")
		return
	}
	s, ok := c.mgr.Get(in.ID)
	if !ok {
		writeSidecarError(w, http.StatusNotFound, "unknown_plugin", "")
		return
	}
	if s.State != sidecarhost.StateRunning {
		writeSidecarError(w, http.StatusConflict, "plugin_not_running", "")
		return
	}
	if err := c.bridge.Reconcile(r.Context()); err != nil {
		writeSidecarError(w, http.StatusInternalServerError, "refresh_failed", err.Error())
		return
	}
	if fresh, ok := c.mgr.Get(in.ID); ok {
		s = fresh
	}
	writeJSON(w, map[string]any{"ok": true, "plugin": c.rowOf(s)})
}

func (c *sidecarController) handleDelete(w http.ResponseWriter, r *http.Request) {
	if c.failedInit(w) {
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if !decodeSidecarBody(w, r, &in) || strings.TrimSpace(in.ID) == "" {
		writeSidecarError(w, http.StatusBadRequest, "bad_request", "")
		return
	}
	if _, ok := c.mgr.ManifestFor(in.ID); !ok {
		writeSidecarError(w, http.StatusNotFound, "unknown_plugin", "")
		return
	}
	if err := c.mgr.Delete(r.Context(), in.ID); err != nil {
		switch {
		case errors.Is(err, sidecarhost.ErrReadOnlyDir):
			writeSidecarError(w, http.StatusForbidden, "readonly_dir", "")
		default:
			writeSidecarError(w, http.StatusBadRequest, "delete_failed", err.Error())
		}
		return
	}
	c.bridge.Notify()
	writeJSON(w, map[string]bool{"ok": true})
}

func (c *sidecarController) handleModelsSave(w http.ResponseWriter, r *http.Request) {
	if c.failedInit(w) {
		return
	}
	var in struct {
		ID       string   `json:"id"`
		Models   []string `json:"models"`
		NoModels bool     `json:"noModels"`
		Match    []string `json:"match"`
	}
	if !decodeSidecarBody(w, r, &in) || strings.TrimSpace(in.ID) == "" {
		writeSidecarError(w, http.StatusBadRequest, "bad_request", "")
		return
	}
	if _, ok := c.mgr.Get(in.ID); !ok {
		writeSidecarError(w, http.StatusNotFound, "unknown_plugin", "")
		return
	}
	exp, err := c.bridge.SetModelExposure(in.ID, in.Models, in.NoModels, in.Match)
	if err != nil {
		if errors.Is(err, sidecarbridge.ErrNotOwned) {
			writeSidecarError(w, http.StatusConflict, "provider_not_owned", "")
			return
		}
		writeSidecarError(w, http.StatusBadRequest, "save_failed", err.Error())
		return
	}
	if exp == nil {
		exp = []string{}
	}
	c.bridge.Notify()
	writeJSON(w, map[string]any{"ok": true, "exposedModels": exp, "exposedCount": len(exp)})
}

func buildSidecarPanelURL(mgr sidecarManager, br sidecarBridge, id string) (string, error) {
	s, ok := mgr.Get(id)
	if !ok || s.State != sidecarhost.StateRunning {
		return "", errPanelUnavailable
	}
	mf, ok := mgr.ManifestFor(id)
	if !ok {
		return "", errPanelUnavailable
	}
	base := mf.PanelBaseURL(s.BaseURL)
	if base == "" || !sidecarhost.IsSafeLoopbackURL(base) {
		return "", errPanelUnavailable
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Hostname() == "" {
		return "", errPanelUnavailable
	}

	q := url.Values{}
	q.Set("gateway", gatewayOpenAIBase())
	// Panels use plugin as the model prefix for their gateway debug calls
	// (qw2api/skywork add it to raw model ids; mmxproxy shows it as the
	// prefix). In magpie the provider id is sp-<sidecar>, not the bare id.
	provID := sidecarbridge.BridgeProviderID(id)
	q.Set("plugin", provID)
	// The local gateway accepts loopback calls without a key; its documented
	// local bearer token gives panels something to mask/copy and send without
	// putting a user's stored gateway key into browser history.
	q.Set("key", gateway.Token)
	// Panels show the gateway's real model names: only the user's effective
	// exposure picks, prefixed with magpie's provider id (C's plugin/<model>).
	// The full plugin list in Status.Models is only for the exposure dialog.
	if exposed := br.ExposedModelsFor(id); len(exposed) > 0 {
		full := make([]string, 0, len(exposed))
		for _, m := range exposed {
			full = append(full, provID+"/"+m)
		}
		q.Set("models", strings.Join(full, ","))
	}
	u.RawQuery = q.Encode()
	final := u.String()
	if strings.ContainsAny(final, "\"'<> \t\r\n") || !strings.Contains(final, strconv.Itoa(portOfURL(u))) {
		return "", errPanelUnavailable
	}
	return final, nil
}

func portOfURL(u *url.URL) int {
	p := u.Port()
	if p == "" {
		return 80
	}
	n, _ := strconv.Atoi(p)
	return n
}

func gatewayOpenAIBase() string {
	a := strings.TrimSpace(gateway.Addr())
	if a == "" {
		return "http://127.0.0.1:3425/v1"
	}
	if !strings.Contains(a, "://") {
		a = "http://" + a
	}
	a = strings.TrimSuffix(a, "/")
	if !strings.HasSuffix(a, "/v1") {
		a += "/v1"
	}
	return a
}

func decodeSidecarBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return false
	}
	return true
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func writeSidecarError(rw http.ResponseWriter, status int, code, detail string) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(map[string]any{"error": code, "code": code, "detail": detail})
}
