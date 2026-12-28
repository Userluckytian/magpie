package sidecarhost

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeManifestFixture(t *testing.T, dir, content string, entry string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "provider.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if entry != "" {
		ep := filepath.Join(dir, filepath.FromSlash(entry))
		if err := os.MkdirAll(filepath.Dir(ep), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ep, []byte("MZ-fake"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadManifestDefaultsAndBOM(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mmxproxy")
	content := "\xef\xbb\xbf{\n" +
		`"id":"mmxproxy","name":"MiniMax","version":"1.4.0","api_version":1,` +
		`"entry":"bin/mmxproxy-provider.exe","provider_private_configs":{` +
		`"panel_port":11455,"require_ports":[11455,28000],"command":"app/svc.exe","panel":"sidecar"}` +
		`}` + "\n"
	writeManifestFixture(t, dir, content, "bin/mmxproxy-provider.exe")

	m, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if !m.ExposeAll {
		t.Fatal("missing expose_all must default to true")
	}
	if m.Dir == "" || !filepath.IsAbs(m.Dir) {
		t.Fatalf("manifest Dir must be absolute, got %q", m.Dir)
	}
	wantEntry := filepath.Join(m.Dir, "bin", "mmxproxy-provider.exe")
	if got := m.EntryPath(); got != wantEntry {
		t.Fatalf("EntryPath() = %q, want %q", got, wantEntry)
	}
	if got, want := PrivatePorts(m), []int{11455, 28000}; !reflect.DeepEqual(got, want) {
		t.Fatalf("PrivatePorts = %v, want %v", got, want)
	}
	if !IsLauncher(m) {
		t.Fatal("command non-empty must mark launcher sidecar")
	}
	if m.Name != "MiniMax" || m.Version != "1.4.0" || len(m.ExposedModels) != 0 {
		t.Fatalf("unexpected metadata: %+v", m)
	}
}

func TestLoadManifestExposeAllFalseAndPanelURL(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "popcraft2api")
	content := `{"id":"popcraft2api","name":"Pop","api_version":1,"entry":"sidecar-launcher.exe","expose_all":false,"exposed_models":["m1","m2"],"provider_private_configs":{"command":"app/pop.exe","panel":"sidecar","panel_url":"http://127.0.0.1:28000/"}}`
	writeManifestFixture(t, dir, content, "sidecar-launcher.exe")

	m, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.ExposeAll {
		t.Fatal("expose_all:false must be false")
	}
	if !reflect.DeepEqual(m.ExposedModels, []string{"m1", "m2"}) {
		t.Fatalf("ExposedModels = %v", m.ExposedModels)
	}
	if got := m.PanelBaseURL("http://127.0.0.1:59001"); got != "http://127.0.0.1:28000/" {
		t.Fatalf("panel_url must win: got %q", got)
	}
}

func TestPrivatePortsIncludesPanelURLPort(t *testing.T) {
	m := Manifest{Private: map[string]any{
		"panel_port":    float64(11455),
		"panel_url":     "http://127.0.0.1:28000/",
		"require_ports": []any{float64(28001), float64(11455)},
	}}
	if got, want := PrivatePorts(m), []int{11455, 28000, 28001}; !reflect.DeepEqual(got, want) {
		t.Fatalf("PrivatePorts with panel_url = %v, want %v", got, want)
	}
	// non-loopback panel_url port must not be treated as a local precheck port
	m2 := Manifest{Private: map[string]any{"panel_url": "http://192.168.1.50:28000/"}}
	if got := PrivatePorts(m2); len(got) != 0 {
		t.Fatalf("non-loopback panel_url must not contribute local port: %v", got)
	}
}

func TestPanelURLWithoutExplicitPortRejected(t *testing.T) {
	m := Manifest{Private: map[string]any{"panel_url": "http://127.0.0.1/"}}
	if got := m.PanelBaseURL(""); got != "" {
		t.Fatalf("panel_url without explicit port must be rejected (port 1..65535 explicit), got %q", got)
	}
}

func TestPanelBaseURLRules(t *testing.T) {
	for _, tc := range []struct {
		name        string
		private     map[string]any
		runningBase string
		want        string
	}{
		{"sidecar running", map[string]any{"panel": "sidecar"}, "http://127.0.0.1:58123", "http://127.0.0.1:58123/"},
		{"sidecar not running", map[string]any{"panel": "sidecar"}, "", ""},
		{"fixed panel_port", map[string]any{"panel_port": float64(11455)}, "http://127.0.0.1:58123", "http://127.0.0.1:11455/"},
		{"fixed panel_port localhost", map[string]any{"panel_port": float64(11457)}, "", "http://127.0.0.1:11457/"},
		{"sidecar beats panel_port when running", map[string]any{"panel": "sidecar", "panel_port": float64(11455)}, "http://127.0.0.1:58123", "http://127.0.0.1:58123/"},
		{"no panel", map[string]any{}, "http://127.0.0.1:58123", ""},
		{"non-loopback panel_url rejected without fallback", map[string]any{"panel_url": "http://192.168.1.50:28000/", "panel": "sidecar"}, "http://127.0.0.1:58123", ""},
		{"https panel_url rejected", map[string]any{"panel_url": "https://127.0.0.1:28000/"}, "", ""},
		{"panel_url with credentials rejected", map[string]any{"panel_url": "http://user:pw@127.0.0.1:28000/"}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Manifest{Private: tc.private}
			if got := m.PanelBaseURL(tc.runningBase); got != tc.want {
				t.Fatalf("PanelBaseURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoadManifestRejectsInvalid(t *testing.T) {
	base := t.TempDir()
	for _, tc := range []struct {
		name    string
		dirName string
		content string
		entry   string
	}{
		{"id mismatch", "buddyhub", `{"id":"other","api_version":1,"entry":"p.exe"}`, "p.exe"},
		{"api_version 2", "v2", `{"id":"v2","api_version":2,"entry":"p.exe"}`, "p.exe"},
		{"api_version missing", "v0", `{"id":"v0","entry":"p.exe"}`, "p.exe"},
		{"entry parent escape", "esc", `{"id":"esc","api_version":1,"entry":"../evil.exe"}`, ""},
		{"entry abs path", "abse", `{"id":"abse","api_version":1,"entry":"C:/Windows/System32/cmd.exe"}`, ""},
		{"entry missing file", "nofile", `{"id":"nofile","api_version":1,"entry":"missing.exe"}`, ""},
		{"corrupt json", "badjson", `{not-json`, "p.exe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(base, tc.dirName)
			writeManifestFixture(t, dir, tc.content, tc.entry)
			if _, err := LoadManifest(dir); err == nil {
				t.Fatalf("LoadManifest(%s) must fail", tc.content)
			}
		})
	}
	if _, err := LoadManifest(filepath.Join(base, "still-missing")); err == nil {
		t.Fatal("non-existent dir must fail")
	}
}
