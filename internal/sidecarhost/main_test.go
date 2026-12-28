package sidecarhost

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

var fakeSidecarBin string

func TestMain(m *testing.M) {
	goExe, err := exec.LookPath("go")
	if err != nil {
		panic("go executable not found on PATH: " + err.Error())
	}
	os.Exit(testenv.RunIn(m, func(home string) {
		name := "fake-provider"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		out := filepath.Join(home, "fakebin", name)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			panic(err)
		}
		cmd := exec.Command(goExe, "build", "-mod=readonly", "-o", out, "./testdata/fakesidecar")
		cmd.Env = append(os.Environ(), "GOPROXY=off")
		b, err := cmd.CombinedOutput()
		if err != nil {
			panic("build fakesidecar failed: " + string(b))
		}
		fakeSidecarBin = out
	}))
}
