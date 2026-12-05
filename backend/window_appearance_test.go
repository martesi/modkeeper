package backend

import (
	"testing"

	"github.com/martes/modkeeper/backend/config"
)

func TestWindowAppearanceFollowsSavedTheme(t *testing.T) {
	tests := []struct {
		theme     config.ThemeMode
		wantTheme string
		wantMac   string
	}{
		{
			theme:     config.ThemeDark,
			wantTheme: "dark",
			wantMac:   "NSAppearanceNameDarkAqua",
		},
		{
			theme:     config.ThemeLight,
			wantTheme: "light",
			wantMac:   "NSAppearanceNameAqua",
		},
		{
			theme:     config.ThemeSystem,
			wantTheme: "system",
			wantMac:   "",
		},
	}
	for _, test := range tests {
		t.Run(string(test.theme), func(t *testing.T) {
			got := WindowAppearanceFor(test.theme)
			if got.ThemeName() != test.wantTheme {
				t.Fatalf("theme = %v, want %v", got.ThemeName(), test.wantTheme)
			}
			if got.MacAppearanceName() != test.wantMac {
				t.Fatalf("mac appearance = %q, want %q", got.MacAppearanceName(), test.wantMac)
			}
		})
	}
}
