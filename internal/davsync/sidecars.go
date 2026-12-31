package davsync

// Sidecar plugin sync. The Sidecar plugins (internal/sidecarhost) keep their
// provider.json, accounts, pools and programs in the folders under the
// plugins directory sidecar.json names. With sync on, each plugin's folder is
// put beside the backup as one archive, sealed with the sync passphrase:
//
//	magpie/sidecars/<id>.magpie-sidecar
//
// The archive holds the plugin's state files and its programs (the entry
// executable, a launcher's app, a kernel's scripts and modules). Browser
// profiles, caches, logs, usage logs, old backups and temporary files are
// left out: they are gigabytes of what is made again, and the accounts and
// settings they work from are in the files kept.
//
// One archive per plugin, the newest one this computer put; unlike the
// backup file it is never merged, as the sidecar directories of two
// computers running the same plugin at once are not either. A computer that
// follows the server puts nothing. Restore (magpie sidecar-sync restore) is
// asked for, never part of a sync: it puts the files back in the plugin's
// folder, keeping the ones it replaces in magpie/sidecar-restore/ first.

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/sidecarhost"
	"github.com/yetone/magpie/internal/usage"
)

const (
	sidecarExt          = ".magpie-sidecar"
	sidecarManifestName = ".magpie-sidecar.json"
	sidecarFormat       = 1
	// sidecarMaxArchive is the most an archive may weigh when read back
	// (the tar's bytes, before the sealing and gzip).
	sidecarMaxArchive = 512 << 20
)

// sidecarsSub is the folder beside the usage files that holds the plugin
// archives.
const sidecarsSub sub = "sidecars"

// sidecarEvery is how often an automatic sync looks at the sidecar folders;
// a sync asked for (SyncNow, SyncSidecarsNow) looks whatever the time.
var sidecarEvery = 15 * time.Minute

// errSidecarChanged is a file of the folder changing while its archive is
// read. The round leaves that plugin for the next look rather than put a
// half-written state.
var errSidecarChanged = errors.New("a file changed while it was read")

func sidecarFile(name string) bool { return strings.HasSuffix(name, sidecarExt) }

func sidecarValidID(id string) bool {
	if id == "" || id == "." || id == ".." || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}

// sidecarsState is what sidecars are as last put, kept in sidecar-sync.json.
type sidecarsState struct {
	At    time.Time              `json:"at,omitzero"`
	Sent  map[string]sentSidecar `json:"sent,omitempty"`
	Error string                 `json:"error,omitempty"`
}

// loadSidecarsState reads sidecar-sync.json, the sidecar sync's own state
// kept apart from sync-state.json so an older magpie writing that file does
// not drop it.
func loadSidecarsState() sidecarsState {
	var p sidecarsState
	if b, err := os.ReadFile(path("sidecar-sync.json")); err == nil {
		json.Unmarshal(b, &p)
	}
	return p
}

func saveSidecarsState(p sidecarsState) {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	edit.WriteAtomic(path("sidecar-sync.json"), b)
}

type sentSidecar struct {
	// Stamp hashes the paths, sizes and modification times the last archive
	// was made from: unchanged, the round need not read the folder again.
	Stamp string `json:"stamp,omitempty"`
	// Sum hashes the archive's plain bytes, so a touched file that still
	// holds the same bytes puts nothing.
	Sum   string    `json:"sum,omitempty"`
	At    time.Time `json:"at,omitzero"`
	Files int       `json:"files,omitempty"`
	Size  int64     `json:"size,omitempty"`
}

type sidecarArchiveFile struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	Executable bool   `json:"executable,omitempty"`
}

type sidecarManifest struct {
	Format   int                  `json:"format"`
	Plugin   string               `json:"plugin"`
	Name     string               `json:"name,omitempty"`
	Version  string               `json:"version,omitempty"`
	Computer string               `json:"computer,omitempty"`
	Files    []sidecarArchiveFile `json:"files"`
}

