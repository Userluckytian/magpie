package sidecarbridge

import (
	"context"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sidecarhost"
)

func TestBridgeDefaultProviderNameDropsSidecarSuffixAndPreservesUserRename(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	srv := modelServer(t, "m1")
	mf := sidecarhost.Manifest{ID: "hermes", Name: "Hermes Pool", ExposeAll: true, Private: map[string]any{}}
	h.put(sidecarhost.Snapshot{ID: "hermes", Name: "Hermes Pool", State: sidecarhost.StateRunning, BaseURL: srv.URL}, mf, "tok-1")
	b := newTestBridge(t, h)
	ctx := context.Background()
	if err := b.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}

	provID := BridgeProviderID("hermes")
	p, _ := findByID(provID)
	if p == nil || p.Name != "Hermes Pool" {
		t.Fatalf("new bridge provider name must be clean plugin name, got %+v", p)
	}

	// Legacy auto-generated name ending with " (Sidecar)" upgrades to clean name
	p.Name = "Hermes Pool (Sidecar)"
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if err := b.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	p2, _ := findByID(provID)
	if p2.Name != "Hermes Pool" {
		t.Fatalf("legacy auto (Sidecar) name must upgrade to plugin name, got %q", p2.Name)
	}

	// User renamed name is preserved
	p2.Name = "My Custom Display"
	if err := provider.Save(*p2); err != nil {
		t.Fatal(err)
	}
	if err := b.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	p3, _ := findByID(provID)
	if p3.Name != "My Custom Display" {
		t.Fatalf("user-customized name must never be overwritten, got %q", p3.Name)
	}
	// Even a user name that happens to end with " (Sidecar)" is not a legacy auto default
	p3.Name = "Custom Label (Sidecar)"
	if err := provider.Save(*p3); err != nil {
		t.Fatal(err)
	}
	if err := b.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	p4, _ := findByID(provID)
	if p4.Name != "Custom Label (Sidecar)" {
		t.Fatalf("user custom name ending in (Sidecar) must not be overwritten, got %q", p4.Name)
	}

	owned := b.OwnedProviderMap()
	if owned["hermes"] != provID {
		t.Fatalf("OwnedProviderMap must map sidecar id to bridge provider id, got %v", owned)
	}
	owned["hermes"] = "mutated"
	again := b.OwnedProviderMap()
	if again["hermes"] != provID {
		t.Fatal("OwnedProviderMap must return a defensive copy")
	}
}

func TestBridgeDefaultNameFallsBackToIDWhenNameEmpty(t *testing.T) {
	isolateProviders(t)
	h := newFakeHost()
	srv := modelServer(t, "m1")
	mf := sidecarhost.Manifest{ID: "hermes", Name: "", ExposeAll: true, Private: map[string]any{}}
	h.put(sidecarhost.Snapshot{ID: "hermes", Name: "", State: sidecarhost.StateRunning, BaseURL: srv.URL}, mf, "tok-1")
	b := newTestBridge(t, h)
	if err := b.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, _ := findByID(BridgeProviderID("hermes"))
	if p == nil || p.Name != "hermes" {
		t.Fatalf("empty plugin name must fall back to id, got %+v", p)
	}
}
