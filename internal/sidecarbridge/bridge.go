package sidecarbridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/netguard"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redirect"
	"github.com/yetone/magpie/internal/sidecarhost"
)

type ManagerView interface {
	List() []sidecarhost.Snapshot
	ManifestFor(id string) (sidecarhost.Manifest, bool)
	BridgeToken(id string) string
}

type Deps struct {
	StatePath     string
	HTTPClient    *http.Client
	ModelsTimeout time.Duration
}

// ModelDetail is the optional context/output metadata a plugin returns per
// model in /v1/models (same fields opencode2api shows in its picker).
type ModelDetail struct {
	ID              string `json:"id"`
	ContextWindow   int    `json:"context_window,omitempty"`
	MaxOutputTokens int    `json:"max_output_tokens,omitempty"`
}

// Status is bridge classification for one sidecar (merged into GUI rows).
type Status struct {
	Kind         string        `json:"kind"` // "chat" or "service"
	Models       []string      `json:"models,omitempty"`
	ModelsDetail []ModelDetail `json:"modelsDetail,omitempty"`
	ModelsError  string        `json:"modelsError,omitempty"`
	ProviderID   string        `json:"providerId,omitempty"`
	ErrorCode    string        `json:"errorCode,omitempty"`
}

type ownedItem struct {
	ProviderID string `json:"providerId"`
	AutoOff    bool   `json:"autoOff"`
}

type bridgeState struct {
	Owned map[string]ownedItem `json:"owned,omitempty"`
}

type Bridge struct {
	host          ManagerView
	statePath     string
	client        *http.Client
	modelsTimeout time.Duration

	mu     sync.Mutex // serializes Reconcile and guards state/status
	state  bridgeState
	status map[string]Status
	ch     chan struct{} // coalesced wake-up signals for Run
}

func New(host ManagerView, deps Deps) (*Bridge, error) {
	if host == nil {
		return nil, errors.New("sidecarbridge: host is nil")
	}
	if strings.TrimSpace(deps.StatePath) == "" {
		return nil, errors.New("sidecarbridge: StatePath is required")
	}
	st, err := loadBridgeState(deps.StatePath)
	if err != nil {
		return nil, err
	}
	if deps.ModelsTimeout <= 0 {
		deps.ModelsTimeout = 5 * time.Second
	}
	client := deps.HTTPClient
	if client == nil {
		dialer := &net.Dialer{Timeout: 3 * time.Second}
		client = &http.Client{
			Transport: &http.Transport{
				Proxy:       nil, // never route loopback sidecar HTTP through a proxy
				DialContext: netguard.Dial(dialer.DialContext),
			},
			CheckRedirect: redirect.Keep, // same origin only: Bearer token never follows cross-port/host redirects
			Timeout:       deps.ModelsTimeout,
		}
	} else {
		client = redirect.Keyed(client)
	}
	return &Bridge{
		host: host, statePath: deps.StatePath, client: client, modelsTimeout: deps.ModelsTimeout,
		state: st, status: map[string]Status{}, ch: make(chan struct{}, 1),
	}, nil
}

func loadBridgeState(path string) (bridgeState, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return bridgeState{Owned: map[string]ownedItem{}}, nil
		}
		return bridgeState{}, err
	}
	b = []byte(strings.TrimPrefix(string(b), "\xef\xbb\xbf"))
	var st bridgeState
	if err := json.Unmarshal(b, &st); err != nil {
		return bridgeState{}, fmt.Errorf("sidecarbridge: parse state: %w", err)
	}
	if st.Owned == nil {
		st.Owned = map[string]ownedItem{}
	}
	return st, nil
}

func saveBridgeState(path string, st bridgeState) error {
	if st.Owned == nil {
		st.Owned = map[string]ownedItem{}
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".bridge-state-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	keep := false
	defer func() {
		_ = tmp.Close()
		if !keep {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	keep = true
	return nil
}

func (b *Bridge) Status(id string) Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	st := b.status[id]
	st.Models = slices.Clone(st.Models)
	return st
}

// ErrNotOwned is returned when an exposure write targets a sidecar id that
// does not have a bridge-owned provider row.
var ErrNotOwned = errors.New("sidecarbridge: provider is not owned by the bridge")

// SetModelExposure updates only the model exposure picks (Models, NoModels,
// Match and conflicting FreeOnly/BestInFamily flags) of bridge-owned provider
// for sidecar id, serialized under b.mu with Reconcile so token/port rotation
// never clobbers or races the write. Uses provider.SavePicks so official
// normalization and PickedFrom bookkeeping apply. Never touches Chat, Key,
// Proxy, Routing, Fallback or Off, and never changes bridge kind/state.
func (b *Bridge) SetModelExposure(id string, models []string, noModels bool, match []string) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	o, ok := b.state.Owned[id]
	if !ok || o.ProviderID == "" {
		return nil, ErrNotOwned
	}
	p, err := provider.Find(o.ProviderID)
	if err != nil || p == nil {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("bridge provider %q not found", o.ProviderID)
	}
	cleanModels := cleanExposureIDs(models)
	cleanMatch := cleanExposureIDs(match)
	p.Models = cleanModels
	if len(cleanModels) > 0 {
		p.NoModels = false
	} else {
		p.NoModels = noModels
	}
	p.Match = cleanMatch
	p.BestInFamily = false
	p.FreeOnly = false
	if err := provider.SavePicks(*p); err != nil {
		return nil, err
	}
	provider.Changed()
	return b.exposedModelsLocked(id), nil
}

// OwnedProviderMap returns a defensive copy mapping sidecar id to its
// bridge-owned provider id from ownership state (never unowned providers).
func (b *Bridge) OwnedProviderMap() map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make(map[string]string, len(b.state.Owned))
	for sid, o := range b.state.Owned {
		if o.ProviderID != "" {
			out[sid] = o.ProviderID
		}
	}
	return out
}

