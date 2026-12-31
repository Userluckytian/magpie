package davsync

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/sidecarhost"
)

// writeSidecarFixture makes a plugin folder with the files a sidecar keeps
// beside the ones its archive leaves out.
func writeSidecarFixture(t *testing.T, root, id string) string {
	t.Helper()
	dir := filepath.Join(root, id)
	files := map[string]string{
		"provider.json":       `{"id":"` + id + `","name":"Fake ` + id + `","version":"1.2.3","api_version":1,"entry":"fake.exe"}`,
		"fake.exe":            "MZ-exe-bytes",
		"data/accounts.json":  `{"accounts":[{"email":"a@example.com","password":"accounts-secret"}]}`,
		"data/vault/abc.json": `{"token":"vault-secret"}`,
		"data/config.json":    `{"listen":"127.0.0.1:0"}`,
		"app/svc.exe":         "MZ-app-exe",
		"app/data/vault.json": `{"v":1}`,
		"data/browser-profiles/p/Cache/cache.bin": "cache",
		"data/chrome-autoreg/c/dump.bin":          "dump",
		"data/turnstile-profiles/t/profile.bin":   "profile",
		"data/logs/a.txt":                         "log",
		"data/events.jsonl":                       "{}",
		"data/requests-2026-12-31.jsonl":          "{}",
		"data/usage-log/2026-12-31.jsonl":         "{}",
		"qq.log":                                  "log",
		"provider.json.bak-1":                     "old",
		"old.old":                                 "old",
		"data/temp/t":                             "tmp",
		"data/fail-dumps/x.json":                  "dump",
		"data/videos/v.mp4":                       "mp4",
	}
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const sidecarFixtureFiles = 7

func TestSidecarArchiveSkipsCachesAndIsStable(t *testing.T) {
	root := t.TempDir()
	dir := writeSidecarFixture(t, root, "plug")
	files, stamp, err := collectSidecarFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != sidecarFixtureFiles {
		t.Fatalf("collected %d files, want %d: %v", len(files), sidecarFixtureFiles, files)
	}
	for _, f := range files {
		if sidecarSkipName(filepath.Base(f.rel)) {
			t.Fatalf("excluded file collected: %s", f.rel)
		}
	}
	if stamp == "" {
		t.Fatal("stamp is empty")
	}
	raw, digest, count, err := buildSidecarArchive("plug", "Fake plug", "1.2.3", files)
	if err != nil {
		t.Fatal(err)
	}
	raw2, digest2, _, err := buildSidecarArchive("plug", "Fake plug", "1.2.3", files)
	if err != nil {
		t.Fatal(err)
	}
	if count != sidecarFixtureFiles || !bytes.Equal(raw, raw2) || digest != digest2 {
		t.Fatalf("the same files must make the same archive: count=%d same=%v digest=%s/%s", count, bytes.Equal(raw, raw2), digest, digest2)
	}
	man, contents, err := parseSidecarArchive(raw)
	if err != nil {
		t.Fatal(err)
	}
	if man.Format != sidecarFormat || man.Plugin != "plug" || man.Name != "Fake plug" || man.Version != "1.2.3" || len(man.Files) != sidecarFixtureFiles {
		t.Fatalf("manifest: %+v", man)
	}
	if !strings.Contains(string(contents["data/accounts.json"]), "accounts-secret") {
		t.Fatal("account data missing from the archive")
	}
	for rel := range contents {
		if sidecarSkipName(filepath.Base(rel)) {
			t.Fatalf("excluded file in archive: %s", rel)
		}
	}
	if !sidecarsSub.has("plug"+sidecarExt) || sub("").has("plug"+sidecarExt) {
		t.Fatal("only the sidecars folder lists .magpie-sidecar files")
	}
}

// sidecarFakeFiles is a remote holding the sidecar folder's files in memory.
type sidecarFakeFiles struct {
	data   map[string][]byte
	writes int
}

func (f *sidecarFakeFiles) list(context.Context) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range f.data {
		out[k] = sum(v)
	}
	return out, nil
}

func (f *sidecarFakeFiles) read(_ context.Context, name string) ([]byte, error) {
	b, ok := f.data[name]
	if !ok {
		return nil, errors.New("missing")
	}
	return b, nil
}

