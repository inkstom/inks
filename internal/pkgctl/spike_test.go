package pkgctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpikeLSP(t *testing.T) {
	dir := os.Getenv("SPIKE_DIR")
	if dir == "" {
		t.Skip()
	}
	m := New(filepath.Join(dir, "Packages"), filepath.Join(dir, "Cache"), filepath.Join(dir, "Packages", "User", "Packages.inks-settings")); m.PythonExe = "/opt/homebrew/bin/python3"
	idx, err := m.Load(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range strings.Split(os.Getenv("SPIKE_PKGS"), ",") {
		if p := idx.Packages[n]; p != nil {
			t.Logf("%s %s deps=%v libs=%v", n, p.Release.Version, p.Release.Dependencies, p.Release.Libraries)
		}
		ver, err := m.Install(n, func(s string) { t.Log(s) })
		t.Logf("install %s: %s %v", n, ver, err)
	}
	for k, d := range idx.Deps {
		if strings.Contains(os.Getenv("SPIKE_SHOW"), k) {
			t.Logf("dep %s %s %s deps=%v", k, d.Release.Version, d.Release.URL, d.Release.Dependencies)
		}
	}
}
