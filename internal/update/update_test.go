package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		cur, cand string
		want      bool
	}{
		{"1.4.1", "1.4.2", true},
		{"1.4.1", "v1.5.0", true},
		{"1.4.1", "2.0.0", true},
		{"1.4.9", "1.10.0", true}, // numeric, not string, order
		{"1.4.1", "1.4.1", false},
		{"1.4.1", "1.4.0", false}, // never downgrade
		{"2.0.0", "1.9.9", false},
		{"1.4.1", "1.5.0-rc1", false}, // pre-release
		{"1.4.1", "1.5", false},
		{"1.4.1", "1.5.0.1", false},
		{"1.4.1", "01.5.0", false},
		{"dev", "9.9.9", false}, // development build
		{"1.4.1", "", false},
	} {
		if got := Newer(c.cur, c.cand); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.cur, c.cand, got, c.want)
		}
	}
}

// A trimmed copy of GitHub's /releases/latest answer.
const releaseJSON = `{
  "url": "https://api.github.com/repos/inkstom/inks/releases/1",
  "html_url": "https://github.com/inkstom/inks/releases/tag/v1.5.0",
  "tag_name": "v1.5.0",
  "name": "inks 1.5.0",
  "draft": false,
  "prerelease": false,
  "assets": [
    {"name": "inks_1.5.0_arm64.dmg", "size": 9000000, "browser_download_url": "https://github.com/inkstom/inks/releases/download/v1.5.0/inks_1.5.0_arm64.dmg"},
    {"name": "SHA256SUMS", "size": 90, "browser_download_url": "https://github.com/inkstom/inks/releases/download/v1.5.0/SHA256SUMS"}
  ],
  "body": "notes"
}`

func TestLatestETagAndRateLimit(t *testing.T) {
	var hits, limited atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !strings.HasPrefix(r.UserAgent(), "inks/1.4.1") {
			t.Errorf("User-Agent %q", r.UserAgent())
		}
		if limited.Load() != 0 {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("If-None-Match") == `"abc"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"abc"`)
		fmt.Fprint(w, releaseJSON)
	}))
	defer srv.Close()
	c := &Checker{URL: srv.URL, State: filepath.Join(t.TempDir(), "Update.json"), Version: "1.4.1"}
	ctx := context.Background()

	rel, err := c.Latest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version() != "1.5.0" || rel.Page != "https://github.com/inkstom/inks/releases/tag/v1.5.0" || !Offer("1.4.1", rel) {
		t.Fatalf("parsed %+v", rel)
	}
	if a := rel.Asset("inks_1.5.0_arm64.dmg"); a == nil || !strings.HasSuffix(a.URL, "/v1.5.0/inks_1.5.0_arm64.dmg") {
		t.Fatalf("asset %+v", a)
	}
	if rel.Asset("nope") != nil {
		t.Fatal("found a missing asset")
	}

	// Unchanged: a 304, answered from the saved copy.
	if rel, err = c.Latest(ctx); err != nil || rel.Tag != "v1.5.0" {
		t.Fatalf("304: %+v %v", rel, err)
	}
	// Rate limited: the saved copy, and no more requests until the reset.
	limited.Store(1)
	if rel, err = c.Latest(ctx); err != nil || rel.Tag != "v1.5.0" {
		t.Fatalf("limited: %+v %v", rel, err)
	}
	if rel, err = c.Latest(ctx); err != nil || rel.Tag != "v1.5.0" {
		t.Fatalf("limited again: %+v %v", rel, err)
	}
	if n := hits.Load(); n != 3 {
		t.Fatalf("%d requests, want 3", n)
	}

	// Limited with nothing saved: an error.
	c.State = filepath.Join(t.TempDir(), "Update.json")
	if _, err = c.Latest(ctx); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("want ErrRateLimited, got %v", err)
	}
}

func TestOfferSkipsPreReleases(t *testing.T) {
	if Offer("1.4.1", &Release{Tag: "v1.5.0", Prerelease: true}) || Offer("1.4.1", &Release{Tag: "v1.5.0", Draft: true}) || Offer("1.4.1", nil) {
		t.Fatal("offered a pre-release, draft or nothing")
	}
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func TestSumFor(t *testing.T) {
	good := strings.Repeat("ab", 32)
	list := []byte(good + "  inks_1.5.0_arm64.dmg\n" + strings.ToUpper(good) + " *inks_1.5.0_x86_64.dmg\nxyz  bad.dmg\n")
	if s, err := SumFor(list, "inks_1.5.0_arm64.dmg"); err != nil || s != good {
		t.Fatalf("%q %v", s, err)
	}
	if s, err := SumFor(list, "inks_1.5.0_x86_64.dmg"); err != nil || s != good {
		t.Fatalf("binary-mode entry: %q %v", s, err)
	}
	if _, err := SumFor(list, "bad.dmg"); err == nil {
		t.Fatal("accepted a malformed checksum")
	}
	if _, err := SumFor(list, "other.dmg"); err == nil {
		t.Fatal("found a missing entry")
	}
}

// fakeRelease serves a release whose disk image is img over TLS.
func fakeRelease(t *testing.T, img []byte, sums string) (*Release, *http.Client) {
	name := DMGName("1.5.0")
	mux := http.NewServeMux()
	mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) { w.Write(img) })
	mux.HandleFunc("/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, sums) })
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return &Release{Tag: "v1.5.0", Assets: []Asset{{Name: name, URL: srv.URL + "/" + name}, {Name: "SHA256SUMS", URL: srv.URL + "/SHA256SUMS"}}}, srv.Client()
}

