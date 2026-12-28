package provider

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// opencode2api's manager keeps the user's custom providers in its config.json.
// magpie reads that file only when the user opens the import picker and maps
// each custom entry into a magpie provider; it never writes the source.
func TestImportOpenCode2API(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfgDir, "opencode2api-manager", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{
  "providers": [
    {"id":"st","name":"Sense Relay","enabled":true,"type":"custom","params":{
      "base_url":"https://api.sense.example/v1","api_keys":["sk-a1","sk-a2",""],
      "allowed_models":["glm-5.2","sensenova-6.8-flash-lite"],"protocol":"openai",
      "key_strategy":"round_robin","key_403_cooldown":0,"proxy":"http://127.0.0.1:7890","use_proxy":true}},
    {"id":"rs","name":"Responses Relay","enabled":true,"type":"custom","params":{
      "base_url":"https://resp.example/v1","api_keys":["sk-r"],"allowed_models":[],
      "protocol":"responses","key_strategy":"failover","proxy":"","use_proxy":false}},
    {"id":"gm","name":"Gemini Relay","enabled":false,"type":"custom","params":{
      "base_url":"https://gem.example/v1beta","api_keys":["sk-g"],
      "allowed_models":["gemini-2.5-pro"],"protocol":"gemini","key_strategy":"health"}},
    {"id":"an","name":"Anthropic Relay","enabled":true,"type":"custom","params":{
      "base_url":"https://anth.example","api_keys":["sk-an"],"allowed_models":[],
      "protocol":"anthropic","key_strategy":"unknown"}},
    {"id":"bad","name":"Weird Proto","enabled":true,"type":"custom","params":{
      "base_url":"https://weird.example/v1","api_keys":["sk-w"],"allowed_models":[],
      "protocol":"carrier-pigeon"}},
    {"id":"nokey","name":"No Key","enabled":true,"type":"custom","params":{
      "base_url":"https://nokey.example/v1","api_keys":[],"allowed_models":[],
      "protocol":"openai"}},
    {"id":"plug","name":"Plugin Entry","enabled":true,"type":"plugin","params":{
      "base_url":"https://plug.example/v1","api_keys":["sk-p"],"allowed_models":[],
      "protocol":"openai"}}
  ]
}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// The Providers page's own discovery does not read this file.
	for _, s := range DiscoverSources() {
		if s.ID == "opencode2api" {
			t.Fatal("opencode2api must wait for the import picker")
		}
	}

	items := itemsOf(t, "opencode2api")
	if len(items) != 6 {
		t.Fatalf("want 6 custom entries, got %d: %v", len(items), items)
	}
	if _, ok := items["custom/plug"]; ok {
		t.Fatal("plugin entries must not be imported as custom providers")
	}

	st := items["custom/st"]
	if st.Skip != "" || st.Provider.Key != "sk-a1" || len(st.Provider.Keys) != 1 || st.Provider.Keys[0].Key != "sk-a2" {
		t.Fatalf("sense relay keys: %+v", st)
	}
	if st.Provider.Chat != "https://api.sense.example/v1" || st.Provider.BaseAPI != "chat" ||
		st.Provider.Responses != "" || st.Provider.Anthropic != "" || st.Provider.Gemini != "" {
		t.Fatalf("sense relay endpoints: %+v", st.Provider)
	}
	if !slices.Equal(st.Provider.Models, []string{"glm-5.2", "sensenova-6.8-flash-lite"}) {
		t.Fatalf("sense relay models: %+v", st.Provider.Models)
	}
	if st.Provider.Routing != "rotate" || st.Provider.Proxy != "http://127.0.0.1:7890" || st.Provider.Off {
		t.Fatalf("sense relay routing/proxy/off: %+v", st.Provider)
	}

	rs := items["custom/rs"]
	if rs.Skip != "" || rs.Provider.Responses != "https://resp.example/v1" || rs.Provider.BaseAPI != "responses" ||
		rs.Provider.Chat != "" || rs.Provider.Routing != "order" || len(rs.Provider.Models) != 0 {
		t.Fatalf("responses relay: %+v", rs.Provider)
	}

	gm := items["custom/gm"]
	if gm.Skip != "" || gm.Provider.Gemini != "https://gem.example/v1beta" || gm.Provider.BaseAPI != "gemini" ||
		gm.Provider.Off != true || gm.Off == "" || gm.Provider.Routing != "" {
		t.Fatalf("disabled gemini relay: %+v", gm)
	}

	an := items["custom/an"]
	if an.Skip != "" || an.Provider.Anthropic != "https://anth.example" || an.Provider.BaseAPI != "anthropic" ||
		an.Provider.Routing != "" {
		t.Fatalf("anthropic relay: %+v", an.Provider)
	}

	if items["custom/bad"].Skip == "" {
		t.Fatalf("unknown protocol must be skipped: %+v", items["custom/bad"])
	}
	if items["custom/nokey"].Skip == "" {
		t.Fatalf("entry without a key must be skipped: %+v", items["custom/nokey"])
	}

	// Importing the picked entries carries all mapped fields into magpie and
	// reads the source again (the listing above is not trusted as a snapshot);
	// the opencode2api file is never rewritten.
	changed := strings.Replace(body, `"allowed_models":["glm-5.2","sensenova-6.8-flash-lite"]`, `"allowed_models":["glm-6.0"]`, 1)
	if changed == body {
		t.Fatal("test fixture did not change")
	}
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	before = []byte(changed)
	added, err := ImportFromApps([]AppPick{{Source: "opencode2api", Ref: "custom/st"}, {Source: "opencode2api", Ref: "custom/gm"}})
	if err != nil || len(added) != 2 {
		t.Fatalf("import: %v %v", added, err)
	}
	got, err := Find("st")
	if err != nil || got.Key != "sk-a1" || len(got.Keys) != 1 || got.Keys[0].Key != "sk-a2" ||
		got.Chat != "https://api.sense.example/v1" || got.BaseAPI != "chat" ||
		got.Routing != "rotate" || got.Proxy != "http://127.0.0.1:7890" ||
		!slices.Equal(got.Models, []string{"glm-6.0"}) {
		t.Fatalf("saved sense relay: %+v %v", got, err)
	}
	off, err := Find("gm")
	if err != nil || off.Off != true || off.Gemini != "https://gem.example/v1beta" || off.BaseAPI != "gemini" {
		t.Fatalf("saved disabled gemini relay: %+v %v", off, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatal("opencode2api config.json must be read only")
	}

	// A missing config is simply not found, not an error.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range ImportSources() {
		if s.ID != "opencode2api" {
			continue
		}
		found = true
		if s.Found || s.Error != "" || len(s.Items) != 0 {
			t.Fatalf("missing config: found=%v err=%q items=%v", s.Found, s.Error, s.Items)
		}
	}
	if !found {
		t.Fatal("ImportSources has no opencode2api source")
	}
}
