// Package update checks GitHub for a newer inks release and installs it in
// place of the running app. It sends nothing but the request itself: no
// telemetry, no identifiers beyond the User-Agent's version.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// LatestURL is GitHub's latest published release, which already leaves out
// drafts and pre-releases.
const LatestURL = "https://api.github.com/repos/inkstom/inks/releases/latest"

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

type Release struct {
	Tag        string  `json:"tag_name"`
	Page       string  `json:"html_url"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []Asset `json:"assets"`
}

// Version is the tag without its "v".
func (r *Release) Version() string { return strings.TrimPrefix(r.Tag, "v") }

// Asset returns the attachment with that name, or nil.
func (r *Release) Asset(name string) *Asset {
	for i := range r.Assets {
		if r.Assets[i].Name == name {
			return &r.Assets[i]
		}
	}
	return nil
}

// DMGName is the disk image scripts/make-dmg.sh builds for this Mac.
func DMGName(version string) string {
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x86_64" // uname -m
	}
	return "inks_" + version + "_" + arch + ".dmg"
}

// parse reads "1.4.1". Pre-release ("1.5.0-rc1") and build suffixes don't
// parse, so they are never offered.
func parse(v string) (n [3]int, ok bool) {
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(parts) != 3 {
		return n, false
	}
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 || p != strconv.Itoa(x) {
			return n, false
		}
		n[i] = x
	}
	return n, true
}

// Newer reports whether candidate is a release later than current. A dev
// build or anything that isn't plain major.minor.patch is never updated,
// so inks can't downgrade or jump onto a pre-release.
func Newer(current, candidate string) bool {
	c, ok1 := parse(current)
	n, ok2 := parse(candidate)
	if !ok1 || !ok2 {
		return false
	}
	for i := range c {
		if n[i] != c[i] {
			return n[i] > c[i]
		}
	}
	return false
}

// Offer returns rel when it should be offered to a user running current.
func Offer(current string, rel *Release) bool {
	return rel != nil && !rel.Draft && !rel.Prerelease && Newer(current, rel.Version())
}

// State is what the checker remembers between runs (Local/Update.json).
type State struct {
	ETag       string    `json:"etag,omitempty"`
	Release    *Release  `json:"release,omitempty"` // the answer that ETag names
	Skip       string    `json:"skip,omitempty"`    // "Skip this version"
	RetryAfter time.Time `json:"retryAfter,omitzero"`
}

func LoadState(path string) State {
	var s State
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

func (s State) Save(path string) error {
	data, _ := json.Marshal(s)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Checker asks GitHub for the latest release.
type Checker struct {
	URL     string // LatestURL, or a test server
	State   string // state file
	Version string // the running version, for the User-Agent
	Client  *http.Client
}

// ErrRateLimited means GitHub asked us to wait and there's no earlier answer.
var ErrRateLimited = errors.New("GitHub rate limit reached, try again later")

// Latest returns the latest release. It sends the last ETag so an unchanged
// answer costs nothing against the rate limit, and backs off when limited.
func (c *Checker) Latest(ctx context.Context) (*Release, error) {
	st := LoadState(c.State)
	if time.Now().Before(st.RetryAfter) {
		if st.Release != nil {
			return st.Release, nil
		}
		return nil, ErrRateLimited
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "inks/"+c.Version+" (+https://github.com/inkstom/inks)")
	if st.ETag != "" && st.Release != nil {
		req.Header.Set("If-None-Match", st.ETag)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified && st.Release != nil:
		return st.Release, nil
	case resp.StatusCode == http.StatusOK:
		var rel Release
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
			return nil, fmt.Errorf("reading the release: %w", err)
		}
		if rel.Tag == "" {
			return nil, errors.New("reading the release: no tag")
		}
		st.ETag, st.Release, st.RetryAfter = resp.Header.Get("ETag"), &rel, time.Time{}
		return &rel, st.Save(c.State)
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		if wait := retryAfter(resp.Header); wait > 0 {
			st.RetryAfter = time.Now().Add(wait)
			_ = st.Save(c.State)
			if st.Release != nil {
				return st.Release, nil
			}
			return nil, ErrRateLimited
		}
	}
	return nil, fmt.Errorf("checking for updates: %s", resp.Status)
}

// retryAfter is how long GitHub wants us to wait (0: not a rate limit).
func retryAfter(h http.Header) time.Duration {
	if s, err := strconv.Atoi(h.Get("Retry-After")); err == nil && s > 0 {
		return time.Duration(s) * time.Second
	}
	if h.Get("X-RateLimit-Remaining") == "0" {
		if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			return max(time.Until(time.Unix(reset, 0)), time.Minute)
		}
		return time.Hour
	}
	return 0
}

func (c *Checker) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}
