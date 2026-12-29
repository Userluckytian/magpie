// Package sidecarhost manages external provider-serve plugin processes as
// magpie's third kind of plugin (separate from pluginrt built-ins and the
// OpenCode/Bun plugin host).
package sidecarhost

import "time"

const (
	StateStopped    = "stopped"
	StateStarting   = "starting"
	StateRunning    = "running"
	StateNeedConfig = "need_config"
	StateConflict   = "conflict"
	StateError      = "error"
)

// Manifest is provider.json as sidecarhost reads it. Private is the opaque
// provider_private_configs map that plugins read and watch themselves.
type Manifest struct {
	Dir           string         `json:"-"`
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Version       string         `json:"version"`
	APIVersion    int            `json:"api_version"`
	Entry         string         `json:"entry"`
	ExposeAll     bool           `json:"expose_all"`
	ExposedModels []string       `json:"exposed_models"`
	Private       map[string]any `json:"provider_private_configs"`
}

type PluginSetting struct {
	EnabledByUser bool   `json:"enabledByUser"`
	ForceKind     string `json:"forceKind,omitempty"`
}

// Config is sidecar.json in magpie's own config directory. It holds no
// runtime PLUGIN_AUTH_TOKEN (tokens live in memory only).
type Config struct {
	PluginsDir string                   `json:"pluginsDir"`
	Plugins    map[string]PluginSetting `json:"plugins,omitempty"`
}

// Snapshot is a read-only view of one sidecar plugin for callers (and for
// GUI serialization). It never carries PLUGIN_AUTH_TOKEN.
type Snapshot struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Version       string   `json:"version"`
	State         string   `json:"state"`
	Port          int      `json:"port"`
	BaseURL       string   `json:"baseUrl"`
	PanelURL      string   `json:"panelUrl"`
	ErrorCode     string   `json:"errorCode"`
	Detail        string   `json:"detail"`
	PID           int      `json:"pid"`
	EnabledByUser bool     `json:"enabledByUser"`
	ForceKind     string   `json:"forceKind"`
	ExposeAll     bool     `json:"exposeAll"`
	ExposedModels []string `json:"exposedModels,omitempty"`
	// StartedAt is the latest ready time (RFC3339); RestartCount counts
	// automatic restarts after a child exit in the current Start cycle.
	StartedAt    string `json:"startedAt,omitempty"`
	RestartCount int    `json:"restartCount"`
}

// Deps configures a Manager. Durations of 0 take production defaults; in
// tests pass small positive durations to keep tests fast.
type Deps struct {
	ConfigPath    string
	ReadyTimeout  time.Duration
	BackoffBase   time.Duration
	BackoffMax    time.Duration
	MinStable     time.Duration
	ScanInterval  time.Duration
	ReadOnlyRoots []string
	// FindExternal reports a running --provider-serve process owned by
	// another host from the same plugin directory (nil uses proc.List).
	FindExternal func(m Manifest) (pid int, found bool)
	// OnChange is called outside the manager lock with a fast non-blocking
	// function whenever snapshots change. nil disables notifications.
	OnChange func()
	// SaveConfig overrides sidecar.json persistence for tests (nil uses SaveConfig).
	SaveConfig func(path string, cfg Config) error
}
