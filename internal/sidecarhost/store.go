package sidecarhost

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var ErrReadOnlyDir = errors.New("sidecar: provider.json directory is read-only")

// LoadConfig loads sidecar.json from path. A missing file is a fresh default
// config; an unreadable or unparsable existing file returns an error so the
// caller treats state as unknown rather than overwriting it.
func LoadConfig(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Config{PluginsDir: "", Plugins: map[string]PluginSetting{}}, nil
		}
		return Config{}, fmt.Errorf("read sidecar config: %w", err)
	}
	b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse sidecar config: %w", err)
	}
	if cfg.Plugins == nil {
		cfg.Plugins = map[string]PluginSetting{}
	}
	return cfg, nil
}

// SaveConfig writes cfg atomically as UTF-8 JSON without a BOM.
func SaveConfig(path string, cfg Config) error {
	if cfg.Plugins == nil {
		cfg.Plugins = map[string]PluginSetting{}
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(b, '\n'), 0o600)
}

// SavePrivateConfig replaces only provider_private_configs in dir's
// provider.json after a backup, writing UTF-8 without a BOM. Program Files
// and any directory under readOnlyRoots are refused with ErrReadOnlyDir.
// PrivateConfigEditable reports whether dir's provider.json may be written by
// SavePrivateConfig under the exact same Program Files / readOnlyRoots rules.
func PrivateConfigEditable(dir string, readOnlyRoots []string) bool {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	abs = filepath.Clean(abs)
	if isProgramFilesPath(abs) {
		return false
	}
	target := filepath.Join(abs, "provider.json")
	for _, root := range readOnlyRoots {
		if root == "" {
			continue
		}
		rabs, err := filepath.Abs(root)
		if err == nil && pathWithin(rabs, target) {
			return false
		}
	}
	return true
}

// SaveConfigJSON validates and writes a full edited provider.json (the
// opencode2api-style Edit dialog). It refuses Program Files / readOnlyRoots
// with ErrReadOnlyDir, validates id/entry/api_version against dir before
// writing, backs up the previous file and never adds a UTF-8 BOM.
func SaveConfigJSON(dir, content string, readOnlyRoots []string) error {
	if !PrivateConfigEditable(dir, readOnlyRoots) {
		return ErrReadOnlyDir
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	data := bytes.TrimPrefix([]byte(content), []byte{0xef, 0xbb, 0xbf})
	if len(bytes.TrimSpace(data)) == 0 {
		return errors.New("provider.json is empty")
	}
	if _, err := parseManifest(abs, data); err != nil {
		return fmt.Errorf("provider.json invalid: %w", err)
	}
	target := filepath.Join(abs, "provider.json")
	b, err := os.ReadFile(target)
	if err != nil {
		return fmt.Errorf("read provider.json: %w", err)
	}
	if err := writeAtomic(target+".bak-sidecar", b, 0o600); err != nil {
		return fmt.Errorf("write provider.json backup: %w", err)
	}
	return writeAtomic(target, data, 0o600)
}

func SavePrivateConfig(dir string, private map[string]any, readOnlyRoots []string) error {
	if !PrivateConfigEditable(dir, readOnlyRoots) {
		return ErrReadOnlyDir
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	target := filepath.Join(abs, "provider.json")

	b, err := os.ReadFile(target)
	if err != nil {
		return fmt.Errorf("read provider.json: %w", err)
	}
	cleanB := bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	var doc map[string]any
	if err := json.Unmarshal(cleanB, &doc); err != nil {
		return fmt.Errorf("parse provider.json: %w", err)
	}
	if doc == nil {
		return errors.New("provider.json is not a JSON object")
	}
	if private == nil {
		private = map[string]any{}
	}
	doc["provider_private_configs"] = private
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')

	bak := target + ".bak-sidecar"
	if err := writeAtomic(bak, b, 0o600); err != nil {
		return fmt.Errorf("write provider.json backup: %w", err)
	}
	return writeAtomic(target, out, 0o600)
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".sidecar-tmp-*")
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
	if err := tmp.Chmod(mode); err != nil {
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

func pathWithin(rootAbs, targetAbs string) bool {
	rel, err := filepath.Rel(filepath.Clean(rootAbs), filepath.Clean(targetAbs))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

func isProgramFilesPath(abs string) bool {
	for _, seg := range strings.FieldsFunc(filepath.Clean(abs), func(r rune) bool { return r == '/' || r == '\\' }) {
		if strings.EqualFold(seg, "Program Files") || strings.EqualFold(seg, "Program Files (x86)") {
			return true
		}
	}
	return false
}
