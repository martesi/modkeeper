package logic

import (
	"math"
	"strconv"
	"strings"
)

// AccentSwatch is a named value from the shared settings accent palette.
type AccentSwatch struct {
	Name  string
	Value string
}

// AccentSwatches mirrors the frontend palette values.
var AccentSwatches = []AccentSwatch{{"Default", "default"}, {"Pink", "#e91e63"}, {"Blue", "#6c8ef5"}, {"Green", "#3ecf8e"}, {"Orange", "#f5a35c"}}

const lightForeground = "#ffffff"
const darkForeground = "#1b1c22"
const blackForeground = "#000000"

func hexChannels(hex string) ([3]int, bool) {
	var out [3]int
	v := strings.TrimPrefix(hex, "#")
	if len(v) == 3 {
		v = string([]byte{v[0], v[0], v[1], v[1], v[2], v[2]})
	}
	if len(v) != 6 {
		return out, false
	}
	for i := 0; i < 3; i++ {
		n, e := strconv.ParseInt(v[i*2:i*2+2], 16, 0)
		if e != nil {
			return out, false
		}
		out[i] = int(n)
	}
	return out, true
}
func channelLinear(c int) float64 {
	x := float64(c) / 255
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

// RelativeLuminance computes WCAG relative luminance for 3- or 6-digit hex colors.
func RelativeLuminance(hex string) float64 {
	c, ok := hexChannels(hex)
	if !ok {
		return 0
	}
	return .2126*channelLinear(c[0]) + .7152*channelLinear(c[1]) + .0722*channelLinear(c[2])
}

// ContrastRatio returns the WCAG contrast ratio between two hex colors.
func ContrastRatio(a, b string) float64 {
	la, lb := RelativeLuminance(a), RelativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + .05) / (lb + .05)
}

// ContrastOn selects the better supported foreground, with black as the 4.5:1 fallback.
func ContrastOn(hex string) string {
	fg := lightForeground
	if ContrastRatio(hex, lightForeground) < ContrastRatio(hex, darkForeground) {
		fg = darkForeground
	}
	if ContrastRatio(hex, fg) < 4.5 {
		return blackForeground
	}
	return fg
}
func mixHex(hex, target string, amount float64) string {
	a, okA := hexChannels(hex)
	b, okB := hexChannels(target)
	if !okA || !okB {
		return target
	}
	out := "#"
	for i := 0; i < 3; i++ {
		n := int(math.Floor(float64(a[i]) + float64(b[i]-a[i])*amount + 0.5))
		out += strings.ToLower(strconv.FormatInt(int64(n+256), 16)[1:])
	}
	return out
}

// AccentForBackground minimally mixes a low-contrast accent toward black or white in 20 steps.
func AccentForBackground(hex, background string, target float64) string {
	if target == 0 {
		target = 4.5
	}
	if ContrastRatio(hex, background) >= target {
		return hex
	}
	shade := "#ffffff"
	if RelativeLuminance(background) > .5 {
		shade = "#000000"
	}
	for step := 1; step <= 20; step++ {
		mixed := mixHex(hex, shade, float64(step)/20)
		if ContrastRatio(mixed, background) >= target {
			return mixed
		}
	}
	return shade
}
