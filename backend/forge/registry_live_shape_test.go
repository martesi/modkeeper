package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/martes/modkeeper/backend/models"
)

func TestSearchAcceptsForgeAddonWithoutGUID(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mods":
			fmt.Fprint(w, `{"data":[{"id":106,"guid":"com.example.mod","name":"Mod"}],"meta":{"last_page":1}}`)
		case "/addons":
			fmt.Fprint(w, `{"data":[{"id":241,"name":"Addon","mod_id":106,"is_detached":false,"mod":{"id":106,"guid":"com.example.mod","name":"Mod"}}],"meta":{"last_page":1}}`)
		default:
			http.NotFound(w, r)
		}
	})
	body, err := s.Search("", 1, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	var result models.ForgeSearchResponse
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Mods.Items) != 1 || len(result.Addons.Items) != 1 || result.Addons.Items[0].GUID != "" || result.Addons.Items[0].ParentModGUID == nil || *result.Addons.Items[0].ParentModGUID != "com.example.mod" {
		t.Fatalf("unexpected normalized response: %+v", result)
	}
}

func TestAddonWithoutGUIDCannotBeInstalledOrMatched(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"id":241,"name":"Addon","is_detached":true}}`)
	})
	for _, action := range []string{"installing", "matching"} {
		_, _, err := s.metadata(context.Background(), s.endpoint(), "addon", 241, 1, "4.0.11", action, false, func(models.TaskProgressStage, *float64) {})
		assertCode(t, err, "ParseError")
	}
}