func TestInstallChecksDownload(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only folders")
	}
	img := []byte("pretend disk image")
	name := DMGName("1.5.0")
	dir := t.TempDir()
	// A bundle in a read-only folder: Install downloads and checks the
	// image, then hands it back for the user to install by hand.
	apps := filepath.Join(dir, "Applications")
	app := filepath.Join(apps, "inks.app")
	os.MkdirAll(app, 0o755)
	os.Chmod(apps, 0o555)
	t.Cleanup(func() { os.Chmod(apps, 0o755) })

	rel, client := fakeRelease(t, img, sum(img)+"  "+name+"\n")
	var last int64
	dmg, err := Install(context.Background(), client, rel, app, filepath.Join(dir, "cache"), func(done, total int64) { last = done })
	if !errors.Is(err, ErrNotWritable) {
		t.Fatalf("want ErrNotWritable, got %v", err)
	}
	if got, _ := os.ReadFile(dmg); string(got) != string(img) || last != int64(len(img)) {
		t.Fatalf("image %q, progress %d", got, last)
	}

	rel, client = fakeRelease(t, img, sum([]byte("something else"))+"  "+name+"\n")
	os.Remove(dmg)
	if _, err = Install(context.Background(), client, rel, app, filepath.Join(dir, "cache"), nil); err == nil || !strings.Contains(err.Error(), "doesn't match SHA256SUMS") {
		t.Fatalf("want a checksum error, got %v", err)
	}
	if _, err := os.Stat(dmg); !os.IsNotExist(err) {
		t.Fatal("kept an image that failed the checksum")
	}

	rel.Assets = rel.Assets[:1]
	if _, err = Install(context.Background(), client, rel, app, filepath.Join(dir, "cache"), nil); err == nil || !strings.Contains(err.Error(), "SHA256SUMS") {
		t.Fatalf("want missing SHA256SUMS error, got %v", err)
	}
}

func TestDownloadRefusesPlainHTTP(t *testing.T) {
	err := Download(context.Background(), http.DefaultClient, "http://example.com/x.dmg", filepath.Join(t.TempDir(), "x.dmg"), "", nil)
	if err == nil || !strings.Contains(err.Error(), "not https") {
		t.Fatalf("got %v", err)
	}
}

// fakeBundle makes an app whose inks command prints its version.
func fakeBundle(t *testing.T, path, version string) {
	bin := filepath.Join(path, "Contents", "Resources", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(bin, "inks"), []byte("#!/bin/sh\necho "+version+"\n"), 0o755)
}

func TestSwap(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "Applications", "inks.app")
	newApp := filepath.Join(dir, "mnt", "inks.app")
	fakeBundle(t, target, "1.4.1")
	fakeBundle(t, newApp, "1.5.0")
	// The installed inks command links into the bundle.
	link := filepath.Join(dir, "inks")
	os.Symlink(filepath.Join(target, "Contents", "Resources", "bin", "inks"), link)
	read := func() string { b, _ := os.ReadFile(link); return string(b) }

	if err := Swap(newApp, target, func(string) error { return errors.New("bad signature") }); err == nil || !strings.Contains(read(), "1.4.1") {
		t.Fatalf("a failed check replaced the app: %v %q", err, read())
	}
	var checked string
	if err := Swap(newApp, target, func(s string) error { checked = s; return nil }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "1.5.0") {
		t.Fatalf("the inks command runs %q after the swap", read())
	}
	if filepath.Dir(filepath.Dir(checked)) != filepath.Dir(target) {
		t.Fatalf("staged at %s, not beside the target", checked)
	}
	left, _ := os.ReadDir(filepath.Dir(target))
	if len(left) != 1 {
		t.Fatalf("left behind: %v", left)
	}
	if _, err := os.Stat(newApp); err != nil {
		t.Fatal("moved the source instead of copying it")
	}
}
