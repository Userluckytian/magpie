package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The opencode2api config holds plaintext API keys, so the Providers page's
// own discovery passes it by; the picker reads it with keys masked and clears
// Keys, and the source file is never modified.
func TestOpenCode2APIWaitsForPickerAndMasksKeys(t *testing.T) {
	sandboxHome(t)
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfgDir, "opencode2api-manager", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"providers":[{"id":"st","name":"Sense Relay","enabled":true,"type":"custom","params":{"base_url":"https://api.sense.example/v1","api_keys":["sk-secret-one","sk-secret-two"],"allowed_models":["m1"],"protocol":"openai","key_strategy":"round_robin"}}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	importAppsRoutes(mux)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/importapps/discovery", nil))
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("discovery read opencode2api: %s", w.Body)
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/importapps", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("picker: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "sk-secret-") {
		t.Fatal("the picker was sent opencode2api's plaintext keys")
	}
	var sources []provider.AppSource
	if err := json.Unmarshal(w.Body.Bytes(), &sources); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range sources {
		if s.ID != "opencode2api" {
			continue
		}
		if !s.Found || s.Error != "" {
			t.Fatalf("opencode2api source: found=%v err=%q", s.Found, s.Error)
		}
		for _, it := range s.Items {
			if it.Ref != "custom/st" {
				continue
			}
			found = true
			if it.Skip != "" || it.Provider.Key == "" || len(it.Provider.Keys) != 0 {
				t.Fatalf("picker item keys: %+v", it)
			}
			if it.Provider.Chat != "https://api.sense.example/v1" || it.Provider.BaseAPI != "chat" || it.Provider.Routing != "rotate" {
				t.Fatalf("picker item mapping: %+v", it.Provider)
			}
		}
	}
	if !found {
		t.Fatalf("picker has no opencode2api custom provider: %s", w.Body)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != body {
		t.Fatal("opencode2api config.json must not be modified by reading it")
	}
}