// ModelExposureFlags returns the saved NoModels flag and Match patterns on
// sidecar id's bridge-owned provider (match slice always non-nil).
func (b *Bridge) ModelExposureFlags(id string) (bool, []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	o, ok := b.state.Owned[id]
	if !ok || o.ProviderID == "" {
		return false, []string{}
	}
	p, err := provider.Find(o.ProviderID)
	if err != nil || p == nil {
		return false, []string{}
	}
	return p.NoModels, append([]string{}, p.Match...)
}

// ExposedModelsFor returns the models this sidecar's bridge provider actually
// exposes to magpie after the user's picks over the upstream filtered list.
// Always non-nil; empty when sidecar has no bridge-owned provider or user
// selected none.
func (b *Bridge) ExposedModelsFor(id string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.exposedModelsLocked(id)
}

func (b *Bridge) exposedModelsLocked(id string) []string {
	out := []string{}
	o, ok := b.state.Owned[id]
	if !ok || o.ProviderID == "" {
		return out
	}
	st, hasSt := b.status[id]
	if !hasSt || len(st.Models) == 0 {
		return out
	}
	p, err := provider.Find(o.ProviderID)
	if err != nil || p == nil {
		return out
	}
	avail := make([]catalog.Model, 0, len(st.Models))
	for _, m := range st.Models {
		if m != "" {
			avail = append(avail, catalog.Model{ID: m, Name: m})
		}
	}
	for _, m := range p.ExposedOf(avail) {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	return out
}

// isLegacyBridgeName reports whether name is still a bridge-generated default
// (plugin name or id + " (Sidecar)") rather than a user's custom rename that
// merely happens to end with that suffix.
func isLegacyBridgeName(name string, snap sidecarhost.Snapshot) bool {
	if name == "" {
		return false
	}
	if name == bridgeDisplayName(snap)+" (Sidecar)" {
		return true
	}
	return snap.ID != "" && name == snap.ID+" (Sidecar)"
}

func bridgeDisplayName(snap sidecarhost.Snapshot) string {
	if strings.TrimSpace(snap.Name) != "" {
		return snap.Name
	}
	return snap.ID
}

func cleanExposureIDs(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
func (b *Bridge) Notify() {
	select {
	case b.ch <- struct{}{}:
	default:
	}
}

// Run runs a background reconcile loop on Notify or every 15s until ctx ends.
func (b *Bridge) Run(ctx context.Context) {
	_ = b.Reconcile(ctx)
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = b.Reconcile(ctx)
		case <-b.ch:
			// coalesce pending notifications
			for {
				select {
				case <-b.ch:
				default:
					goto drained
				}
			}
		drained:
			_ = b.Reconcile(ctx)
		}
	}
}

// BridgeProviderID returns the stable magpie provider id ("sp-...") for a
// sidecar id, always satisfying provider's lowercase slug rule.
func BridgeProviderID(sidecarID string) string {
	s := provider.Slug("sp-" + sidecarID)
	if s == "" || s == "sp" {
		sum := sha256.Sum256([]byte(sidecarID))
		s = provider.Slug("sp-" + hex.EncodeToString(sum[:])[:10])
	}
	return s
}

// FilterModels applies C's remote vendor filterAllowed semantics: empty
// whitelist exposes all; otherwise intersection on bare model IDs (an id
// prefix "<sidecar>/" is stripped like C's TrimPrefix(m.ID, v.prefix())).
func FilterModels(m sidecarhost.Manifest, ids []string) []string {
	seen := map[string]bool{}
	out := []string{}
	allow := map[string]bool{}
	for _, w := range m.ExposedModels {
		allow[w] = true
		allow[strings.TrimPrefix(w, m.ID+"/")] = true
	}
	for _, raw := range ids {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		bare := strings.TrimPrefix(raw, m.ID+"/")
		if m.ExposeAll || len(m.ExposedModels) == 0 || allow[bare] || allow[raw] {
			if !seen[bare] {
				seen[bare] = true
				out = append(out, bare)
			}
		}
	}
	return out
}

