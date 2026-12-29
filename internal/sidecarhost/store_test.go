package sidecarhost

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfigLoadSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "nested", "sidecar.json")

	cfg, err := LoadConfig(p)
	if err != nil {
		t.Fatalf("absent config must load defaults without error: %v", err)
	}
	if cfg.PluginsDir != "" || cfg.Plugins == nil {
		t.Fatalf("default config must have empty PluginsDir and non-nil Plugins map: %+v", cfg)
	}

	cfg.PluginsDir = dir
	cfg.Plugins["hermes"] = PluginSetting{EnabledByUser: true}
	if err := SaveConfig(p, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}) {
		t.Fatal("saved sidecar.json must be UTF-8 without BOM")
	}
	got, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.PluginsDir != cfg.PluginsDir || !got.Plugins["hermes"].EnabledByUser {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}

func TestLoadConfigCorruptKeepsFileAndReturnsError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sidecar.json")
	bad := []byte("{broken json")
	if err := os.WriteFile(p, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(p); err == nil {
		t.Fatal("corrupt existing config must return error (unknown, not empty)")
	}
	after, _ := os.ReadFile(p)
	if !bytes.Equal(after, bad) {
		t.Fatal("failed read must never overwrite existing file")
	}
}

func TestSavePrivateConfigMergesAndBacksUp(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hermes")
	orig := `{"id":"hermes","name":"Hermes","version":"1.0.0","api_version":1,"entry":"hermes-provider.exe","expose_all":false,"exposed_models":["m1"],"provider_private_configs":{"panel":"sidecar","client_id":"abc"}}` + "\n"
	writeManifestFixture(t, dir, orig, "hermes-provider.exe")

	if err := SavePrivateConfig(dir, map[string]any{"client_id": "new-id", "request_timeout_seconds": float64(42)}, nil); err != nil {
		t.Fatalf("SavePrivateConfig: %v", err)
	}
	m, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Private["client_id"] != "new-id" || m.Private["panel"] != nil {
		// private map is replaced as a whole so keys removed in the editor stay deleted;
		// top-level manifest keys (panel was inside private) are the only thing allowed to change.
		t.Fatalf("private replacement failed: %v", m.Private)
	}
	if !m.ExposeAll == false || len(m.ExposedModels) != 1 || m.ExposedModels[0] != "m1" || m.Entry != "hermes-provider.exe" || m.Name != "Hermes" {
		t.Fatalf("non-private manifest fields changed: %+v", m)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "provider.json"))
	if bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}) {
		t.Fatal("written provider.json must have no BOM")
	}
	bak, err := os.ReadFile(filepath.Join(dir, "provider.json.bak-sidecar"))
	if err != nil || string(bak) != orig {
		t.Fatalf("backup must hold prior content: err=%v", err)
	}
}

func TestSaveConfigJSONValidatesFullDocumentAndBacksUp(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hermes")
	orig := `{"id":"hermes","name":"Hermes","version":"1.0.0","api_version":1,"entry":"hermes-provider.exe","expose_all":false,"exposed_models":["m1"],"provider_private_configs":{"panel":"sidecar","client_id":"abc"}}` + "\n"
	writeManifestFixture(t, dir, orig, "hermes-provider.exe")

	edited := `{"id":"hermes","name":"Renamed","version":"2.0.0","api_version":1,"entry":"hermes-provider.exe","expose_all":true,"provider_private_configs":{"client_id":"new"}}` + "\n"
	if err := SaveConfigJSON(dir, edited, nil); err != nil {
		t.Fatalf("SaveConfigJSON: %v", err)
	}
	m, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "Renamed" || m.Version != "2.0.0" || !m.ExposeAll || len(m.ExposedModels) != 0 || m.Private["client_id"] != "new" {
		t.Fatalf("full edit did not reload manifest: %+v", m)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "provider.json"))
	if bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}) {
		t.Fatal("written provider.json must have no BOM")
	}
	bak, err := os.ReadFile(filepath.Join(dir, "provider.json.bak-sidecar"))
	if err != nil || string(bak) != orig {
		t.Fatalf("backup must hold prior content: err=%v", err)
	}

	// Invalid id, entry traversal and api_version are rejected before any write.
	for name, bad := range map[string]string{
		"wrong id":     `{"id":"other","name":"X","api_version":1,"entry":"hermes-provider.exe"}`,
		"unsafe entry": `{"id":"hermes","name":"X","api_version":1,"entry":"../outside.exe"}`,
		"missing file": `{"id":"hermes","name":"X","api_version":1,"entry":"missing.exe"}`,
		"api version":  `{"id":"hermes","name":"X","api_version":2,"entry":"hermes-provider.exe"}`,
	} {
		if err := SaveConfigJSON(dir, bad, nil); err == nil {
			t.Fatalf("%s: invalid provider.json must be rejected", name)
		}
		got, _ := os.ReadFile(filepath.Join(dir, "provider.json"))
		if string(got) != edited {
			t.Fatalf("%s: rejected save must leave file unchanged", name)
		}
	}

	// Program Files is refused before validation/read.
	pf := filepath.Join(t.TempDir(), "Program Files", "hermes")
	if err := SaveConfigJSON(pf, edited, nil); !errors.Is(err, ErrReadOnlyDir) {
		t.Fatalf("Program Files must return ErrReadOnlyDir, got %v", err)
	}
}

