package backend

import "testing"

func TestApplyWindowEffectAcceptsThemeChangesWithoutFailing(t *testing.T) {
	// Accept both explicit and system-derived themes.
	if err := (&App{}).ApplyWindowEffect(nil); err != nil {
		t.Fatalf("nil theme: %v", err)
	}
	dark := true
	if err := (&App{}).ApplyWindowEffect(&dark); err != nil {
		t.Fatalf("explicit theme: %v", err)
	}
}
