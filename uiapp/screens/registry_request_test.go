package screens

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/martes/modkeeper/backend/forge"
	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryRetryAfterAddonEndpointFails(t *testing.T) {
	var healthy atomic.Bool
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mods":
			fmt.Fprint(w, `{"data":[{"id":101,"guid":"fixture.mod","name":"Pinned Mod"}],"meta":{"last_page":1}}`)
		case "/addons":
			if !healthy.Load() {
				http.Error(w, "fixture unavailable", http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, `{"data":[{"id":201,"name":"Pinned Addon","is_detached":true}],"meta":{"last_page":1}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()
	service := forge.NewService(nil, func() (string, error) { return "4.0.11", nil })
	service.BaseURL = fixture.URL
	backend := &registryBackend{search: func(query string, mods, addons, perPage uint32) (*models.ForgeSearchResponse, error) {
		body, err := service.Search(query, int(mods), int(addons), int(perPage))
		if err != nil {
			return nil, err
		}
		var response models.ForgeSearchResponse
		err = json.Unmarshal(body, &response)
		return &response, err
	}}
	state := registryState(backend)
	tester := ui.NewTester(func(c *ui.Context) { RegistryView(c, state) }, 1200, 800)
	waitForText(t, tester, "Forge search failed")
	if tester.HasText("Pinned Mod") {
		t.Fatal("partial result was rendered after the add-on endpoint failed")
	}
	healthy.Store(true)
	if err := tester.Click("Retry Search"); err != nil {
		t.Fatal(err)
	}
	waitForText(t, tester, "Pinned Mod")
	if !tester.HasText("Pinned Addon") || tester.HasText("Forge search failed") {
		t.Fatalf("retry did not restore both result sets: %v", tester.Texts())
	}
}
