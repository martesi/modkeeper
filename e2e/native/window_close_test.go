//go:build linux

package native

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/ebitengine/purego"
)

// Xlib's XClientMessageEvent uses C unsigned long for IDs and long for payload.
type x11ClientMessage struct {
	eventType   int32
	serial      uintptr
	sendEvent   int32
	display     uintptr
	window      uintptr
	messageType uintptr
	format      int32
	data        [5]int
}

func requestNativeWindowClose(t *testing.T, xserver xvfbProcess, pid int, window string) {
	t.Helper()
	if err := xserver.verify(); err != nil {
		t.Fatal(err)
	}
	verifyWindowPID(t, window, pid)
	id, err := strconv.ParseUint(window, 10, 32)
	if err != nil || id == 0 {
		t.Fatalf("invalid X11 window ID %q: %v", window, err)
	}
	protocols, err := exec.Command("xprop", "-id", window, "WM_PROTOCOLS").CombinedOutput()
	if err != nil || !strings.Contains(string(protocols), "WM_DELETE_WINDOW") {
		t.Fatalf("window %s did not advertise WM_DELETE_WINDOW: %s (%v)", window, protocols, err)
	}
	lib, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatalf("load Xlib for the native close request: %v", err)
	}
	defer purego.Dlclose(lib)
	var openDisplay func(string) uintptr
	var closeDisplay func(uintptr) int32
	var internAtom func(uintptr, string, int32) uintptr
	var sendEvent func(uintptr, uintptr, int32, int, *x11ClientMessage) int32
	purego.RegisterLibFunc(&openDisplay, lib, "XOpenDisplay")
	purego.RegisterLibFunc(&closeDisplay, lib, "XCloseDisplay")
	purego.RegisterLibFunc(&internAtom, lib, "XInternAtom")
	purego.RegisterLibFunc(&sendEvent, lib, "XSendEvent")

	display := openDisplay(xserver.display)
	if display == 0 {
		t.Fatalf("open verified Xvfb display %s for close request", xserver.display)
	}
	defer closeDisplay(display)
	wmProtocols := internAtom(display, "WM_PROTOCOLS", 1)
	wmDelete := internAtom(display, "WM_DELETE_WINDOW", 1)
	if wmProtocols == 0 || wmDelete == 0 {
		t.Fatal("verified Xvfb display does not have the window close protocol atoms")
	}
	// With no window manager, send the ICCCM delete request directly. Unlike
	// destroying the window, this runs the application's native close handler.
	const clientMessage = 33
	event := x11ClientMessage{
		eventType: clientMessage, sendEvent: 1, display: display, window: uintptr(id),
		messageType: wmProtocols, format: 32, data: [5]int{int(wmDelete)},
	}
	if sendEvent(display, uintptr(id), 0, 0, &event) == 0 {
		t.Fatal("XSendEvent rejected WM_DELETE_WINDOW")
	}
}
