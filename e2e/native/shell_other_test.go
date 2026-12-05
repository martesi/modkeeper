//go:build !linux

package native

import "testing"

func TestShellNavigationCollapseUsesPointerAndKeyboard(t *testing.T) {
	t.Skip("native X11 input journey runs on Linux with Xvfb and xdotool")
}
