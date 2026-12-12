package uiapp

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/logic"
)

// MKColor stores an RGBA color as 0xRRGGBBAA.
type MKColor uint32

// MKAccentPalette describes one of the accent choices shown in Settings.
type MKAccentPalette struct {
	Name  string
	Color MKColor
}

// MKTheme contains the design tokens shared by the native and browser views.
type MKTheme struct {
	Dark bool

	Background      MKColor
	Foreground      MKColor
	Surface         MKColor
	SurfaceHover    MKColor
	Border          MKColor
	BorderStrong    MKColor
	Muted           MKColor
	MutedForeground MKColor
	Primary         MKColor
	PrimaryText     MKColor
	Secondary       MKColor
	SecondaryText   MKColor
	Danger          MKColor
	Success         MKColor
	Warning         MKColor
	Ring            MKColor

	FontBody    float32
	FontSmall   float32
	FontHeading float32

	SpaceUnit float32
	Radius    float32
}

// MKLight returns the light ModKeeper theme.
func MKLight() MKTheme {
	return MKTheme{
		Background: 0xf3f4f6ff, Foreground: 0x18181bff, Surface: 0xffffffe6,
		SurfaceHover: 0xe9ebf0ff, Border: 0x00000012, BorderStrong: 0x00000024,
		Muted: 0x00000009, MutedForeground: 0x52525bff, Primary: 0x0067c0ff,
		PrimaryText: 0xffffffff, Secondary: 0xffffffdd, SecondaryText: 0x18181bff,
		Danger: 0xc42b1cff, Success: 0x1f9d55ff, Warning: 0xc27a00ff, Ring: 0x0067c0ff,
		FontBody: 13, FontSmall: 12, FontHeading: 20, SpaceUnit: 4, Radius: 8,
	}
}

// MKDark returns the dark ModKeeper theme.
func MKDark() MKTheme {
	return MKTheme{
		Dark: true, Background: 0x202020ff, Foreground: 0xf1f2f6ff, Surface: 0x292a30ff,
		SurfaceHover: 0x34353cff, Border: 0x45464fff, BorderStrong: 0x555761ff,
		Muted: 0xffffff09, MutedForeground: 0xa9adbbff, Primary: 0x4cc2ffff,
		PrimaryText: 0x00213bff, Secondary: 0x303137ff, SecondaryText: 0xf1f2f6ff,
		Danger: 0xff6a5cff, Success: 0x3ecf8eff, Warning: 0xf5a35cff, Ring: 0x4cc2ffff,
		FontBody: 13, FontSmall: 12, FontHeading: 20, SpaceUnit: 4, Radius: 8,
	}
}

// MKResolveAppearance resolves the app appearance and accent at the app boundary.
// The returned theme is ready to pass to screen builders and MKMyGoTheme.
func MKResolveAppearance(mode string, systemDark bool, accent string) MKTheme {
	dark := mode == "dark" || mode == "system" && systemDark
	theme := MKLight()
	if dark {
		theme = MKDark()
	}
	return theme.WithAccent(accent)
}

// Deprecated: use MKResolveAppearance.
func MKResolveTheme(mode string, systemDark bool, accent string) MKTheme {
	return MKResolveAppearance(mode, systemDark, accent)
}

// MKAccentPalettes returns the shared settings palette.
func MKAccentPalettes() []MKAccentPalette {
	out := make([]MKAccentPalette, 0, len(logic.AccentSwatches))
	for _, swatch := range logic.AccentSwatches {
		if swatch.Value == "default" {
			continue
		}
		out = append(out, MKAccentPalette{Name: accentSwatchLabel(swatch.Value), Color: parseHexColor(swatch.Value)})
	}
	return out
}

// WithAccent accepts either a display name or the persisted setting value.
// The default swatch restores the mode-specific built-in accent tokens.
func (t MKTheme) WithAccent(value string) MKTheme {
	value = strings.TrimSpace(value)
	if strings.EqualFold(value, "default") {
		defaults := MKLight()
		if t.Dark {
			defaults = MKDark()
		}
		t.Primary = defaults.Primary
		t.PrimaryText = defaults.PrimaryText
		t.Ring = defaults.Ring
		return t
	}
	for _, swatch := range logic.AccentSwatches {
		if strings.EqualFold(value, swatch.Name) || strings.EqualFold(value, swatch.Value) {
			base := strings.TrimPrefix(swatch.Value, "#")
			adjusted := logic.AccentForBackground("#"+base, hexString(t.Background), 4.5)
			t.Primary = parseHexColor(adjusted)
			t.Ring = t.Primary
			t.PrimaryText = parseHexColor(logic.ContrastOn(adjusted))
			return t
		}
	}
	return t
}

