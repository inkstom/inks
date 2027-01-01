package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"inks/internal/platform"
	"inks/internal/settings"
	"inks/internal/update"
)

// Update checks and self-update (inks › Check for Updates…). The work is in
// internal/update; this is the notice in the status bar and its choices.

func updateStatePath() string { return filepath.Join(settings.DataDir(), "Local", "Update.json") }

// updateLoop checks about 10 seconds after launch, then daily, while
// "update_check" is on.
func (s *Shared) updateLoop() {
	time.Sleep(10 * time.Second)
	var last time.Time
	for {
		// Wall-clock time (Round(0)), so a Mac that sleeps still checks daily.
		if now := time.Now().Round(0); now.Sub(last) >= 24*time.Hour {
			last = now
			s.Do(func() {
				if s.set.Bool("update_check") {
					go s.checkForUpdates(false)
				}
			})
		}
		time.Sleep(time.Hour)
	}
}

// checkForUpdates asks GitHub for the latest release. A manual check also
// reports "up to date" and errors, and offers a version that was skipped.
func (s *Shared) checkForUpdates(manual bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	c := &update.Checker{URL: update.LatestURL, State: updateStatePath(), Version: s.Version}
	rel, err := c.Latest(ctx)
	skipped := update.LoadState(updateStatePath()).Skip
	s.Do(func() {
		a := s.active()
		switch {
		case err != nil:
			if manual && a != nil {
				a.setStatus("Unable to check for updates: "+err.Error(), 8*time.Second)
			}
		case update.Offer(s.Version, rel) && (manual || rel.Version() != skipped):
			s.newRelease = rel
			if manual && a != nil {
				a.updateOptions()
			}
		case manual && a != nil:
			a.setStatus("inks "+s.Version+" is up to date", 4*time.Second)
		}
	})
}

// updateItem is the status bar's update notice ("" when there's none).
func (s *Shared) updateItem() (text, cmd string) {
	switch {
	case s.updateBusy != "":
		return s.updateBusy, ""
	case s.newRelease != nil:
		return "inks " + s.newRelease.Version() + " available", "update_options"
	}
	return "", ""
}

func (a *App) checkForUpdatesNow() {
	if s := a.Shared; s.Version == "dev" {
		a.setStatus("Development builds don't update themselves", 4*time.Second)
	} else {
		a.setStatus("Checking for updates…", 4*time.Second)
		go s.checkForUpdates(true)
	}
}

// updateOptions offers the new release: install it, read about it, or skip it.
func (a *App) updateOptions() {
	rel := a.newRelease
	if rel == nil {
		return
	}
	v := rel.Version()
	a.pick([]QuickItem{
		{Caption: "Install inks " + v + " and Relaunch", Detail: "You have " + a.Version + ". Your windows and unsaved changes come back after the relaunch.", Data: "install"},
		{Caption: "Release Notes", Detail: rel.Page, Data: "notes"},
		{Caption: "Skip This Version", Detail: "Don't mention " + v + " again (Check for Updates… still shows it)", Data: "skip"},
	}, func(it *QuickItem) {
		switch it.Data {
		case "install":
			a.installUpdate(rel)
		case "notes":
			if strings.HasPrefix(rel.Page, "https://") {
				go platform.Open(rel.Page)
			}
		case "skip":
			st := update.LoadState(updateStatePath())
			st.Skip = v
			if err := st.Save(updateStatePath()); err != nil {
				a.setStatus("Unable to remember the skipped version: "+err.Error(), 6*time.Second)
			}
			a.newRelease = nil
		}
	})
}

// installUpdate downloads and installs rel, then relaunches inks.
func (a *App) installUpdate(rel *update.Release) {
	s := a.Shared
	if s.updateBusy != "" {
		return
	}
	bundle := appBundle()
	if bundle == "" {
		a.setStatus("inks isn't running from inks.app: opening the release page", 6*time.Second)
		go platform.Open(rel.Page)
		return
	}
	v := rel.Version()
	s.updateBusy = "Downloading inks " + v + "…"
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		pct := -1
		dmg, err := update.Install(ctx, http.DefaultClient, rel, bundle, filepath.Join(cache, "inks", "Updates"), func(done, total int64) {
			if total <= 0 || int(done*100/total) == pct {
				return
			}
			pct = int(done * 100 / total)
			msg := fmt.Sprintf("Downloading inks %s… %d%%", v, pct)
			if pct == 100 {
				msg = "Installing inks " + v + "…"
			}
			s.Do(func() { s.updateBusy = msg })
		})
		if err != nil {
			s.Do(func() { s.updateBusy = "" })
			if errors.Is(err, update.ErrNotWritable) {
				platform.Open(dmg)
				platform.Message("Install inks "+v+" from the disk image", "inks can't replace "+bundle+" because that folder isn't writable. Quit inks, then drag inks from the disk image that just opened to Applications.")
			} else {
				platform.Message("Unable to update inks", err.Error())
			}
			return
		}
		if err := update.Relaunch(bundle); err != nil {
			s.Do(func() { s.updateBusy = "inks " + v + " installed: quit and reopen to use it" })
			return
		}
		s.Do(s.quit)
	}()
}
