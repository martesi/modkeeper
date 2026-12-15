package screens

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp/locales"
)

func TestRegistryLoadingKeepsVisibleResultsAndSearchFocus(t *testing.T) {
	for _, action := range []string{"query", "page"} {
		t.Run(action, func(t *testing.T) {
			type request struct {
				query string
				page  uint32
			}
			calls := make(chan request, 2)
			initial, refresh := make(chan struct{}), make(chan struct{})
			var first, second sync.Once
			defer first.Do(func() { close(initial) })
			defer second.Do(func() { close(refresh) })
			backend := &registryBackend{search: func(query string, page, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
				calls <- request{query, page}
				name := "Original fixture mod"
				if query != "" || page > 1 {
					<-refresh
					name = "New fixture mod"
				} else {
					<-initial
				}
				result := responseWithMod(name)
				result.Mods.Pagination = models.ForgePageInfo{CurrentPage: &page, LastPage: uint32Pointer(2)}
				result.Addons.Pagination = models.ForgePageInfo{CurrentPage: &addonPage, LastPage: uint32Pointer(2)}
				return result, nil
			}}
			state := registryState(backend)
			state.ShellLayout = true
			tester := ui.NewTester(func() { registryShellForTest(state) }, 1000, 720)
			waitForRequest := func(want request) {
				t.Helper()
				select {
				case got := <-calls:
					if got != want {
						t.Fatalf("Registry request = %+v; want %+v", got, want)
					}
				case <-time.After(time.Second):
					t.Fatalf("missing Registry request %+v", want)
				}
			}
			waitForRequest(request{"", 1})
			busy := func() ui.Rect {
				t.Helper()
				status, ok := tester.AccessByRole(ui.RoleStatus, locales.RegistryStatusLoading())
				if !ok || status.Bounds.H != 2 || status.Bounds.W <= 0 {
					t.Fatalf("missing slim accessible loading status: %+v", status)
				}
				return status.Bounds
			}
			track := busy()
			if tester.HasText(locales.RegistryEmptySearchTitle()) {
				t.Fatal("first load showed the search empty state")
			}
			if _, ok := tester.AccessByRole(ui.RoleScroll, locales.RegistryA11yResults()); ok {
				t.Fatal("loading placeholders appeared as accessible results")
			}
			initialFrame := tester.Image()
			first.Do(func() { close(initial) })
			waitForText(t, tester, "Original fixture mod")
			originalBounds, ok := tester.Find("Original fixture mod")
			if !ok {
				t.Fatal("missing original visible result")
			}
			nextPage := func(disabled bool) {
				t.Helper()
				next, ok := tester.AccessByRole(ui.RoleButton, locales.RegistryToolbarNextPage())
				if !ok || next.Disabled != disabled || next.Focusable == disabled {
					t.Fatalf("Next page disabled=%v while want %v: %+v", next.Disabled, disabled, next)
				}
			}
			nextPage(false)
			searchLabel := locales.RegistrySearchLabel()
			if err := tester.Click(searchLabel); err != nil {
				t.Fatal(err)
			}
			switch action {
			case "query":
				state.SetQuery("test")
				state.mu.Lock()
				state.debounceDeadline = time.Now().Add(time.Hour)
				state.mu.Unlock()
				tester.Frame()
				nextPage(true)
				if !tester.Focused(searchLabel) {
					t.Fatal("search lost keyboard focus during debounce")
				}
				state.mu.Lock()
				state.debounceDeadline = time.Now().Add(-time.Millisecond)
				state.mu.Unlock()
				state.Refresh()
				tester.Frame()
				waitForRequest(request{"test", 1})
				nextPage(true)
			case "page":
				if err := tester.Click(locales.RegistryToolbarNextPage()); err != nil {
					t.Fatal(err)
				}
				waitForRequest(request{"", 2})
			}
			duringRefresh, ok := tester.Find("Original fixture mod")
			if busy() != track || !ok || duringRefresh != originalBounds || tester.HasText("New fixture mod") {
				t.Fatalf("refresh moved or replaced active results: old=%+v current=%+v UI=%q", originalBounds, duringRefresh, tester.Texts())
			}
			for _, label := range []string{"Original fixture mod", locales.RegistryActionsInstallNamed("Original fixture mod")} {
				action, ok := tester.AccessByRole(ui.RoleButton, label)
				if !ok || !action.Disabled || action.Focusable {
					t.Fatalf("retained action %q can still receive input: %+v", label, action)
				}
			}
			if action == "page" {
				tester.ClickAt(ui.Point{X: duringRefresh.X + duringRefresh.W/2, Y: duringRefresh.Y + duringRefresh.H/2})
				if state.SelectedItem != nil || busy() != track {
					t.Fatal("retained card interrupted the new page request")
				}
			}
			progressFrame := tester.Image()
			x, y := int(track.X+track.W/8), int(track.Y+1)
			if initialFrame.At(x, y) == progressFrame.At(x, y) {
				t.Fatal("refresh failed to paint the inline progress indicator")
			}
			second.Do(func() { close(refresh) })
			waitForText(t, tester, "New fixture mod")
			for _, site := range tester.OwnedWrites() {
				if strings.Contains(site, "/screens/registry.go:") {
					t.Fatalf("Registry published a signal from render: %s", site)
				}
			}

			button, ok := tester.AccessByRole(ui.RoleButton, "New fixture mod")
			if !ok || button.Disabled || !button.Focusable {
				t.Fatalf("new result is not actionable: %+v", button)
			}
			if _, ok := tester.AccessByRole(ui.RoleStatus, locales.RegistryStatusLoading()); ok {
				t.Fatal("loading status remained after the result changed")
			}
			if action == "query" {
				nextPage(false)
				if !tester.Focused(searchLabel) {
					t.Fatal("search lost keyboard focus after the response")
				}
			}
		})
	}
}

