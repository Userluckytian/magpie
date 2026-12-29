package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCustomUpdateSourceReadsForkRelease(t *testing.T) {
	t.Setenv("MAGPIE_UPDATE_FEED", "")
	oldBuild := CustomBuild
	CustomBuild = "1"
	t.Cleanup(func() { CustomBuild = oldBuild })
	oldGOOS, oldGOARCH, oldGUI := goos, goarch, GUI
	goos, goarch, GUI = "windows", "amd64", true
	t.Cleanup(func() { goos, goarch, GUI = oldGOOS, oldGOARCH, oldGUI })

	const assetName = "magpie-windows-amd64.exe"
	sum := strings.Repeat("ab", 32)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/Userluckytian/magpie/releases":
			releases := []map[string]any{
				{
					"tag_name": "v9.9.9", "html_url": "https://example.invalid/official",
					"assets": []map[string]any{{"name": assetName, "url": srv.URL + "/api/official"}},
				},
				{
					"tag_name": "custom-v0.1.7948", "draft": true,
					"assets": []map[string]any{{"name": assetName, "url": srv.URL + "/api/draft"}},
				},
				{
					"tag_name": "custom-v0.1.7947", "prerelease": true,
					"body": "fix stale exposed models", "html_url": "https://example.invalid/custom-3",
					"assets": []map[string]any{
						{"name": assetName, "url": srv.URL + "/api/bin", "browser_download_url": srv.URL + "/dl/bin", "size": 123},
						{"name": "SHA256SUMS", "url": srv.URL + "/api/sums", "browser_download_url": srv.URL + "/dl/sums"},
					},
				},
				{
					"tag_name": "custom-v0.1.7946", "html_url": "https://example.invalid/custom-2",
					"assets": []map[string]any{
						{"name": assetName, "url": srv.URL + "/api/old-bin", "browser_download_url": srv.URL + "/dl/old-bin", "size": 100},
						{"name": "SHA256SUMS", "url": srv.URL + "/api/old-sums", "browser_download_url": srv.URL + "/dl/old-sums"},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(releases)
		case "/dl/sums":
			fmt.Fprintf(w, "%s  %s\n", sum, assetName)
		case "/dl/old-sums":
			fmt.Fprintf(w, "%s  %s\n", strings.Repeat("cd", 32), assetName)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	oldAPI := customAPI
	customAPI = srv.URL
	t.Cleanup(func() { customAPI = oldAPI })

	rel, err := LatestIn(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "0.1.7947" || rel.URL != "https://example.invalid/custom-3" {
		t.Fatalf("wrong fork release picked: %+v", rel)
	}
	a, ok := rel.Assets[assetName]
	if !ok || a.SHA256 != sum || a.Size != 123 || a.URL != srv.URL+"/dl/bin" || a.API != srv.URL+"/api/bin" {
		t.Fatalf("wrong fork asset: %+v", a)
	}
	if rel.Signed != nil {
		t.Fatal("fork release must not claim upstream's signature")
	}
}
