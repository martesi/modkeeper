//go:build !windows && !server

package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/config"
	"github.com/martes/modkeeper/uiapp"
	"github.com/martes/modkeeper/uiapp/locales"
	"github.com/martes/modkeeper/uiapp/testkit"
)

func TestWindowBackdropAbsentOutsideWindows(t *testing.T) {
	if initialWindowMaterial() != mygo.VibrancyNone {
		t.Fatal("non-Windows desktop requested a material")
	}
	f := testkit.NewFixture(t)
	if _, err := f.App.SaveAppearance(config.AppearancePatch{WindowBackdrop: config.BackdropAcrylic}); err != nil {
		t.Fatal(err)
	}
	bus := uiapp.NewEventBus()
	uiapp.RegisterRootScreens(desktopRootScreens)
	view := uiapp.NewDesktopRootView(uiapp.NewDesktopBackend(f.App, bus), bus, nil)
	tt := ui.NewTester(view, 1200, 800)
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && !tt.HasText("Add Mod"); {
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	if err := tt.Click(locales.CommonNavSettings()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.SettingsAppearanceLabel()) || tt.HasText(locales.SettingsBackdropLabel()) || tt.HasText(locales.SettingsBackdropAcrylic()) {
		t.Fatalf("unexpected non-Windows Settings: %q", tt.Texts())
	}
}
