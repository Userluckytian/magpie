package sidecarhost

import (
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

func TestMatchExternalBoundaries(t *testing.T) {
	m := Manifest{Dir: `C:\plugins\hermes`, Entry: "p.exe"}
	ps := []proc.Process{
		{PID: 1, Args: `C:\plugins\hermes2\p.exe --provider-serve --port 0`},  // sibling dir must not match
		{PID: 2, Args: `C:\plugins\hermes\p.exe --other-flag`},                // missing --provider-serve token
		{PID: 3, Args: `"C:\plugins\hermes\p.exe" --provider-serve --port 0`}, // real match
	}
	pid, ok := matchExternal(m, ps, 999)
	if !ok || pid != 3 {
		t.Fatalf("matchExternal = (%d,%v), want (3,true)", pid, ok)
	}
	if _, ok := matchExternal(m, ps[:2], 999); ok {
		t.Fatal("must not match sibling directory or non-provider-serve process")
	}
}
