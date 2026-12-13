package uiapp

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
)

func windowMaterial(choice config.WindowBackdrop) mygo.Vibrancy {
	switch choice {
	case config.BackdropMica:
		return mygo.VibrancyMica
	case config.BackdropMicaAlt:
		return mygo.VibrancyTabbed
	case config.BackdropAcrylic:
		return mygo.VibrancyAcrylic
	default:
		return mygo.VibrancyNone
	}
}

// WindowEffectsAllowed follows changes to Windows accessibility preferences
// without losing the user's saved material.
func WindowEffectsAllowed(p ui.Preferences) bool {
	return !p.ReduceTransparency && !p.HighContrast
}

func (m *rootModel) bindWindowBackdrop(c *ui.Context, setMaterial func(mygo.Vibrancy), setTheme func(mygo.ThemeSource)) {
	// Sample the native surface once at creation, before applying Off. A
	// supported build can still lack a composition surface. After Off, MyGo's
	// live signal becomes false even on a fully capable window.
	material := c.Vibrancy()
	if !material.Peek() {
		setMaterial(mygo.VibrancyNone)
		return
	}
	active := c.WindowActive()
	requested := ui.NewSignal(mygo.VibrancyMica)
	source := mygo.ThemeSystem
	ui.Effect(func() {
		_ = m.revision.Get()
		m.mu.RLock()
		settings := m.settings
		m.mu.RUnlock()
		next := windowMaterial(settings.WindowBackdrop)
		if !WindowEffectsAllowed(c.Preferences()) {
			next = mygo.VibrancyNone
		}
		theme := mygo.ThemeSystem
		if next != mygo.VibrancyNone {
			switch settings.Theme {
			case config.ThemeDark:
				theme = mygo.ThemeDark
			case config.ThemeLight:
				theme = mygo.ThemeLight
			}
		}
		if theme != source {
			source = theme
			setTheme(theme)
		}
		if next != requested.Peek() {
			requested.Set(next)
			setMaterial(next)
		}
	})
	m.showBackdrop = func() bool {
		return requested.Get() != mygo.VibrancyNone && material.Get() && active.Get() && WindowEffectsAllowed(c.Preferences())
	}
	c.Root().Style(s.Dynamic(func() s.Attr {
		if m.showBackdrop() {
			return s.Background(s.Transparent)
		}
		return s.Attr{}
	}))
}
