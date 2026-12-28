// Package sidecarhost manages external provider-serve plugin processes as
// magpie's third kind of plugin (separate from pluginrt built-ins and the
// OpenCode/Bun plugin host).
package sidecarhost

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
