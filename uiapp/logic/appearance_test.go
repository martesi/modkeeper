package logic

import "testing"

func TestContrastAwareAppearanceAndPalette(t *testing.T) {
	if ContrastOn("#3ecf8e") != "#1b1c22" || ContrastOn("#00828d") != "#ffffff" {
		t.Fatal("foreground selection failed")
	}
	if ratio := ContrastRatio("#0067c0", "#ffffff"); ratio < 4.5 {
		t.Fatalf("contrast ratio = %f", ratio)
	}
	if len(AccentSwatches) != 5 || AccentSwatches[1].Value != "#e91e63" {
		t.Fatalf("palette = %#v", AccentSwatches)
	}
}

func TestAccentAdjustmentParityForBothCanvases(t *testing.T) {
	for _, accent := range []string{"#3ecf8e", "#f5a35c", "#e91e63"} {
		for _, background := range []string{"#f3f3f3", "#202020"} {
			adjusted := AccentForBackground(accent, background, 4.5)
			if ratio := ContrastRatio(adjusted, background); ratio < 4.5 {
				t.Errorf("adjusted %s on %s gives contrast %v", adjusted, background, ratio)
			}
			if ratio := ContrastRatio(adjusted, ContrastOn(adjusted)); ratio < 4.5 {
				t.Errorf("adjusted foreground contrast %v for %s", ratio, adjusted)
			}
		}
	}
	if got := AccentForBackground("#0067c0", "#f3f3f3", 4.5); got != "#0067c0" {
		t.Fatalf("already-readable accent changed to %s", got)
	}
}