// allModelIDs normalizes the plugin's full /v1/models answer without applying
// provider.json's expose_all/exposed_models whitelist. The exposure dialog
// lists these IDs so the user can tick any model the plugin actually serves;
// the whitelist only seeds a new bridge provider's initial picks.
func allModelIDs(sidecarID string, ids []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, raw := range ids {
		bare := normalizeModelID(sidecarID, raw)
		if bare != "" && !seen[bare] {
			seen[bare] = true
			out = append(out, bare)
		}
	}
	return out
}

func normalizeModelID(sidecarID, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	return strings.TrimPrefix(raw, sidecarID+"/")
}

func (b *Bridge) fetchModels(ctx context.Context, baseURL, token string) ([]string, []ModelDetail, error) {
	cctx, cancel := context.WithTimeout(ctx, b.modelsTimeout)
	defer cancel()
	u := strings.TrimSuffix(baseURL, "/") + "/v1/models"
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, nil, fmt.Errorf("models HTTP %d", resp.StatusCode)
	}
	// Data pointer distinguishes absent/null "data" (unknown) from [] (valid empty list)
	var body struct {
		Data *[]struct {
			ID              string `json:"id"`
			ContextWindow   int    `json:"context_window"`
			MaxOutputTokens int    `json:"max_output_tokens"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&body); err != nil {
		return nil, nil, fmt.Errorf("models decode: %w", err)
	}
	if body.Data == nil {
		return nil, nil, errors.New("models response has no data array")
	}
	ids := make([]string, 0, len(*body.Data))
	details := make([]ModelDetail, 0, len(*body.Data))
	for _, m := range *body.Data {
		ids = append(ids, m.ID)
		if m.ContextWindow > 0 || m.MaxOutputTokens > 0 {
			details = append(details, ModelDetail{
				ID:              m.ID,
				ContextWindow:   m.ContextWindow,
				MaxOutputTokens: m.MaxOutputTokens,
			})
		}
	}
	return ids, details, nil
}

func (b *Bridge) Reconcile(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	snaps := b.host.List()
	if len(snaps) == 0 && len(b.state.Owned) == 0 {
		if len(b.status) > 0 {
			b.status = map[string]Status{}
		}
		return nil
	}
	present := map[string]bool{}
	for _, s := range snaps {
		present[s.ID] = true
	}

	existingByID := map[string]provider.Provider{}
	for _, p := range provider.All() {
		existingByID[p.ID] = p
	}

	workingOwned := make(map[string]ownedItem, len(b.state.Owned))
	for k, v := range b.state.Owned {
		workingOwned[k] = v
	}
	nextStatus := make(map[string]Status, len(snaps))
	stateDirty := false
	providerDirty := false
	var firstErr error

	saveP := func(p provider.Provider) error {
		if err := provider.Save(p); err != nil {
			return err
		}
		existingByID[p.ID] = p
		providerDirty = true
		return nil
	}

	// turnOffOwned disables a previously bridge-owned provider when the sidecar stops,
	// tracking whether the disable was done by bridge (AutoOff) vs already Off by user.
	turnOffOwned := func(sid string) error {
		o, ok := workingOwned[sid]
		if !ok || o.ProviderID == "" {
			return nil
		}
		p, found := existingByID[o.ProviderID]
		if !found {
			return nil
		}
		if !p.Off {
			p.Off = true
			if err := saveP(p); err != nil {
				return err
			}
			o.AutoOff = true
			workingOwned[sid] = o
			stateDirty = true
		}
		return nil
	}

	for _, snap := range snaps {
		mf, hasM := b.host.ManifestFor(snap.ID)
		if !hasM {
			mf = sidecarhost.Manifest{ID: snap.ID, Name: snap.Name, Private: map[string]any{}}
		}
		prev := b.status[snap.ID]
		st := Status{Kind: "chat", ProviderID: BridgeProviderID(snap.ID)}
		if prev.Kind != "" {
			st.Kind = prev.Kind
		}
		tok := b.host.BridgeToken(snap.ID)
		running := snap.State == sidecarhost.StateRunning && snap.BaseURL != "" && tok != ""

		if !running || snap.ForceKind == "service" {
			if st.Kind == "" || snap.ForceKind == "service" {
				st.Kind = "service"
				if prev.Kind != "" {
					st.Kind = prev.Kind
				}
			}
			if snap.ForceKind == "service" || sidecarhost.IsLauncher(mf) {
				st.Kind = "service"
			}
			if err := turnOffOwned(snap.ID); err != nil {
				st.ErrorCode = "provider_save_failed"
				if firstErr == nil {
					firstErr = err
				}
			}
			nextStatus[snap.ID] = st
			continue
		}

		// running and wants chat candidacy unless classified service
		isService := false
		if sidecarhost.IsLauncher(mf) && snap.ForceKind != "chat" {
			isService = true
		}
		if isService {
			st.Kind = "service"
			if err := turnOffOwned(snap.ID); err != nil {
				st.ErrorCode = "provider_save_failed"
				if firstErr == nil {
					firstErr = err
				}
			}
			nextStatus[snap.ID] = st
			continue
		}

		ids, rawDetails, err := b.fetchModels(ctx, snap.BaseURL, tok)
		if err != nil {
			// failed read = unknown: keep prior kind & leave provider state untouched
			st.Kind = prev.Kind
			if st.Kind == "" {
				st.Kind = "chat"
			}
			st.Models = prev.Models
			st.ModelsDetail = prev.ModelsDetail
			st.ModelsError = err.Error()
			nextStatus[snap.ID] = st
			continue
		}

		models := FilterModels(mf, ids)
		allModels := allModelIDs(snap.ID, ids)
		detailByID := map[string]ModelDetail{}
		for _, d := range rawDetails {
			if id := normalizeModelID(snap.ID, d.ID); id != "" {
				d.ID = id
				detailByID[id] = d
			}
		}
		allDetails := make([]ModelDetail, 0, len(detailByID))
		for _, id := range allModels {
			if d, ok := detailByID[id]; ok {
				allDetails = append(allDetails, d)
			}
		}
		isEchoOnly := len(allModels) == 1 && allModels[0] == "echo" && snap.ForceKind != "chat"
		if len(allModels) == 0 || isEchoOnly {
			st.Kind = "service"
			st.Models = allModels
			st.ModelsDetail = nil
			if err := turnOffOwned(snap.ID); err != nil {
				st.ErrorCode = "provider_save_failed"
				if firstErr == nil {
					firstErr = err
				}
			}
			nextStatus[snap.ID] = st
			continue
		}

		st.Kind = "chat"
		st.Models = slices.Clone(allModels)
		st.ModelsDetail = allDetails
		st.ProviderID = BridgeProviderID(snap.ID)
		existing, found := existingByID[st.ProviderID]
		o, ownedByUs := workingOwned[snap.ID]
		ownedMatch := ownedByUs && o.ProviderID == st.ProviderID

		if found && !ownedMatch {
			// id exists and was NOT created by bridge: never hijack it
			st.ErrorCode = "provider_id_conflict"
			nextStatus[snap.ID] = st
			continue
		}

		base := strings.TrimSuffix(snap.BaseURL, "/") + "/v1"
		panelURL := snap.PanelURL
		if panelURL == "" {
			panelURL = mf.PanelBaseURL(snap.BaseURL)
		}
		if !found {
			p := provider.Provider{
				ID: st.ProviderID, Name: bridgeDisplayName(snap), Chat: base, Key: tok,
				BaseAPI: "chat", Models: slices.Clone(models), Off: false, Website: panelURL,
			}
			if err := saveP(p); err != nil {
				st.ErrorCode = "provider_save_failed"
				if firstErr == nil {
					firstErr = err
				}
				nextStatus[snap.ID] = st
				continue
			}
			workingOwned[snap.ID] = ownedItem{ProviderID: st.ProviderID, AutoOff: false}
			stateDirty = true
		} else {
			p := existing
			p.Chat = base
			p.Key = tok
			p.Website = panelURL
			if isLegacyBridgeName(p.Name, snap) {
				p.Name = bridgeDisplayName(snap)
			}
			// user models/Proxy/Routing/Fallback/Off preserved; only restore bridge's own AutoOff
			if o.AutoOff {
				p.Off = false
				o.AutoOff = false
				workingOwned[snap.ID] = o
				stateDirty = true
			}
			if err := saveP(p); err != nil {
				st.ErrorCode = "provider_save_failed"
				if firstErr == nil {
					firstErr = err
				}
			}
		}
		nextStatus[snap.ID] = st
	}

	// owned sidecars that disappeared (dir cleared / switched) also turn off
	for sid := range workingOwned {
		if !present[sid] {
			if err := turnOffOwned(sid); err != nil {
				if firstErr == nil {
					firstErr = err
				}
			}
		}
	}

	if providerDirty {
		provider.Changed()
	}
	if stateDirty {
		if err := saveBridgeState(b.statePath, bridgeState{Owned: workingOwned}); err != nil {
			return err
		}
	}
	b.state = bridgeState{Owned: workingOwned}
	b.status = nextStatus
	return firstErr
}
