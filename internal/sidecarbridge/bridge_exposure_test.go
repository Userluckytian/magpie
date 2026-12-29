package sidecarbridge

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sidecarhost"
)

func TestBridgeSetModelExposurePreservesFieldsAndSurvivesRotation(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	s1 := modelServer(t, "m1", "m2", "m3")
	s2 := modelServer(t, "m1", "m2", "m3")

	mf := sidecarhost.Manifest{ID: "hermes", Name: "Hermes", ExposeAll: true, Private: map[string]any{"panel": "sidecar"}}
	h.put(sidecarhost.Snapshot{ID: "hermes", Name: "Hermes", State: sidecarhost.StateRunning, BaseURL: s1.URL, PanelURL: s1.URL + "/"}, mf, "tok-1")
	b := newTestBridge(t, h)
	ctx := context.Background()
	if err := b.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got := b.ExposedModelsFor("hermes"); len(got) != 3 {
		t.Fatalf("initial exposed models want 3, got %v", got)
	}

	provID := BridgeProviderID("hermes")
	p, _ := findByID(provID)
	p.Proxy = "direct"
	p.Headers = map[string]string{"X-Test": "yes"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}

	exp, err := b.SetModelExposure("hermes", []string{"m2", "m2", " m1 "}, false, nil)
	if err != nil {
		t.Fatalf("SetModelExposure failed: %v", err)
	}
	if len(exp) != 2 || len(b.ExposedModelsFor("hermes")) != 2 {
		t.Fatalf("expected 2 exposed models, got exp=%v all=%v", exp, b.ExposedModelsFor("hermes"))
	}
	p2, _ := findByID(provID)
	if p2.Proxy != "direct" || p2.Headers["X-Test"] != "yes" || p2.Chat != s1.URL+"/v1" || p2.Key != "tok-1" {
		t.Fatalf("non-model fields must stay intact after exposure save: %+v", p2)
	}

	// Rotation of port & token must keep user exposure picks
	h.put(sidecarhost.Snapshot{ID: "hermes", Name: "Hermes", State: sidecarhost.StateRunning, BaseURL: s2.URL, PanelURL: s2.URL + "/"}, mf, "tok-2")
	if err := b.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	p3, _ := findByID(provID)
	if p3.Chat != s2.URL+"/v1" || p3.Key != "tok-2" || p3.Proxy != "direct" {
		t.Fatalf("reconcile must still rotate Chat/Key and keep Proxy: %+v", p3)
	}
	got := b.ExposedModelsFor("hermes")
	slices.Sort(got)
	if !slices.Equal(got, []string{"m1", "m2"}) {
		t.Fatalf("user exposure picks must survive token/port rotation, got %v", got)
	}
}

func TestBridgeModelExposureSelectNoneKeepsProcessChatAndOffUntouched(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	srv := modelServer(t, "m1", "m2")
	mf := sidecarhost.Manifest{ID: "hermes", Name: "Hermes", ExposeAll: true, Private: map[string]any{"panel": "sidecar"}}
	h.put(sidecarhost.Snapshot{ID: "hermes", Name: "Hermes", State: sidecarhost.StateRunning, BaseURL: srv.URL, PanelURL: srv.URL + "/"}, mf, "tok-1")
	b := newTestBridge(t, h)
	ctx := context.Background()
	if err := b.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}

	exp, err := b.SetModelExposure("hermes", []string{}, true, nil)
	if err != nil {
		t.Fatalf("select-none exposure save failed: %v", err)
	}
	if len(exp) != 0 || len(b.ExposedModelsFor("hermes")) != 0 {
		t.Fatalf("select none must expose 0 models, got %v", exp)
	}
	provID := BridgeProviderID("hermes")
	p, _ := findByID(provID)
	if !p.NoModels {
		t.Fatalf("select none must set NoModels=true on provider: %+v", p)
	}

	// Bridge reconcile afterwards must NOT reclassify as service or turn provider off
	if err := b.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if st := b.Status("hermes"); st.Kind != "chat" {
		t.Fatalf("user selecting 0 models must not change bridge kind to service, got %+v", st)
	}
	p2, _ := findByID(provID)
	if p2.Off {
		t.Fatalf("bridge must not set Off on provider when user selects 0 models (NoModels handles serving): %+v", p2)
	}
	snaps := h.List()
	if len(snaps) != 1 || snaps[0].State != sidecarhost.StateRunning {
		t.Fatalf("sidecar process state must stay running: %+v", snaps)
	}
}

