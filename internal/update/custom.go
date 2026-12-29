package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/yetone/magpie/internal/source"
)

// CustomBuild is set to "1" by the fork's Windows release build. It points
// self-updates at the fork's GitHub Releases instead of upstream magpie.
var CustomBuild = ""

// customReleaseRepo is where the fork publishes its custom builds.
const customReleaseRepo = "Userluckytian/magpie"

// customTagPrefix names a fork release; upstream releases use v*.
const customTagPrefix = "custom-v"

// customAPI is GitHub's API origin; a var for tests.
var customAPI = githubAPI

// customSource reports whether this build updates from the fork. A test feed
// (MAGPIE_UPDATE_FEED) keeps working for local update tests.
func customSource() bool {
	return CustomBuild == "1" && os.Getenv("MAGPIE_UPDATE_FEED") == ""
}

type customGHRelease struct {
	TagName    string `json:"tag_name"`
	Body       string `json:"body"`
	HTMLURL    string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name               string `json:"name"`
		URL                string `json:"url"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	} `json:"assets"`
}

// customLatest reads the newest fork release from GitHub, verifies the
// selected executable against the release's SHA256SUMS asset, and returns it
// in the same shape as the official feed. Fork releases are not signed with
// upstream's key and are not attested by upstream's workflow; they are
// trusted as publications of the fork repository.
func customLatest(ctx context.Context, lang string) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/repos/%s/releases?per_page=30", customAPI, customReleaseRepo), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := source.Do(client, req)
	if err != nil {
		return nil, fmt.Errorf("custom update feed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("custom update feed: %s", res.Status)
	}
	var releases []customGHRelease
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&releases); err != nil {
		return nil, fmt.Errorf("custom update feed: %w", err)
	}
	assetName := BinaryAsset()
	var best *Release
	for _, gh := range releases {
		if gh.Draft || !strings.HasPrefix(gh.TagName, customTagPrefix) {
			continue
		}
		versionTag := strings.TrimPrefix(gh.TagName, "custom-")
		if parse(versionTag) == nil {
			continue
		}
		version := strings.TrimPrefix(versionTag, "v")
		if best != nil && !Newer(version, best.Version) {
			continue
		}
		binary, sums, ok := customAssets(gh, assetName)
		if !ok {
			continue
		}
		sumsText, err := customAssetText(ctx, sums)
		if err != nil {
			return nil, fmt.Errorf("custom update %s SHA256SUMS: %w", gh.TagName, err)
		}
		hash := customSumsHash(sumsText, assetName)
		if hash == "" {
			return nil, fmt.Errorf("custom update %s: SHA256SUMS has no %s", gh.TagName, assetName)
		}
		binaryURL := binary.BrowserDownloadURL
		if binaryURL == "" {
			binaryURL = fmt.Sprintf("%s/%s/releases/download/%s/%s", githubWeb, customReleaseRepo, gh.TagName, url.PathEscape(assetName))
		}
		rel := &Release{
			Version: version,
			Notes:   InLang(gh.Body, lang),
			URL:     gh.HTMLURL,
			Assets: map[string]Asset{
				assetName: {
					URL:    binaryURL,
					GitHub: binaryURL,
					API:    binary.URL,
					Size:   binary.Size,
					SHA256: hash,
				},
			},
		}
		best = rel
	}
	if best == nil {
		return nil, fmt.Errorf("custom update feed: no downloadable %s in %s releases", assetName, customReleaseRepo)
	}
	return best, nil
}

type customAsset struct {
	Name               string
	URL                string
	BrowserDownloadURL string
	Size               int64
}

func customAssets(gh customGHRelease, want string) (binary, sums customAsset, ok bool) {
	foundBinary, foundSums := false, false
	for _, a := range gh.Assets {
		ca := customAsset{Name: a.Name, URL: a.URL, BrowserDownloadURL: a.BrowserDownloadURL, Size: a.Size}
		switch a.Name {
		case want:
			binary, foundBinary = ca, true
		case "SHA256SUMS":
			sums, foundSums = ca, true
		}
	}
	return binary, sums, foundBinary && foundSums
}

func customAssetText(ctx context.Context, a customAsset) (string, error) {
	u := a.BrowserDownloadURL
	if u == "" {
		u = a.URL
	}
	if u == "" {
		return "", fmt.Errorf("asset %s has no URL", a.Name)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return "", err
	}
	if a.BrowserDownloadURL == "" {
		req.Header.Set("Accept", "application/octet-stream")
	}
	res, err := source.Do(client, req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s", res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxSmall+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxSmall {
		return "", fmt.Errorf("too large")
	}
	return string(b), nil
}

func customSumsHash(sums, name string) string {
	for _, line := range strings.Split(sums, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		if strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0])
		}
	}
	return ""
}
