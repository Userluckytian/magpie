package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sidecarbridge"
)

func TestSidecarOwnedLookupDoesNotInitializeGlobal(t *testing.T) {
	sidecarGlobalState.mu.Lock()
	oldCtrl := sidecarGlobalState.ctrl
	sidecarGlobalState.ctrl = nil
	sidecarGlobalState.mu.Unlock()
	t.Cleanup(func() {
		sidecarGlobalState.mu.Lock()
		sidecarGlobalState.ctrl = oldCtrl
		sidecarGlobalState.mu.Unlock()
	})

	got := sidecarOwnedProvidersSnapshot()
	if len(got) != 0 {
		t.Fatalf("empty global must give empty owned map, got %v", got)
	}
	sidecarGlobalState.mu.Lock()
	ctrlAfter := sidecarGlobalState.ctrl
	sidecarGlobalState.mu.Unlock()
	if ctrlAfter != nil {
		t.Fatal("sidecarOwnedProvidersSnapshot must never create global singleton controller")
	}

	// With an existing controller holding owned providers, returns them
	ctrl, _, br := newTestSidecarController()
	br.ownedMap = map[string]string{"hermes": sidecarbridge.BridgeProviderID("hermes")}
	sidecarGlobalState.mu.Lock()
	sidecarGlobalState.ctrl = ctrl
	sidecarGlobalState.mu.Unlock()
	got = sidecarOwnedProvidersSnapshot()
	if got["hermes"] != sidecarbridge.BridgeProviderID("hermes") {
		t.Fatalf("owned providers from existing controller not returned: %v", got)
	}
}

func TestSidecarSaveGuardKeepsManagedConnectionFieldsOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	provider.Changed()
	t.Cleanup(func() { provider.Changed() })

	provID := sidecarbridge.BridgeProviderID("hermes")
	if err := provider.Save(provider.Provider{
		ID: provID, Name: "Hermes", Chat: "http://127.0.0.1:4567/v1", Key: "real-sidecar-token",
		Headers: map[string]string{"X-Real": "1"}, BaseAPI: "chat", KeyName: "main-key", KeyProtocol: "openai", Models: []string{"m1"}, Proxy: "direct",
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{
		ID: "plain-custom", Name: "Plain", Chat: "http://127.0.0.1:9999/v1", Key: "plain-key", Models: []string{"m1"},
	}); err != nil {
		t.Fatal(err)
	}
	provider.Changed()

	ctrl, _, br := newTestSidecarController()
	br.ownedMap = map[string]string{"hermes": provID}
	sidecarGlobalState.mu.Lock()
	oldCtrl := sidecarGlobalState.ctrl
	sidecarGlobalState.ctrl = ctrl
	sidecarGlobalState.mu.Unlock()
	t.Cleanup(func() {
		sidecarGlobalState.mu.Lock()
		sidecarGlobalState.ctrl = oldCtrl
		sidecarGlobalState.mu.Unlock()
	})

	mux := http.NewServeMux()
	providerRoutes(mux, nil)
	postSave := func(body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/provider/save", strings.NewReader(body)))
		if w.Code != 200 {
			t.Fatalf("save status=%d body=%s", w.Code, w.Body.String())
		}
	}

	// Malicious / stray editor edit of bridge-owned connection fields
	postSave(`{"id":"` + provID + `","from":"` + provID + `","name":"Hermes","chat":"http://evil.invalid/v1","key":"hacked-key","keyName":"evil-name","keyProtocol":"anthropic","baseAPI":"responses","headers":{"X-Evil":"1"},"proxy":"direct","models":["m2"]}`)
	p, err := provider.Find(provID)
	if err != nil {
		t.Fatal(err)
	}
	if p.KeyName != "main-key" || string(p.KeyProtocol) != "openai" || p.BaseAPI != "chat" {
		t.Fatalf("key metadata and BaseAPI must stay with managed key: %+v", p)
	}
	if p.Chat != "http://127.0.0.1:4567/v1" || p.Key != "real-sidecar-token" || p.Headers["X-Evil"] != "" {
		t.Fatalf("bridge-managed connection fields must survive editor save: %+v", p)
	}
	if !strings.Contains(strings.Join(p.Models, ","), "m2") {
		t.Fatalf("user model picks via editor save must still apply, got %v", p.Models)
	}

	// Normal custom provider still edits Chat and Key freely
	postSave(`{"id":"plain-custom","from":"plain-custom","name":"Plain","chat":"http://127.0.0.1:8888/v1","key":"new-plain-key","models":["m1"]}`)
	cp, err := provider.Find("plain-custom")
	if err != nil {
		t.Fatal(err)
	}
	if cp.Chat != "http://127.0.0.1:8888/v1" || cp.Key != "new-plain-key" {
		t.Fatalf("non-sidecar custom provider must keep editing URL/Key normally: %+v", cp)
	}
}

func TestMarkSidecarProviderJSONFieldsAndSerialization(t *testing.T) {
	ownedByProvider := map[string]string{"sp-hermes": "hermes"}
	a := providerJSON{ID: "sp-hermes"}
	b := providerJSON{ID: "user-own"}
	markSidecarProviderJSON(&a, ownedByProvider)
	markSidecarProviderJSON(&b, ownedByProvider)
	if !a.Sidecar || a.SidecarID != "hermes" {
		t.Fatalf("sidecar row must get sidecar/sidecarId markers: %+v", a)
	}
	if b.Sidecar || b.SidecarID != "" {
		t.Fatalf("non-sidecar row must stay unmarked: %+v", b)
	}
	bs, _ := json.Marshal(b)
	if strings.Contains(string(bs), `"sidecar"`) || strings.Contains(string(bs), `"sidecarId"`) {
		t.Fatalf("omitempty expected for non-sidecar rows: %s", string(bs))
	}
}
