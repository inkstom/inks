package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// ErrNotWritable means the running inks.app can't be replaced (a read-only
// folder, a translocated or mounted copy); Install then returns the checked
// disk image for the user to install by hand.
var ErrNotWritable = errors.New("the inks.app folder isn't writable")

// Install downloads rel's disk image into cacheDir, checks it against the
// release's SHA256SUMS, and replaces the bundle at app with the inks.app in
// it. progress, if set, gets the bytes downloaded and the total (-1 when
// unknown).
func Install(ctx context.Context, client *http.Client, rel *Release, app, cacheDir string, progress func(done, total int64)) (dmg string, err error) {
	name := DMGName(rel.Version())
	asset, sums := rel.Asset(name), rel.Asset("SHA256SUMS")
	if asset == nil || sums == nil {
		return "", fmt.Errorf("release %s has no %s or SHA256SUMS", rel.Tag, name)
	}
	list, err := fetch(ctx, client, sums.URL)
	if err != nil {
		return "", err
	}
	want, err := SumFor(list, name)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	dmg = filepath.Join(cacheDir, name)
	if err := Download(ctx, client, asset.URL, dmg, want, progress); err != nil {
		return "", err
	}
	if !Writable(app) {
		return dmg, ErrNotWritable
	}
	mnt, err := os.MkdirTemp(cacheDir, "mnt-")
	if err != nil {
		return "", err
	}
	defer os.Remove(mnt)
	if out, err := exec.CommandContext(ctx, "hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", mnt, dmg).CombinedOutput(); err != nil {
		return "", fmt.Errorf("mounting %s: %s", name, strings.TrimSpace(string(out)))
	}
	defer exec.Command("hdiutil", "detach", "-force", mnt).Run()
	err = Swap(filepath.Join(mnt, "inks.app"), app, func(staged string) error { return VerifyBundle(staged, app) })
	if err == nil {
		os.Remove(dmg)
	}
	return "", err
}

// fetch reads a small https resource (SHA256SUMS).
func fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	resp, err := get(ctx, client, url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

func get(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	if !strings.HasPrefix(url, "https://") {
		return nil, fmt.Errorf("refusing to download %q: not https", url)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("downloading %s: %s", url, resp.Status)
	}
	return resp, nil
}

// SumFor finds name's SHA-256 in shasum output ("<hex>  <name>").
func SumFor(list []byte, name string) (string, error) {
	for _, line := range strings.Split(string(list), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			if b, err := hex.DecodeString(f[0]); err != nil || len(b) != sha256.Size {
				return "", fmt.Errorf("SHA256SUMS: bad checksum for %s", name)
			}
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS has no entry for %s", name)
}

// Download saves url to dst only if its SHA-256 is want.
func Download(ctx context.Context, client *http.Client, url, dst, want string, progress func(done, total int64)) error {
	resp, err := get(ctx, client, url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	defer os.Remove(part)
	h := sha256.New()
	var w io.Writer = io.MultiWriter(f, h)
	if progress != nil {
		w = &counter{w: w, total: resp.ContentLength, fn: progress}
	}
	_, err = io.Copy(w, resp.Body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("downloading %s: %w", filepath.Base(dst), err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("%s doesn't match SHA256SUMS (got %s, want %s)", filepath.Base(dst), got, want)
	}
	return os.Rename(part, dst)
}

type counter struct {
	w           io.Writer
	done, total int64
	fn          func(done, total int64)
}

func (c *counter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.done += int64(n)
	c.fn(c.done, c.total)
	return n, err
}

// Writable reports whether the bundle at app can be swapped out: its folder
// gets the new entry and the bundle itself moves.
func Writable(app string) bool {
	return unix.Access(filepath.Dir(app), unix.W_OK) == nil && unix.Access(app, unix.W_OK) == nil
}

// Swap copies newApp into a temporary folder beside target, lets check
// approve the copy, then exchanges the two in one rename so target is never
// missing or half-written. The old bundle is deleted.
func Swap(newApp, target string, check func(staged string) error) error {
	stage, err := os.MkdirTemp(filepath.Dir(target), ".inks-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	staged := filepath.Join(stage, filepath.Base(target))
	if out, err := exec.Command("cp", "-Rp", newApp, staged).CombinedOutput(); err != nil {
		return fmt.Errorf("copying the new inks.app: %s", strings.TrimSpace(string(out)))
	}
	// A download made by inks isn't quarantined, but a copy from a
	// quarantined image would be: Gatekeeper would then ask again.
	if _, err := unix.Getxattr(staged, "com.apple.quarantine", nil); err == nil {
		if out, err := exec.Command("xattr", "-dr", "com.apple.quarantine", staged).CombinedOutput(); err != nil {
			return fmt.Errorf("clearing quarantine: %s", strings.TrimSpace(string(out)))
		}
	}
	if check != nil {
		if err := check(staged); err != nil {
			return err
		}
	}
	return exchange(staged, target)
}

// VerifyBundle checks the new bundle's signature. When the running app is
// signed with a Developer ID, the new one must be signed by the same team
// and pass Gatekeeper; an ad hoc signed app relies on SHA256SUMS instead.
func VerifyBundle(newApp, running string) error {
	if out, err := exec.Command("codesign", "--verify", "--deep", "--strict", newApp).CombinedOutput(); err != nil {
		return fmt.Errorf("the new inks.app fails codesign --verify: %s", strings.TrimSpace(string(out)))
	}
	team := TeamID(running)
	if team == "" {
		return nil
	}
	if got := TeamID(newApp); got != team {
		return fmt.Errorf("the new inks.app is signed by team %q, not %s", got, team)
	}
	if _, err := exec.LookPath("spctl"); err == nil {
		if out, err := exec.Command("spctl", "--assess", "--type", "execute", newApp).CombinedOutput(); err != nil {
			return fmt.Errorf("Gatekeeper rejects the new inks.app: %s", strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// TeamID is the bundle's signing team ("" when ad hoc or unsigned).
func TeamID(app string) string {
	out, _ := exec.Command("codesign", "-dv", "--verbose=2", app).CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		if t, ok := strings.CutPrefix(line, "TeamIdentifier="); ok && t != "not set" {
			return strings.TrimSpace(t)
		}
	}
	return ""
}

// Relaunch opens app again once this process exits; the caller then quits,
// which saves the session for the new version to restore.
func Relaunch(app string) error {
	cmd := exec.Command("/bin/sh", "-c", `while kill -0 "$1" 2>/dev/null; do sleep 0.2; done; exec open -n "$2"`,
		"sh", strconv.Itoa(os.Getpid()), app)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