func TestSavePrivateConfigRejectsProgramFilesAndCorrupt(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Program Files", "opencode2api", "bin", "providers")
	dir := filepath.Join(root, "hermes")
	orig := `{"id":"hermes","api_version":1,"entry":"p.exe","provider_private_configs":{"client_id":"keep"}}`
	writeManifestFixture(t, dir, orig, "p.exe")

	err := SavePrivateConfig(dir, map[string]any{"client_id": "change"}, nil)
	if !errors.Is(err, ErrReadOnlyDir) {
		t.Fatalf("Program Files path must return ErrReadOnlyDir, got %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "provider.json"))
	if string(b) != orig {
		t.Fatal("rejected Program Files write must not touch file")
	}

	// Explicit readOnlyRoots also works outside Program Files
	customRoot := filepath.Join(t.TempDir(), "readonly")
	cdir := filepath.Join(customRoot, "hermes")
	writeManifestFixture(t, cdir, orig, "p.exe")
	if err := SavePrivateConfig(cdir, map[string]any{"client_id": "x"}, []string{customRoot}); !errors.Is(err, ErrReadOnlyDir) {
		t.Fatalf("readOnlyRoots must refuse write, got %v", err)
	}

	// Corrupt existing provider.json is left untouched
	bdir := filepath.Join(t.TempDir(), "corrupt", "hermes")
	if err := os.MkdirAll(bdir, 0o755); err != nil {
		t.Fatal(err)
	}
	bad := []byte("{corrupt provider json")
	bf := filepath.Join(bdir, "provider.json")
	if err := os.WriteFile(bf, bad, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SavePrivateConfig(bdir, map[string]any{"a": 1}, nil); err == nil {
		t.Fatal("corrupt provider.json must fail save")
	}
	after, _ := os.ReadFile(bf)
	if !bytes.Equal(after, bad) {
		t.Fatal("corrupt provider.json must be left unchanged")
	}
}

func TestPrivateConfigEditableMatchesSaveRefusal(t *testing.T) {
	tmp := t.TempDir()
	pfDir := filepath.Join(tmp, "Program Files", "vendors", "plug")
	roRoot := filepath.Join(tmp, "locked-root")
	roDir := filepath.Join(roRoot, "plug")
	okDir := filepath.Join(tmp, "normal", "plug")
	roots := []string{roRoot}

	if PrivateConfigEditable(pfDir, roots) {
		t.Fatal("Program Files directory must not be config editable")
	}
	if err := SavePrivateConfig(pfDir, map[string]any{}, roots); !errors.Is(err, ErrReadOnlyDir) {
		t.Fatalf("SavePrivateConfig must refuse Program Files with ErrReadOnlyDir, got %v", err)
	}
	if PrivateConfigEditable(roDir, roots) {
		t.Fatal("directory under readOnlyRoots must not be config editable")
	}
	if err := SavePrivateConfig(roDir, map[string]any{}, roots); !errors.Is(err, ErrReadOnlyDir) {
		t.Fatalf("SavePrivateConfig must refuse readOnlyRoots with ErrReadOnlyDir, got %v", err)
	}
	if !PrivateConfigEditable(okDir, roots) {
		t.Fatal("normal directory outside read-only roots must be config editable")
	}

	// Manager.ConfigEditable follows the exact same rule via ReadOnlyRoots
	plugDir := filepath.Join(roRoot, "hermes")
	if err := os.MkdirAll(plugDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugDir, "plug.exe"), []byte("MZ"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plugDir, "provider.json"), []byte(`{"id":"hermes","api_version":1,"entry":"plug.exe"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(Deps{ConfigPath: filepath.Join(tmp, "cfg", "sidecar.json"), ScanInterval: 0, ReadOnlyRoots: roots})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = mgr.Close(ctx)
	}()
	if err := mgr.SetDir(context.Background(), filepath.Join(roRoot)); err != nil {
		t.Fatal(err)
	}
	if mgr.ConfigEditable("hermes") {
		t.Fatal("Manager.ConfigEditable must be false for plugin under readOnlyRoots")
	}
}
