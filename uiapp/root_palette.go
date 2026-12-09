package uiapp

func (m *rootModel) openPalette() {
	m.palette.SetQuery(m.searchQuery)
	m.palette.Open()
}

func (m *rootModel) syncLibrarySearchQuery(screens RootScreens) {
	if m.destination != MKLibrary || screens.LibrarySearchQuery == nil {
		return
	}
	query := screens.LibrarySearchQuery()
	if m.searchQuery != query {
		m.searchQuery = query
		if screens.SetSearchQuery != nil {
			// The palette query also feeds Registry state. Reuse the existing
			// screen contract, but only when the root value actually changed so
			// render-time reconciliation cannot create an invalidation loop.
			screens.SetSearchQuery(query)
		}
	}
	if m.palette.Query() != query {
		m.palette.SetQuery(query)
	}
}

func (m *rootModel) openPaletteForSearch() {
	m.palette.OpenForSearch(m.searchQuery)
}

func (m *rootModel) paletteItems() []PaletteItem {
	var items []PaletteItem
	if workspace := m.state.Workspace(); workspace != nil && workspace.ActiveLibraryID != nil && m.destination == MKLibrary {
		for _, mod := range workspace.ModsByLibraryID[*workspace.ActiveLibraryID] {
			modName := mod.Name
			items = append(items, PaletteItem{ID: "mod:" + mod.ID, Label: modName, Hint: "Locate", Group: "Mods", OnPick: func() {
				m.destination = MKLibrary
				if paletteTraceEnabled {
					paletteTrace("locate", map[string]any{"id": mod.ID, "available": m.screens.LocateMod != nil})
				}
				if m.screens.LocateMod != nil {
					m.screens.LocateMod(mod.ID)
				}
			}})
		}
	}
	items = append(items,
		PaletteItem{ID: "library", Label: "Library", Group: "Navigation", OnPick: func() { m.destination = MKLibrary }},
		PaletteItem{ID: "registry", Label: "Registry", Group: "Navigation", OnPick: func() { m.destination = MKRegistry }},
		PaletteItem{ID: "settings", Label: "Settings", Group: "Navigation", OnPick: func() { m.destination = MKSettings }},
		PaletteItem{ID: "tasks", Label: "Task Center", Group: "Navigation", OnPick: func() { m.showTasks = true }},
	)
	if workspace := m.state.Workspace(); workspace != nil && workspace.ActiveLibraryID != nil {
		items = append(items,
			PaletteItem{ID: "manage-library", Label: "Manage Library", Group: "Actions", OnPick: m.openManageLibrary},
			PaletteItem{ID: "sync", Label: "Sync", Group: "Actions", OnPick: m.sync},
		)
	}
	if m.screens.ImportArchives != nil {
		items = append(items, PaletteItem{ID: "import-archives", Label: "Import archives", Group: "Actions", OnPick: m.importArchives})
	}
	return items
}
