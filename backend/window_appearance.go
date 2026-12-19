package backend

import (
	"github.com/martes/modkeeper/backend/config"
)

// WindowAppearance is the framework-neutral native appearance derived from
// the saved theme. The desktop entrypoint reads this at startup.
type WindowAppearance struct {
	Theme         string
	MacAppearance string
}

// ThemeName returns the neutral theme name: system, light, or dark. These names
// map directly to the corresponding appearance options in the selected UI framework.
func (appearance WindowAppearance) ThemeName() string {
	return appearance.Theme
}

// MacAppearanceName returns an Apple appearance name, such as
// NSAppearanceNameAqua or NSAppearanceNameDarkAqua. The empty name means the
// platform default, which preserves system appearance.
func (appearance WindowAppearance) MacAppearanceName() string {
	return appearance.MacAppearance
}

// WindowAppearanceFor maps a persisted theme to framework-neutral appearance values.
// System follows the OS theme; light and dark pin the appearance.
func WindowAppearanceFor(theme config.ThemeMode) WindowAppearance {
	switch theme {
	case config.ThemeDark:
		return WindowAppearance{
			Theme:         "dark",
			MacAppearance: "NSAppearanceNameDarkAqua",
		}
	case config.ThemeLight:
		return WindowAppearance{
			Theme:         "light",
			MacAppearance: "NSAppearanceNameAqua",
		}
	default:
		return WindowAppearance{
			Theme:         "system",
			MacAppearance: "",
		}
	}
}