func TestBridgeSetModelExposureRejectsUnownedProvider(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	b := newTestBridge(t, h)

	provID := BridgeProviderID("stranger")
	userP := provider.Provider{ID: provID, Name: "User Own Row", Chat: "http://127.0.0.1:9/v1", Key: "user-k", Models: []string{"only-mine"}}
	if err := provider.Save(userP); err != nil {
		t.Fatal(err)
	}

	if _, err := b.SetModelExposure("stranger", []string{"m1"}, false, nil); !errors.Is(err, ErrNotOwned) {
		t.Fatalf("unowned provider exposure save must return ErrNotOwned, got %v", err)
	}
	got, _ := findByID(provID)
	if got == nil || !slices.Equal(got.Models, []string{"only-mine"}) || got.Chat != "http://127.0.0.1:9/v1" {
		t.Fatalf("unowned provider must stay untouched: %+v", got)
	}
	if got := b.ExposedModelsFor("stranger"); len(got) != 0 {
		t.Fatalf("unowned sidecar has no exposed bridge models, got %v", got)
	}
}

func TestBridgeSetModelExposureMatchAndClearsConflictingFlags(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	srv := modelServer(t, "m1", "m2", "m3")
	mf := sidecarhost.Manifest{ID: "p", Name: "P", ExposeAll: true, Private: map[string]any{}}
	h.put(sidecarhost.Snapshot{ID: "p", Name: "P", State: sidecarhost.StateRunning, BaseURL: srv.URL}, mf, "tok")
	b := newTestBridge(t, h)
	ctx := context.Background()
	if err := b.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}

	provID := BridgeProviderID("p")
	p, _ := findByID(provID)
	p.FreeOnly = true
	p.BestInFamily = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}

	if _, err := b.SetModelExposure("p", []string{"m1"}, false, []string{"m3*"}); err != nil {
		t.Fatal(err)
	}
	got := b.ExposedModelsFor("p")
	slices.Sort(got)
	if !slices.Equal(got, []string{"m1", "m3"}) {
		t.Fatalf("Models + Match union expected [m1 m3], got %v", got)
	}
	if nm, m := b.ModelExposureFlags("p"); nm || !slices.Equal(m, []string{"m3*"}) {
		t.Fatalf("ModelExposureFlags after save got noModels=%v match=%v", nm, m)
	}
	p2, _ := findByID(provID)
	if p2.FreeOnly || p2.BestInFamily {
		t.Fatalf("explicit exposure picks must clear FreeOnly/BestInFamily: %+v", p2)
	}
}

func TestBridgeExposureListsAllPluginModelsButDefaultsToWhitelist(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	srv := modelServer(t, "m1", "m2", "hermes/m3")
	mf := sidecarhost.Manifest{ID: "hermes", Name: "Hermes", ExposeAll: false, ExposedModels: []string{"m1"}, Private: map[string]any{"panel": "sidecar"}}
	h.put(sidecarhost.Snapshot{ID: "hermes", Name: "Hermes", State: sidecarhost.StateRunning, BaseURL: srv.URL, PanelURL: srv.URL + "/"}, mf, "tok-1")
	b := newTestBridge(t, h)
	ctx := context.Background()
	if err := b.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}

	st := b.Status("hermes")
	if st.Kind != "chat" {
		t.Fatalf("plugin with models must stay chat, got %+v", st)
	}
	if !slices.Equal(st.Models, []string{"m1", "m2", "m3"}) {
		t.Fatalf("exposure dialog must receive every plugin model, got %v", st.Models)
	}
	provID := BridgeProviderID("hermes")
	p, ok := findByID(provID)
	if !ok || !slices.Equal(p.Models, []string{"m1"}) {
		t.Fatalf("new bridge provider must default to the plugin whitelist picks [m1], got %+v (found=%v)", p, ok)
	}
	if got := b.ExposedModelsFor("hermes"); !slices.Equal(got, []string{"m1"}) {
		t.Fatalf("only checked/default models may be exposed to magpie initially, got %v", got)
	}

	exp, err := b.SetModelExposure("hermes", []string{"m2", "m3"}, false, nil)
	if err != nil {
		t.Fatalf("user must be able to expose plugin models outside provider.json whitelist: %v", err)
	}
	if !slices.Equal(exp, []string{"m2", "m3"}) {
		t.Fatalf("saved exposure must reflect the newly checked plugin models, got %v", exp)
	}
	p2, _ := findByID(provID)
	if !slices.Equal(p2.Models, []string{"m2", "m3"}) {
		t.Fatalf("provider picks must hold the user's full-model selections, got %v", p2.Models)
	}
}
