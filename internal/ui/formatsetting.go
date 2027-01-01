package ui

import (
	"os"
	"path/filepath"
	"strings"

	"inks/internal/settings"
)

// shortcut: copied verbatim from feat/format-on-save's format.go so
// formatgate.go can be identical on both branches; delete this file when
// merging that branch (the compiler flags the duplicates).

// formatSetting reads a format_on_save setting for d: a project's
// .inks-settings can only turn it off (so a cloned repo can't make inks
// run anything), then user settings, then defaults. With sub, it reads that
// entry of an object (case-insensitively), so objects merge per entry.
func (a *App) formatSetting(d *Doc, key, sub string) any {
	if entry(a.projectSettings(d)[key], sub) == false {
		return false
	}
	for _, v := range a.set.Layers(key) {
		if v = entry(v, sub); v != nil {
			return v
		}
	}
	return nil
}

func entry(v any, sub string) any {
	if sub == "" {
		return v
	}
	m, _ := v.(map[string]any)
	for k, x := range m {
		if strings.EqualFold(k, sub) {
			return x
		}
	}
	return nil
}

// projectSettings reads .inks-settings in the root of the workspace folder
// holding d.
func (a *App) projectSettings(d *Doc) map[string]any {
	root := ""
	for _, f := range a.folders {
		if d.Path != "" && strings.HasPrefix(d.Path, f+string(filepath.Separator)) && len(f) > len(root) {
			root = f
		}
	}
	if root == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(root, ".inks-settings"))
	if err != nil {
		return nil
	}
	m, _ := settings.ParseJSONC(string(data))
	return m
}