func (f *sidecarFakeFiles) write(_ context.Context, name string, data []byte) error {
	if f.data == nil {
		f.data = map[string][]byte{}
	}
	f.data[name] = append([]byte(nil), data...)
	f.writes++
	return nil
}

func (f *sidecarFakeFiles) remove(_ context.Context, name string) error {
	delete(f.data, name)
	return nil
}

func TestShareSidecarsWithUploadsOnlyChanges(t *testing.T) {
	root := t.TempDir()
	dir := writeSidecarFixture(t, root, "plug")
	fs := &sidecarFakeFiles{data: map[string][]byte{}}
	c := Config{Passphrase: "correct horse"}
	p := &sidecarsState{}

	if err := shareSidecarsWith(context.Background(), c, p, fs, root, []string{"plug"}, true); err != nil {
		t.Fatal(err)
	}
	if fs.writes != 1 {
		t.Fatalf("first sync wrote %d files, want 1", fs.writes)
	}
	blob, ok := fs.data["plug"+sidecarExt]
	if !ok || len(blob) == 0 {
		t.Fatal("the sealed archive wasn't written under the plugin's name")
	}
	if bytes.Contains(blob, []byte("accounts-secret")) {
		t.Fatal("the archive must be sealed with the passphrase")
	}
	raw, err := readSealed(context.Background(), fs, "plug"+sidecarExt, c.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	man, contents, err := parseSidecarArchive(raw)
	if err != nil || man.Plugin != "plug" || !strings.Contains(string(contents["data/accounts.json"]), "accounts-secret") {
		t.Fatalf("the uploaded archive doesn't read back: %v", err)
	}
	if p.Sent["plug"].Files != sidecarFixtureFiles || p.Sent["plug"].Sum == "" {
		t.Fatalf("sent state: %+v", p.Sent["plug"])
	}

	// Taking the same files again puts nothing.
	if err := shareSidecarsWith(context.Background(), c, p, fs, root, []string{"plug"}, true); err != nil {
		t.Fatal(err)
	}
	if fs.writes != 1 {
		t.Fatalf("unchanged files were written again: writes=%d", fs.writes)
	}
	// An automatic look skips by the stamp before reading the folder.
	if err := shareSidecarsWith(context.Background(), c, p, fs, root, []string{"plug"}, false); err != nil {
		t.Fatal(err)
	}
	if fs.writes != 1 {
		t.Fatalf("unchanged files were written again: writes=%d", fs.writes)
	}

	// A changed state file is put again.
	acc := filepath.Join(dir, "data", "accounts.json")
	if err := os.WriteFile(acc, []byte(`{"accounts":[{"email":"b@example.com","password":"other-secret"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := shareSidecarsWith(context.Background(), c, p, fs, root, []string{"plug"}, false); err != nil {
		t.Fatal(err)
	}
	if fs.writes != 2 {
		t.Fatalf("changed files weren't written: writes=%d", fs.writes)
	}
	raw, err = readSealed(context.Background(), fs, "plug"+sidecarExt, c.Passphrase)
	if err != nil {
		t.Fatal(err)
	}
	_, contents, err = parseSidecarArchive(raw)
	if err != nil || !strings.Contains(string(contents["data/accounts.json"]), "other-secret") {
		t.Fatalf("updated account data not in the archive: %v", err)
	}
}

func TestRestoreSidecarFilesBacksUpAndValidates(t *testing.T) {
	srcRoot := t.TempDir()
	srcDir := writeSidecarFixture(t, srcRoot, "plug")
	files, _, err := collectSidecarFiles(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	raw, _, _, err := buildSidecarArchive("plug", "Fake plug", "1.2.3", files)
	if err != nil {
		t.Fatal(err)
	}
	man, contents, err := parseSidecarArchive(raw)
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	existing := filepath.Join(root, "plug")
	if err := os.MkdirAll(filepath.Join(existing, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existing, "provider.json"), []byte("old-provider"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existing, "data", "accounts.json"), []byte("old-accounts"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(existing, "data", "browser-profiles", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	backupRoot := filepath.Join(t.TempDir(), "backups")
	res, err := restoreSidecarFiles(root, backupRoot, "plug", man, contents)
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != sidecarFixtureFiles || res.BackedUp != 2 || res.BackupDir == "" {
		t.Fatalf("restore result: %+v", res)
	}
	got, err := os.ReadFile(filepath.Join(existing, "data", "accounts.json"))
	if err != nil || !strings.Contains(string(got), "accounts-secret") {
		t.Fatalf("account file not restored: %v", err)
	}
	provider, err := os.ReadFile(filepath.Join(existing, "provider.json"))
	if err != nil || !strings.Contains(string(provider), `"id":"plug"`) {
		t.Fatalf("provider.json not restored: %v", err)
	}
	if b, _ := os.ReadFile(cache); string(b) != "keep" {
		t.Fatal("restore must not touch files the archive doesn't hold")
	}
	if b, _ := os.ReadFile(filepath.Join(res.BackupDir, "provider.json")); string(b) != "old-provider" {
		t.Fatal("the replaced provider.json wasn't kept")
	}
	if b, _ := os.ReadFile(filepath.Join(res.BackupDir, "data", "accounts.json")); string(b) != "old-accounts" {
		t.Fatal("the replaced accounts.json wasn't kept")
	}

	// An archive with a path escaping the folder is refused before any write.
	var bad bytes.Buffer
	tw := tar.NewWriter(&bad)
	if err := writeTarFile(tw, sidecarManifestName, []byte(`{"format":1,"plugin":"plug","files":[{"path":"../evil","size":1,"sha256":"x"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeTarFile(tw, "../evil", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	tw.Close()
	if _, _, err := parseSidecarArchive(bad.Bytes()); err == nil {
		t.Fatal("an archive with an escaping path must be refused")
	}
	if !sidecarValidID("tokenRouter") || sidecarValidID("../plug") || sidecarValidID("a/b") || sidecarValidID("") {
		t.Fatal("sidecar id validation")
	}
}

// SyncSidecarsNow through a WebDAV folder: one sealed archive a plugin under
// magpie/sidecars/, listed, then brought back on request.
func TestSyncSidecarsNowThroughWebDAV(t *testing.T) {
	home := newComputer(t)
	home.use(t)
	fake := &usageDAV{fakeDAV: &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	if err := Configure(Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse"}); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeSidecarFixture(t, root, "plug")
	if err := os.MkdirAll(path(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := sidecarhost.SaveConfig(path("sidecar.json"), sidecarhost.Config{PluginsDir: root}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := SyncSidecarsNow(ctx); err != nil {
		t.Fatalf("SyncSidecarsNow: %v", err)
	}
	const remote = "/dav/magpie/sidecars/plug.magpie-sidecar"
	blob, ok := fake.files[remote]
	if !ok || len(blob) == 0 {
		t.Fatalf("archive not in the sync folder: %v", fake.dirs)
	}
	info := SidecarSyncStatus()
	if !info.SyncOn || info.Dir != root || info.Plugins != 1 || info.At.IsZero() || len(info.Sent) != 1 || info.Error != "" {
		t.Fatalf("status: %+v", info)
	}
	remotes, err := ListSidecars(ctx)
	if err != nil || len(remotes) != 1 || remotes[0].ID != "plug" {
		t.Fatalf("ListSidecars: %+v %v", remotes, err)
	}

	// Changing the local file and restoring brings the archive's back, keeping the local one aside.
	local := filepath.Join(root, "plug", "data", "accounts.json")
	if err := os.WriteFile(local, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := RestoreSidecar(ctx, "plug")
	if err != nil {
		t.Fatalf("RestoreSidecar: %v", err)
	}
	if res.Files != sidecarFixtureFiles || res.BackedUp != sidecarFixtureFiles {
		t.Fatalf("restore result: %+v", res)
	}
	if b, _ := os.ReadFile(local); !strings.Contains(string(b), "accounts-secret") {
		t.Fatal("restored accounts.json wrong")
	}
	if b, _ := os.ReadFile(filepath.Join(res.BackupDir, "data", "accounts.json")); string(b) != "changed" {
		t.Fatal("the file restore replaced wasn't kept aside")
	}
	if _, err := RestoreSidecar(ctx, "nope"); err == nil {
		t.Fatal("restoring a plugin not in the repository must fail")
	}
}
