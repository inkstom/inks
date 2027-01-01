package ui

// formatOnSaveEnabled reports whether saving d may reformat it. Every
// formatter asks here. "format_on_save" is true or false, or per syntax
// ({"Go": true}, others off); a view can override it. Unset counts as on, so a
// formatter's own switch (such as LSP's lsp_format_on_save) decides.
func (a *App) formatOnSaveEnabled(d *Doc) bool {
	switch v := d.setting(a, "format_on_save").(type) {
	case bool:
		return v
	case map[string]any:
		on, _ := v[d.Lang].(bool)
		return on
	}
	return true
}
