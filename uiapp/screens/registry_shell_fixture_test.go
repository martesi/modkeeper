package screens

import (
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
)

// Registry page fixture uses the same cards and toolbar as both app entrypoints.
func registryPageForTest(state *RegistryState) {
	state.ShellLayout, state.TitlebarSearch = true, true
	RegistryViewInShell(state, func() ui.Point { return ui.Point{} })
}

// Workflows that interact with search also mount the real shell titlebar.
func registryShellForTest(state *RegistryState) {
	state.ShellLayout, state.TitlebarSearch = true, true
	theme := state.Theme
	if theme.FontBody == 0 {
		theme = uiapp.Light()
	}
	collapsed := true
	query := state.searchQuery()
	uiapp.MKShellView(uiapp.MKShellOptions{
		Theme: theme, Selected: uiapp.MKRegistry, ContentFullWidth: true,
		NavigationCollapsed: &collapsed,
		SearchPlaceholder:   locales.RegistrySearchPlaceholder(),
		SearchValue:         &query, SearchShortcut: true,
		OnSearchChange: state.SetQuery, OnSubmitSearch: state.SubmitSearch,
		Content: func() {
			RegistryViewInShell(state, func() ui.Point { return ui.Point{X: 48, Y: 44} })
		},
	})
}