func accentSwatchColor(theme MKTheme, value string) MKColor {
	if strings.EqualFold(strings.TrimSpace(value), "default") {
		return theme.WithAccent("default").Primary
	}
	return parseHexColor(value)
}

// MKMyGoTheme maps every control token to MyGo's active window theme.
func MKMyGoTheme(t MKTheme) *ui.Theme {
	base := ui.LightTheme()
	if t.Dark {
		base = ui.DarkTheme()
	}
	base.Dark = t.Dark
	base.Background = color(t.Background)
	base.Surface = color(t.Surface)
	base.SurfaceHover = color(t.SurfaceHover)
	base.SurfacePressed = color(t.SurfaceHover).Mix(color(t.Foreground), 0.08)
	base.Border = color(t.Border)
	base.Text = color(t.Foreground)
	base.TextMuted = color(t.MutedForeground)
	base.Accent = color(t.Primary)
	base.AccentHover = color(t.Primary)
	base.AccentPressed = color(t.Primary)
	base.AccentText = color(t.PrimaryText)
	base.InactiveAccent = color(t.Primary)
	base.Danger = color(t.Danger)
	base.Warning = color(t.Warning)
	base.Success = color(t.Success)
	base.Focus = color(t.Ring)
	base.Radius = t.Radius
	base.Spacing = t.SpaceUnit
	base.FontSize = t.FontBody
	base.Font = "Inter, Segoe UI, Arial, Liberation Sans, DejaVu Sans, sans-serif"
	base.Inverse = color(t.Foreground)
	base.InverseText = color(t.Background)
	return base
}

// PageColor returns the page background token.
func (t MKTheme) PageColor() uint32 { return uint32(t.Background) }

// TextColor returns the primary foreground token.
func (t MKTheme) TextColor() uint32 { return uint32(t.Foreground) }

// SurfaceColor returns the panel and control surface token.
func (t MKTheme) SurfaceColor() uint32 { return uint32(t.Surface) }

// AccentColor returns the current accent token.
func (t MKTheme) AccentColor() uint32 { return uint32(t.Primary) }

func color(value MKColor) s.Color {
	return s.RGBA(uint8(value>>24), uint8(value>>16), uint8(value>>8), float32(uint8(value))/255)
}

func parseHexColor(value string) MKColor {
	n, _ := strconv.ParseUint(strings.TrimPrefix(value, "#"), 16, 32)
	return MKColor(n<<8 | 0xff)
}

func hexString(value MKColor) string {
	return "#" + strings.ToLower(strconv.FormatUint(uint64(value>>8)|0x1000000, 16)[1:])
}

// Compatibility shims for screen code written against the original design API.
// Deprecated: use MKColor.
type Color = MKColor

// Deprecated: use MKTheme.
type Theme = MKTheme

// Deprecated: use MKAccentPalette.
type AccentPalette = MKAccentPalette

// Deprecated: use MKLight.
func Light() Theme { return MKLight() }

// Deprecated: use MKDark.
func Dark() Theme { return MKDark() }

// Deprecated: use MKAccentPalettes for custom swatches. This compatibility
// list keeps the historical Default option; WithAccent("default") resolves it
// from the current mode instead of using this light-mode display color.
func AccentPalettes() []AccentPalette {
	return append([]AccentPalette{{Name: locales.SettingsAccentDefault(), Color: MKLight().Primary}}, MKAccentPalettes()...)
}

func accentSwatchLabel(value string) string {
	switch value {
	case "#e91e63":
		return locales.SettingsAccentPink()
	case "#6c8ef5":
		return locales.SettingsAccentBlue()
	case "#3ecf8e":
		return locales.SettingsAccentGreen()
	case "#f5a35c":
		return locales.SettingsAccentOrange()
	default:
		return locales.SettingsAccentDefault()
	}
}
