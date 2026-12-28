package sidecarhost

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// findExternal reports another --provider-serve process started from the
// same plugin directory. Read/list errors mean "unknown": this function
// only ever blocks a start (never kills), so unknown falls back to port
// checks rather than inventing a PID.
func findExternal(m Manifest) (int, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ps, err := proc.List(ctx, filepath.Base(m.Entry))
	if err != nil {
		return 0, false
	}
	return matchExternal(m, ps, pidSelf())
}

func matchExternal(m Manifest, ps []proc.Process, selfPID int) (int, bool) {
	dir := filepath.ToSlash(filepath.Clean(m.Dir))
	ep := filepath.ToSlash(filepath.Clean(m.EntryPath()))
	fold := runtime.GOOS == "windows"
	norm := func(s string) string {
		s = filepath.ToSlash(s)
		if fold {
			return strings.ToLower(s)
		}
		return s
	}
	dn := strings.TrimSuffix(norm(dir), "/") + "/"
	en := norm(ep)
	for _, p := range ps {
		if p.PID <= 0 || p.PID == selfPID {
			continue
		}
		hasFlag := false
		for _, f := range strings.Fields(p.Args) {
			if f == "--provider-serve" {
				hasFlag = true
				break
			}
		}
		if !hasFlag {
			continue
		}
		args := norm(strings.ReplaceAll(p.Args, "\\", "/"))
		if strings.Contains(args, dn) || strings.Contains(args, en) {
			return p.PID, true
		}
	}
	return 0, false
}