// sidecarPlugins returns sidecar.json's plugins folder and the plugin
// directories in it (those with a provider.json), sorted by name.
func sidecarPlugins() (dir string, ids []string) {
	cfg, err := sidecarhost.LoadConfig(path("sidecar.json"))
	if err != nil || strings.TrimSpace(cfg.PluginsDir) == "" {
		return "", nil
	}
	dir = cfg.PluginsDir
	entries, err := os.ReadDir(dir)
	if err != nil {
		return dir, nil
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "provider.json")); err != nil {
			continue
		}
		ids = append(ids, e.Name())
	}
	sort.Strings(ids)
	return dir, ids
}

// sidecarSkipName tells the files and folders an archive leaves out.
func sidecarSkipName(name string) bool {
	n := strings.ToLower(name)
	switch n {
	case "browser-profiles", "browser-profile", "claim-profile", "chrome-autoreg",
		"turnstile-profiles", "logs", "temp", "tmp", "fail-dumps", "egress-children", "videos":
		return true
	}
	if strings.Contains(n, ".bak") || strings.HasSuffix(n, ".old") || strings.Contains(n, ".old-") {
		return true
	}
	if strings.HasSuffix(n, ".log") || strings.HasPrefix(n, "events.jsonl") {
		return true
	}
	if strings.HasPrefix(n, "requests-") && strings.HasSuffix(n, ".jsonl") {
		return true
	}
	switch n {
	case "requests.jsonl", "requests.json", "usage.json", "usage-log.json", "usage-log":
		return true
	}
	if strings.HasSuffix(n, ".tmp") || strings.Contains(n, ".tmp-") || strings.HasSuffix(n, ".lock") || strings.HasSuffix(n, ".part") {
		return true
	}
	return false
}

type sidecarWalkFile struct {
	rel  string
	abs  string
	size int64
	mod  time.Time
	mode os.FileMode
}

// collectSidecarFiles walks dir in name order and returns the files an
// archive takes, and a stamp of them (path, size, modification time).
func collectSidecarFiles(dir string) ([]sidecarWalkFile, string, error) {
	var out []sidecarWalkFile
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if sidecarSkipName(name) {
				return filepath.SkipDir
			}
			return nil
		}
		if sidecarSkipName(name) || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		out = append(out, sidecarWalkFile{rel: filepath.ToSlash(rel), abs: p, size: info.Size(), mod: info.ModTime(), mode: info.Mode()})
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	var b strings.Builder
	for _, f := range out {
		fmt.Fprintf(&b, "%s\x00%d\x00%d\n", f.rel, f.size, f.mod.UnixNano())
	}
	return out, sum([]byte(b.String())), nil
}

func sidecarIdentity(dir string) (name, version string) {
	b, err := os.ReadFile(filepath.Join(dir, "provider.json"))
	if err != nil {
		return "", ""
	}
	b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	var m struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if json.Unmarshal(b, &m) != nil {
		return "", ""
	}
	return strings.TrimSpace(m.Name), strings.TrimSpace(m.Version)
}

