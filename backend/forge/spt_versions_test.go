package forge

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
)

func TestForgeSPTVersionsCatalogueFollowsPagination(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/spt/versions" || q.Get("fields") != "version" || q.Get("sort") != "-version" || q.Get("per_page") != "50" {
			t.Errorf("unexpected catalogue request: %s", r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch q.Get("page") {
		case "1":
			fmt.Fprint(w, `{"data":[{"version":"4.0.11"},{"version":"4.0.10"}],"meta":{"last_page":2}}`)
		case "2":
			fmt.Fprint(w, `{"data":[{"version":"4.0.10"},{"version":"3.11.4"},{"version":""}],"meta":{"last_page":2}}`)
		default:
			t.Errorf("requested page %s past catalogue bounds", q.Get("page"))
		}
	})
	got, err := s.SPTVersions(t.Context())
	if want := []string{"4.0.11", "4.0.10", "3.11.4"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("catalogue = %v, %v; want %v", got, err, want)
	}
}
