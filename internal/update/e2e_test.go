package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeTools puts codesign and spctl stand-ins first on the PATH. A fake
// bundle's signing team is the contents of its "team" file; "broken" in its
// path fails --verify and "rejected" fails spctl.
func fakeTools(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "codesign"), []byte(`#!/bin/sh
for app; do :; done
case "$1" in
  --verify) case $app in *broken*) echo "invalid signature" >&2; exit 1 ;; esac; exit 0 ;;
  -dv) echo "TeamIdentifier=$(cat "$app/team" 2>/dev/null || echo 'not set')" >&2 ;;
esac
`), 0o755)
	os.WriteFile(filepath.Join(bin, "spctl"), []byte(`#!/bin/sh
for app; do :; done
case $app in *rejected*) echo "$app: rejected" >&2; exit 3 ;; esac
`), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestVerifyBundle(t *testing.T) {
	fakeTools(t)
	dir := t.TempDir()
	app := func(name, team string) string {
		p := filepath.Join(dir, name)
		os.MkdirAll(p, 0o755)
		if team != "" {
			os.WriteFile(filepath.Join(p, "team"), []byte(team), 0o644)
		}
		return p
	}
	adhoc, devid := app("adhoc.app", ""), app("devid.app", "NZB75PW5GN")
	for _, c := range []struct {
		newApp, running string
		ok              bool
	}{
		{app("new-adhoc.app", ""), adhoc, true},
		{app("new-devid.app", "NZB75PW5GN"), adhoc, true},
		{app("broken.app", ""), adhoc, false},
		{app("same-team.app", "NZB75PW5GN"), devid, true},
		{app("other-team.app", "ABCDE12345"), devid, false},
		{app("unsigned.app", ""), devid, false},
		{app("rejected.app", "NZB75PW5GN"), devid, false},
	} {
		if err := VerifyBundle(c.newApp, c.running); (err == nil) != c.ok {
			t.Errorf("VerifyBundle(%s, %s) = %v, want ok=%v", filepath.Base(c.newApp), filepath.Base(c.running), err, c.ok)
		}
	}
}

// TestInstallE2E installs a real disk image over a real inks.app through a
// fake GitHub. It needs two builds, so it runs only when given them:
//
//	INKS_E2E_OLD_APP=build/inks.app INKS_E2E_DMG=…/inks_1.4.2_arm64.dmg go test ./internal/update -run E2E -v
func TestInstallE2E(t *testing.T) {
	oldApp, dmg := os.Getenv("INKS_E2E_OLD_APP"), os.Getenv("INKS_E2E_DMG")
	if oldApp == "" || dmg == "" {
		t.Skip("set INKS_E2E_OLD_APP and INKS_E2E_DMG")
	}
	name := filepath.Base(dmg)
	version := strings.Split(name, "_")[1]
	img, err := os.ReadFile(dmg)
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name": "v%s", "html_url": "%s/tag", "assets": [
			{"name": %q, "browser_download_url": "%s/dmg"},
			{"name": "SHA256SUMS", "browser_download_url": "%s/sums"}]}`, version, srv.URL, name, srv.URL, srv.URL)
	})
	mux.HandleFunc("/dmg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(img)))
		w.Write(img)
	})
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "%s  %s\n", sum(img), name) })
	srv = httptest.NewTLSServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	app := filepath.Join(dir, "Applications", "inks.app")
	os.MkdirAll(filepath.Dir(app), 0o755)
	if out, err := exec.Command("cp", "-Rp", oldApp, app).CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	// The inks command as Tools › Install 'inks' Command links it.
	link := filepath.Join(dir, "bin", "inks")
	os.MkdirAll(filepath.Dir(link), 0o755)
	os.Symlink(filepath.Join(app, "Contents", "Resources", "bin", "inks"), link)
	runningVersion := func() string {
		out, err := exec.Command(link, "--version").CombinedOutput()
		if err != nil {
			t.Fatalf("inks --version: %v %s", err, out)
		}
		return strings.TrimPrefix(strings.TrimSpace(string(out)), "inks ")
	}
	current := runningVersion()

	c := &Checker{URL: srv.URL + "/latest", State: filepath.Join(dir, "Update.json"), Version: current, Client: srv.Client()}
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !Offer(current, rel) {
		t.Fatalf("%s not offered over %s", rel.Tag, current)
	}
	var calls int
	var done, total int64
	cache := filepath.Join(dir, "cache")
	if _, err := Install(context.Background(), srv.Client(), rel, app, cache, func(d, n int64) { calls, done, total = calls+1, d, n }); err != nil {
		t.Fatal(err)
	}
	t.Logf("progress: %d callbacks, %d of %d bytes", calls, done, total)
	if done != int64(len(img)) || total != done {
		t.Errorf("progress ended at %d of %d", done, total)
	}
	if got := runningVersion(); got != version {
		t.Fatalf("the inks command runs %s after the update, want %s", got, version)
	}
	if out, err := exec.Command("codesign", "--verify", "--deep", "--strict", app).CombinedOutput(); err != nil {
		t.Errorf("installed app fails codesign: %s", out)
	}
	plist, _ := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if !strings.Contains(string(plist), "<string>"+version+"</string>") {
		t.Error("Info.plist isn't the new version's")
	}
	if left, _ := os.ReadDir(filepath.Dir(app)); len(left) != 1 {
		t.Errorf("left behind in Applications: %v", left)
	}
	if left, _ := os.ReadDir(cache); len(left) != 0 {
		t.Errorf("left behind in the cache: %v", left)
	}
	if out, _ := exec.Command("hdiutil", "info").Output(); strings.Contains(string(out), cache) {
		t.Errorf("the disk image is still mounted:\n%s", out)
	}
}