func writeTarFile(tw *tar.Writer, name string, data []byte, mode int64) error {
	h := &tar.Header{Name: name, Mode: mode, Size: int64(len(data)), ModTime: time.Unix(0, 0), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

// buildSidecarArchive builds the plugin's tar from files. The tar is
// deterministic: entries are ordered, and no time is put in it (neither the
// headers nor the manifest), so taking the same files again hashes the same.
func buildSidecarArchive(id, name, version string, files []sidecarWalkFile) (raw []byte, digest string, count int, err error) {
	man := sidecarManifest{Format: sidecarFormat, Plugin: id, Name: name, Version: version}
	if computer, _ := usage.Computer(); computer != "" {
		man.Computer = computer
	}
	type built struct {
		f    sidecarWalkFile
		data []byte
	}
	items := make([]built, 0, len(files))
	for _, f := range files {
		data, err := os.ReadFile(f.abs)
		if err != nil {
			return nil, "", 0, err
		}
		info, err := os.Stat(f.abs)
		if err != nil {
			return nil, "", 0, err
		}
		if info.Size() != f.size || !info.ModTime().Equal(f.mod) || int64(len(data)) != f.size {
			return nil, "", 0, errSidecarChanged
		}
		man.Files = append(man.Files, sidecarArchiveFile{Path: f.rel, Size: int64(len(data)), SHA256: sum(data), Executable: f.mode&0o111 != 0})
		items = append(items, built{f, data})
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	mb, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return nil, "", 0, err
	}
	if err := writeTarFile(tw, sidecarManifestName, mb, 0o644); err != nil {
		return nil, "", 0, err
	}
	for _, it := range items {
		mode := int64(0o644)
		if it.f.mode&0o111 != 0 {
			mode = 0o755
		}
		if err := writeTarFile(tw, it.f.rel, it.data, mode); err != nil {
			return nil, "", 0, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, "", 0, err
	}
	raw = buf.Bytes()
	return raw, sum(raw), len(man.Files), nil
}

// shareSidecars puts this computer's sidecar folders on the server, each
// plugin when its files changed. Its failure is kept apart from the sync's
// (sidecar-sync.json, not sync-state.json). The caller holds the sync lock.
func shareSidecars(ctx context.Context, c Config, force bool) error {
	dir, ids := sidecarPlugins()
	if dir == "" || len(ids) == 0 || c.FollowServer {
		return nil
	}
	p := loadSidecarsState()
	if !force && !p.At.IsZero() && time.Since(p.At) < sidecarEvery {
		return nil
	}
	fs, ok := sidecarFilesOf(c)
	if !ok {
		p.Error = "this sync server cannot keep folders of files"
		p.At = time.Now()
		saveSidecarsState(p)
		return errors.New(p.Error)
	}
	p.At = time.Now()
	err := shareSidecarsWith(ctx, c, &p, fs, dir, ids, force)
	if err != nil {
		p.Error = err.Error()
	} else {
		p.Error = ""
	}
	saveSidecarsState(p)
	return err
}

func sidecarFilesOf(c Config) (files, bool) {
	fs, ok := filesOf(c)
	if !ok {
		return nil, false
	}
	f, ok := fs.(foldered)
	if !ok {
		return nil, false
	}
	return f.in(sidecarsSub), true
}

func shareSidecarsWith(ctx context.Context, c Config, p *sidecarsState, fs files, dir string, ids []string, force bool) error {
	if p.Sent == nil {
		p.Sent = map[string]sentSidecar{}
	}
	var errs []string
	for _, id := range ids {
		pluginDir := filepath.Join(dir, id)
		files, stamp, err := collectSidecarFiles(pluginDir)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		prev := p.Sent[id]
		if !force && prev.Sum != "" && prev.Stamp == stamp {
			continue
		}
		name, version := sidecarIdentity(pluginDir)
		raw, digest, count, err := buildSidecarArchive(id, name, version, files)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		if digest == prev.Sum {
			prev.Stamp = stamp
			p.Sent[id] = prev
			continue
		}
		if err := writeSealed(ctx, fs, id+sidecarExt, raw, c.Passphrase); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		p.Sent[id] = sentSidecar{Stamp: stamp, Sum: digest, At: time.Now(), Files: count, Size: int64(len(raw))}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func sidecarSafeRel(rel string) bool {
	if rel == "" || strings.Contains(rel, "\\") || strings.HasPrefix(rel, "/") || strings.HasSuffix(rel, "/") {
		return false
	}
	if filepath.VolumeName(rel) != "" {
		return false
	}
	clean := pathpkg.Clean(rel)
	if clean != rel || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	for _, part := range strings.Split(clean, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// parseSidecarArchive reads back what buildSidecarArchive made, checking the
// manifest and every file's checksum before anything is touched on disk.
func parseSidecarArchive(raw []byte) (sidecarManifest, map[string][]byte, error) {
	var man sidecarManifest
	gotMan := false
	files := map[string][]byte{}
	tr := tar.NewReader(bytes.NewReader(raw))
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return man, nil, fmt.Errorf("read sidecar archive: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if h.Size < 0 || h.Size > sidecarMaxArchive {
			return man, nil, errors.New("sidecar archive has an entry too large")
		}
		if h.Name == sidecarManifestName {
			if gotMan {
				return man, nil, errors.New("sidecar archive has two manifests")
			}
			b, err := io.ReadAll(io.LimitReader(tr, 8<<20))
			if err != nil {
				return man, nil, err
			}
			if err := json.Unmarshal(b, &man); err != nil {
				return man, nil, fmt.Errorf("sidecar archive manifest: %w", err)
			}
			gotMan = true
			continue
		}
		if !sidecarSafeRel(h.Name) {
			return man, nil, fmt.Errorf("sidecar archive has an unsafe path %q", h.Name)
		}
		if _, dup := files[h.Name]; dup {
			return man, nil, fmt.Errorf("sidecar archive lists %q twice", h.Name)
		}
		total += h.Size
		if total > sidecarMaxArchive {
			return man, nil, errors.New("sidecar archive is too large")
		}
		b, err := io.ReadAll(io.LimitReader(tr, h.Size+1))
		if err != nil {
			return man, nil, err
		}
		if int64(len(b)) != h.Size {
			return man, nil, fmt.Errorf("sidecar archive entry %q is truncated", h.Name)
		}
		files[h.Name] = b
	}
	if !gotMan {
		return man, nil, errors.New("sidecar archive has no manifest")
	}
	if man.Format != sidecarFormat {
		return man, nil, fmt.Errorf("sidecar archive format %d is not one this magpie reads", man.Format)
	}
	if len(man.Files) != len(files) {
		return man, nil, errors.New("sidecar archive does not match its manifest")
	}
	for _, f := range man.Files {
		if !sidecarSafeRel(f.Path) {
			return man, nil, fmt.Errorf("sidecar archive manifest names an unsafe path %q", f.Path)
		}
		data, ok := files[f.Path]
		if !ok {
			return man, nil, fmt.Errorf("sidecar archive is missing %q", f.Path)
		}
		if int64(len(data)) != f.Size || sum(data) != f.SHA256 {
			return man, nil, fmt.Errorf("sidecar archive's %q does not match its checksum", f.Path)
		}
	}
	return man, files, nil
}

func sidecarWriteFile(dest string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".magpie-sidecar-restore-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, dest); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// SidecarRestoreResult says what RestoreSidecar put back, and where the
// files it replaced were kept.
type SidecarRestoreResult struct {
	Plugin    string
	Dir       string
	Files     int
	BackupDir string
	BackedUp  int
}

func restoreSidecarFiles(pluginsDir, backupRoot, id string, man sidecarManifest, contents map[string][]byte) (SidecarRestoreResult, error) {
	res := SidecarRestoreResult{Plugin: id, Dir: filepath.Join(pluginsDir, id)}
	if err := os.MkdirAll(res.Dir, 0o755); err != nil {
		return res, err
	}
	for _, f := range man.Files {
		dest := filepath.Join(res.Dir, filepath.FromSlash(f.Path))
		st, err := os.Stat(dest)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(dest)
		if err != nil {
			return res, err
		}
		if res.BackupDir == "" {
			res.BackupDir = filepath.Join(backupRoot, id+"-"+time.Now().Format("20060102-150405"))
		}
		bak := filepath.Join(res.BackupDir, filepath.FromSlash(f.Path))
		if err := sidecarWriteFile(bak, data, 0o644); err != nil {
			return res, err
		}
		res.BackedUp++
	}
	for _, f := range man.Files {
		dest := filepath.Join(res.Dir, filepath.FromSlash(f.Path))
		mode := os.FileMode(0o644)
		if f.Executable {
			mode = 0o755
		}
		if err := sidecarWriteFile(dest, contents[f.Path], mode); err != nil {
			return res, err
		}
		res.Files++
	}
	return res, nil
}

// RestoreSidecar puts the plugin's files from the sync repository back in
// its folder, keeping the ones already there in magpie/sidecar-restore/.
func RestoreSidecar(ctx context.Context, id string) (SidecarRestoreResult, error) {
	var res SidecarRestoreResult
	if !sidecarValidID(id) {
		return res, fmt.Errorf("%q is not a sidecar plugin id", id)
	}
	cfg, err := sidecarhost.LoadConfig(path("sidecar.json"))
	if err != nil {
		return res, err
	}
	if strings.TrimSpace(cfg.PluginsDir) == "" {
		return res, errors.New("no sidecar plugins folder is set in magpie (sidecar.json)")
	}
	c, ok := Load()
	if !ok {
		return res, errors.New("sync is off: magpie github on github://<owner>/<repo> turns it on")
	}
	fs, ok := sidecarFilesOf(c)
	if !ok {
		return res, errors.New("this sync server cannot keep folders of files")
	}
	raw, err := readSealed(ctx, fs, id+sidecarExt, c.Passphrase)
	if err != nil {
		return res, fmt.Errorf("read %s from the sync repository: %w", id, err)
	}
	man, contents, err := parseSidecarArchive(raw)
	if err != nil {
		return res, err
	}
	if man.Plugin != id {
		return res, fmt.Errorf("the archive is for plugin %q, not %q", man.Plugin, id)
	}
	return restoreSidecarFiles(cfg.PluginsDir, path("sidecar-restore"), id, man, contents)
}

// SidecarSentInfo is one plugin in SidecarSyncInfo.
type SidecarSentInfo struct {
	ID    string
	Files int
	Size  int64
	At    time.Time
}

// SidecarSyncInfo is what magpie sidecar-sync status shows: the sync setup
// and the sidecar folders as last put.
type SidecarSyncInfo struct {
	SyncOn  bool
	URL     string
	Dir     string
	Plugins int
	At      time.Time
	Error   string
	Sent    []SidecarSentInfo
}

func SidecarSyncStatus() SidecarSyncInfo {
	info := SidecarSyncInfo{}
	if c, ok := Load(); ok {
		info.SyncOn = true
		info.URL = c.URL
	}
	dir, ids := sidecarPlugins()
	info.Dir, info.Plugins = dir, len(ids)
	st := loadSidecarsState()
	info.At = st.At
	info.Error = st.Error
	for id, s := range st.Sent {
		info.Sent = append(info.Sent, SidecarSentInfo{ID: id, Files: s.Files, Size: s.Size, At: s.At})
	}
	sort.Slice(info.Sent, func(i, j int) bool { return info.Sent[i].ID < info.Sent[j].ID })
	return info
}

// SidecarRemote is one sidecar archive in the sync repository.
type SidecarRemote struct {
	ID      string
	Version string
}

func ListSidecars(ctx context.Context) ([]SidecarRemote, error) {
	c, ok := Load()
	if !ok {
		return nil, errors.New("sync is off: magpie github on github://<owner>/<repo> turns it on")
	}
	fs, ok := sidecarFilesOf(c)
	if !ok {
		return nil, errors.New("this sync server cannot keep folders of files")
	}
	listed, err := fs.list(ctx)
	if err != nil {
		return nil, err
	}
	var out []SidecarRemote
	for name, ver := range listed {
		id, ok := strings.CutSuffix(name, sidecarExt)
		if !ok || !sidecarValidID(id) {
			continue
		}
		out = append(out, SidecarRemote{ID: id, Version: ver})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// SyncSidecarsNow puts the sidecar folders in the sync repository now, and
// nothing else: magpie sidecar-sync now.
func SyncSidecarsNow(ctx context.Context) error {
	if _, ok := Load(); !ok {
		return errors.New("sync is off: magpie github on github://<owner>/<repo> turns it on")
	}
	lctx, lcancel := context.WithTimeout(ctx, wait)
	unlock, err := lock(lctx)
	lcancel()
	if err != nil {
		return err
	}
	defer unlock()
	mu.Lock()
	defer mu.Unlock()
	c, ok := Load()
	if !ok {
		return errors.New("sync is off")
	}
	dir, ids := sidecarPlugins()
	if dir == "" || len(ids) == 0 {
		return errors.New("no sidecar plugins folder is set in magpie (sidecar.json)")
	}
	if c.FollowServer {
		return errors.New("this computer follows the server, so it puts no sidecar plugins")
	}
	return shareSidecars(ctx, c, true)
}
