package sidecarhost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// LoadManifest reads and validates provider.json of plugin directory dir.
// A UTF-8 BOM on read is stripped; missing expose_all defaults to true.
func LoadManifest(dir string) (Manifest, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Manifest{}, fmt.Errorf("manifest dir: %w", err)
	}
	abs = filepath.Clean(abs)
	b, err := os.ReadFile(filepath.Join(abs, "provider.json"))
	if err != nil {
		return Manifest{}, fmt.Errorf("read provider.json: %w", err)
	}
	return parseManifest(abs, b)
}

// parseManifest validates provider.json bytes against its directory before
// anything is written or loaded.
func parseManifest(abs string, b []byte) (Manifest, error) {
	baseDir := filepath.Base(abs)
	b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	var raw struct {
		ID            string         `json:"id"`
		Name          string         `json:"name"`
		Version       string         `json:"version"`
		APIVersion    int            `json:"api_version"`
		Entry         string         `json:"entry"`
		ExposeAll     *bool          `json:"expose_all"`
		ExposedModels []string       `json:"exposed_models"`
		Private       map[string]any `json:"provider_private_configs"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return Manifest{}, fmt.Errorf("parse provider.json: %w", err)
	}
	if raw.APIVersion != 1 {
		return Manifest{}, fmt.Errorf("provider.json api_version must be 1, got %d", raw.APIVersion)
	}
	if raw.ID == "" || raw.ID != baseDir {
		return Manifest{}, fmt.Errorf("provider.json id %q must equal directory name %q", raw.ID, baseDir)
	}
	entry := filepath.FromSlash(raw.Entry)
	if entry == "" || filepath.VolumeName(entry) != "" || !filepath.IsLocal(entry) {
		return Manifest{}, fmt.Errorf("unsafe or empty entry %q", raw.Entry)
	}
	full := filepath.Join(abs, entry)
	st, err := os.Stat(full)
	if err != nil {
		return Manifest{}, fmt.Errorf("entry file: %w", err)
	}
	if st.IsDir() {
		return Manifest{}, fmt.Errorf("entry %q is a directory", raw.Entry)
	}
	exposeAll := true
	if raw.ExposeAll != nil {
		exposeAll = *raw.ExposeAll
	}
	name := raw.Name
	if name == "" {
		name = raw.ID
	}
	private := raw.Private
	if private == nil {
		private = map[string]any{}
	}
	return Manifest{
		Dir: abs, ID: raw.ID, Name: name, Version: raw.Version, APIVersion: raw.APIVersion,
		Entry: entry, ExposeAll: exposeAll, ExposedModels: raw.ExposedModels, Private: private,
	}, nil
}

// EntryPath is the absolute path of the entry executable.
func (m Manifest) EntryPath() string {
	return filepath.Join(m.Dir, m.Entry)
}

func (m Manifest) PrivateString(key string) string {
	s, _ := m.Private[key].(string)
	return s
}

// PanelBaseURL returns the loopback base URL (with trailing slash) of the
// plugin's management page, or "" when none is configured or a configured
// panel_url is unsafe/non-loopback (in which case it never falls back).
func (m Manifest) PanelBaseURL(runningBase string) string {
	if raw, ok := m.Private["panel_url"].(string); ok && strings.TrimSpace(raw) != "" {
		return normalizeLoopbackRoot(raw)
	}
	if m.PrivateString("panel") == "sidecar" {
		if rb := normalizeLoopbackRoot(runningBase); rb != "" {
			return rb
		}
	}
	if p := portInt(m.Private["panel_port"]); p > 0 {
		return "http://127.0.0.1:" + strconv.Itoa(p) + "/"
	}
	return ""
}

// IsSafeLoopbackURL reports whether raw is an http URL on 127.0.0.1,
// localhost or ::1 with a valid port, no userinfo and no injection chars.
func IsSafeLoopbackURL(raw string) bool {
	return normalizeLoopbackRoot(raw) != ""
}

func normalizeLoopbackRoot(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, "\"'<> \t\r\n") {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Fragment != "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return ""
	}
	ps := u.Port()
	if ps == "" {
		return "" // panel/loopback URLs must carry an explicit port (1..65535)
	}
	p, err := strconv.Atoi(ps)
	if err != nil || p < 1 || p > 65535 {
		return ""
	}
	if u.Path == "" {
		u.Path = "/"
	} else if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	return u.String()
}

func portInt(v any) int {
	var n int64
	switch x := v.(type) {
	case float64:
		if x != math.Trunc(x) || x < 1 || x > 65535 {
			return 0
		}
		n = int64(x)
	case int:
		n = int64(x)
	case int64:
		n = x
	case json.Number:
		i, err := x.Int64()
		if err != nil {
			return 0
		}
		n = i
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return 0
		}
		n = int64(i)
	default:
		return 0
	}
	if n < 1 || n > 65535 {
		return 0
	}
	return int(n)
}

// PrivatePorts lists fixed loopback ports claimed by panel_port or
// require_ports, deduplicated and ascending.
func PrivatePorts(m Manifest) []int {
	seen := map[int]bool{}
	add := func(v any) {
		if p := portInt(v); p > 0 {
			seen[p] = true
		}
	}
	add(m.Private["panel_port"])
	if raw, ok := m.Private["panel_url"].(string); ok && strings.TrimSpace(raw) != "" {
		if norm := normalizeLoopbackRoot(raw); norm != "" {
			if u, err := url.Parse(norm); err == nil {
				add(u.Port())
			}
		}
	}
	switch list := m.Private["require_ports"].(type) {
	case []any:
		for _, v := range list {
			add(v)
		}
	case []int:
		for _, v := range list {
			add(v)
		}
	}
	out := make([]int, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Ints(out)
	return out
}

// IsLauncher reports whether private config command marks a
// sidecar-launcher wrapper around an independent service.
func IsLauncher(m Manifest) bool {
	s, _ := m.Private["command"].(string)
	return strings.TrimSpace(s) != ""
}
