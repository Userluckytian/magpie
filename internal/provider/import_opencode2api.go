package provider

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// opencode2api's manager stores the user's custom providers in its config
// file. An import reads that file only when the user opens the picker and
// never writes it (nor calls its running service).

func opencode2apiConfigPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "opencode2api-manager", "config.json")
}

type opencode2apiConfig struct {
	Providers []opencode2apiProvider `json:"providers"`
}

type opencode2apiProvider struct {
	ID      string                     `json:"id"`
	Name    string                     `json:"name"`
	Enabled bool                       `json:"enabled"`
	Type    string                     `json:"type"`
	Params  opencode2apiProviderParams `json:"params"`
}

type opencode2apiProviderParams struct {
	BaseURL       string   `json:"base_url"`
	APIKeys       []string `json:"api_keys"`
	AllowedModels []string `json:"allowed_models"`
	Protocol      string   `json:"protocol"`
	KeyStrategy   string   `json:"key_strategy"`
	Proxy         string   `json:"proxy"`
	UseProxy      bool     `json:"use_proxy"`
}

func cleanImportList(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// readOpenCode2API turns opencode2api's custom providers into magpie import
// items. Only providers of type "custom" are considered; plugin providers
// are Sidecar's own concern and are left out.
func readOpenCode2API(path string) ([]AppImport, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg opencode2apiConfig
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}), &cfg); err != nil {
		return nil, fmt.Errorf("opencode2api's config.json: %w", err)
	}
	out := []AppImport{}
	for _, e := range cfg.Providers {
		if !strings.EqualFold(strings.TrimSpace(e.Type), "custom") {
			continue
		}
		id := strings.TrimSpace(e.ID)
		name := strings.TrimSpace(e.Name)
		if id == "" {
			id = Slug(name)
		}
		if id == "" {
			continue
		}
		if name == "" {
			name = id
		}
		it := AppImport{Ref: "custom/" + id, From: "opencode2api"}

		proto := strings.ToLower(strings.TrimSpace(e.Params.Protocol))
		if proto == "" {
			proto = "openai"
		}
		base := strings.TrimSpace(e.Params.BaseURL)
		var eps endpoints
		baseAPI := ""
		switch proto {
		case "openai", "chat":
			eps.chat, baseAPI = base, "chat"
		case "responses":
			eps.responses, baseAPI = base, "responses"
		case "gemini":
			eps.gemini, baseAPI = base, "gemini"
		case "anthropic":
			eps.anthropic, baseAPI = base, "anthropic"
		default:
			it.Provider = Provider{ID: id, Name: name}
			it.Skip = "unsupported protocol"
			out = append(out, it)
			continue
		}

		keys := cleanImportList(e.Params.APIKeys)
		models := cleanImportList(e.Params.AllowedModels)
		firstKey := ""
		if len(keys) > 0 {
			firstKey = keys[0]
		}
		p, skip := imported(name, firstKey, eps, models)
		if skip != "" {
			it.Provider = Provider{ID: id, Name: name}
			it.Skip = skip
			out = append(out, it)
			continue
		}
		p.ID = id
		p.BaseAPI = baseAPI
		p.Keys = nil
		for _, k := range keys[min(1, len(keys)):] {
			p.Keys = append(p.Keys, KeyAccount{Key: k})
		}
		switch strings.ToLower(strings.TrimSpace(e.Params.KeyStrategy)) {
		case "round_robin":
			p.Routing = "rotate"
		case "failover":
			p.Routing = "order"
		}
		if px := strings.TrimSpace(e.Params.Proxy); px != "" {
			p.Proxy = px
		}
		if !e.Enabled {
			p.Off = true
			it.Off = "turned off in opencode2api"
		}
		it.Provider = p
		out = append(out, it)
	}
	return out, nil
}