func TestRegistryLoadingKeepsVisibleScrollPosition(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var complete sync.Once
	defer complete.Do(func() { close(release) })
	backend := &registryBackend{search: func(query string, page, addonPage, _ uint32) (*models.ForgeSearchResponse, error) {
		if query != "" {
			close(started)
			<-release
		}
		response := emptyResponse("4.0.11")
		for i := range 30 {
			response.Mods.Items = append(response.Mods.Items, searchItem(models.ForgeKindMod, uint32(i+1), fmt.Sprintf("Fixture mod %02d", i)))
		}
		response.Mods.Pagination = models.ForgePageInfo{CurrentPage: &page, LastPage: uint32Pointer(1)}
		response.Addons.Pagination = models.ForgePageInfo{CurrentPage: &addonPage, LastPage: uint32Pointer(1)}
		return response, nil
	}}
	state := registryState(backend)
	state.View = "list"
	tester := ui.NewTester(func() { registryPageForTest(state) }, 1024, 600)
	waitForText(t, tester, "Fixture mod 00")
	scroller, ok := tester.AccessByRole(ui.RoleScroll, locales.RegistryA11yResults())
	if !ok {
		t.Fatal("missing results scroller")
	}
	const marker = "Fixture mod 09"
	before, _ := tester.Find(marker)
	tester.Scroll(ui.Point{X: scroller.Bounds.X + 30, Y: scroller.Bounds.Y + 30}, 0, 240)
	scrolled, ok := tester.Find(marker)
	if !ok || scrolled.Y >= before.Y {
		t.Fatalf("fixture did not scroll: initial=%+v scrolled=%+v", before, scrolled)
	}
	state.SubmitSearch("replacement")
	tester.Frame()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("replacement search did not start")
	}
	busy, ok := tester.Find(marker)
	if !ok || busy.Y != scrolled.Y {
		t.Fatalf("loading replaced the results scroll position: scrolled=%+v loading=%+v", scrolled, busy)
	}
	complete.Do(func() { close(release) })
	waitForRegistryAsync(t, state)
	tester.Frame()
	ready, ok := tester.Find(marker)
	if !ok || ready.Y != scrolled.Y {
		t.Fatalf("new results replaced the scroll position: scrolled=%+v ready=%+v", scrolled, ready)
	}
}
