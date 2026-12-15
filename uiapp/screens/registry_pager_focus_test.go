package screens

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryPagerKeyboardFocus(t *testing.T) {
	next, previous := locales.RegistryToolbarNextPage(), locales.RegistryToolbarPrevPage()
	for _, action := range []string{"forward", "compact", "tab", "shift-tab", "pointer", "pointer-page", "failure", "superseded"} {
		t.Run(action, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			var hold sync.Once
			resume := sync.OnceFunc(func() { close(release) })
			defer resume()
			backend := &registryBackend{search: func(query string, page, addon, _ uint32) (*models.ForgeSearchResponse, error) {
				if page == 2 {
					fail := false
					hold.Do(func() {
						close(started)
						<-release
						fail = action == "failure"
					})
					if fail {
						return nil, errors.New("Forge returned HTTP 503")
					}
				}
				result := responseWithMod(fmt.Sprintf("Fixture %s%d", query, page))
				result.Mods.Pagination = models.ForgePageInfo{CurrentPage: &page, LastPage: uint32Pointer(3)}
				result.Addons.Pagination.CurrentPage = &addon
				return result, nil
			}}
			state := registryState(backend)
			state.ShellLayout = true
			width := float32(1200)
			if action == "compact" {
				width = 440
			}
			tester := ui.NewTester(func() { registryShellForTest(state) }, width, 620)
			waitForText(t, tester, "Fixture 1")
			focus := func(want string) {
				t.Helper()
				tester.Frame()
				for _, n := range tester.AccessAll() {
					if n.Focused {
						if n.Name != want || n.Offscreen {
							t.Fatalf("want visible focus %q; got %+v", want, n)
						}
						return
					}
				}
				t.Fatalf("focus lost; want %q; UI=%q", want, tester.Texts())
			}
			tab := func(mods ui.Modifiers, want string) {
				t.Helper()
				tester.Key(mods, ui.KeyTab)
				focus(want)
			}
			click := func(name string) {
				t.Helper()
				if err := tester.Click(name); err != nil {
					t.Fatal(err)
				}
			}
			if action == "pointer-page" {
				click(next)
			} else {
				for i := 0; i < 12; i++ {
					tester.Key(0, ui.KeyTab)
					if n, _ := tester.AccessByRole(ui.RoleButton, next); n.Focused {
						break
					}
				}
				focus(next)
				tester.Key(0, ui.KeyEnter)
			}
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("page 2 not requested")
			}
			tester.Frame()
			label := locales.RegistryToolbarPageInfo(2, 3)
			if n, ok := tester.AccessByRole(ui.RoleText, label); !ok || n.Focused != (action != "pointer-page") {
				t.Fatalf("page text while loading: %+v", n)
			}
			for _, button := range []string{previous, next} {
				if n, ok := tester.AccessByRole(ui.RoleButton, button); !ok || !n.Disabled || n.Focusable {
					t.Fatalf("busy pager: %+v", n)
				}
			}
			var moved string
			switch action {
			case "tab":
				moved = locales.RegistrySearchLabel()
				tab(0, moved)
			case "shift-tab":
				moved = locales.RegistryToolbarGridView()
				tab(ui.Shift, moved)
			case "pointer":
				moved = locales.RegistrySearchLabel()
				click(moved)
				focus(moved)
			case "superseded":
				state.SubmitSearch("new")
				waitForText(t, tester, "Fixture new1")
			case "forward", "compact":
				tester.Key(0, ui.KeyEnter)
				focus(label)
			}
			resume()
			waitForRegistryAsync(t, state)
			tester.Frame()
			if action == "superseded" {
				if !tester.HasText("Fixture new1") || tester.HasText("Fixture 2") {
					t.Fatalf("stale page won: %q", tester.Texts())
				}
			} else if action != "failure" && !tester.HasText("Fixture 2") {
				t.Fatalf("missing page 2 after response: %q", tester.Texts())
			}
			if moved != "" {
				focus(moved)
				return
			}
			switch action {
			case "pointer-page", "superseded":
				if n, _ := tester.AccessByRole(ui.RoleButton, next); n.Focused {
					t.Fatalf("unexpected focus restoration: %+v", n)
				}
			case "failure":
				focus(label)
				tab(0, locales.RegistryStatusRetrySearch())
				tester.Key(0, ui.KeyEnter)
				waitForText(t, tester, "Fixture 2")
				if n, _ := tester.AccessByRole(ui.RoleButton, next); n.Focused {
					t.Fatal("retry stole focus for the failed request")
				}
			default:
				focus(next)
				tab(0, "Fixture 2")
				tab(ui.Shift, next)
				tab(ui.Shift, previous)
				tab(0, next)
				tester.Key(0, ui.KeyEnter)
				waitForText(t, tester, "Fixture 3")
				focus(locales.RegistryToolbarPageInfo(3, 3))
				tester.Key(0, ui.KeyEnter)
				focus(locales.RegistryToolbarPageInfo(3, 3))
				tab(ui.Shift, previous)
				tester.Key(0, ui.KeyEnter)
				waitForText(t, tester, "Fixture 2")
				focus(previous)
				tester.Key(0, ui.KeyEnter)
				waitForText(t, tester, "Fixture 1")
				focus(locales.RegistryToolbarPageInfo(1, 3))
				tab(0, next)
				if got := backend.searchCalls.Load(); got != 5 {
					t.Fatalf("issued %d searches; want pages 1,2,3,2,1", got)
				}
			}
		})
	}
}
