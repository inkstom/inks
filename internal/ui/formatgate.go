package ui

// formatOnSaveEnabled reports whether saving d should format it: the
// format_on_save switch and the file's syntax in format_on_save_syntaxes are
// on, the file isn't turned off for this session, and this isn't Save
// Without Formatting. Any formatter (external command or LSP) asks this.
func (a *App) formatOnSaveEnabled(d *Doc) bool {
	if d == nil || d.fmtOff || d.fmtSkip {
		return false
	}
	on, _ := a.formatSetting(d, "format_on_save", "").(bool)
	lang, _ := a.formatSetting(d, "format_on_save_syntaxes", d.Lang).(bool)
	return on && lang
}
