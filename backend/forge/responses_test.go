package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/internal/testnetwork"
)

func TestAddonDetailResolvesIncompleteParent(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/addon/2" {
			if r.URL.Query().Get("include") != "mod" {
				t.Error("missing include")
			}
			fmt.Fprint(w, `{"data":{"id":2,"guid":"a","name":"addon","mod_id":1}}`)
			return
		}
		fmt.Fprint(w, `{"data":{"id":1,"guid":"p","name":"parent"}}`)
	})
	o, stale, err := s.detail(context.Background(), s.endpoint(), "addon", 2, false)
	if err != nil || stale {
		t.Fatal(err)
	}
	if o["parent"].(object)["guid"] != "p" {
		t.Fatal(o)
	}
}
func TestModDetailWireUsesCamelCaseAndExplicitNulls(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"id":1,"guid":"g","name":"n","detail_url":"url","fika_compatibility":true}}`)
	})
	body, err := s.Detail("mod", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"detailUrl":"url"`, `"fikaCompatibility":true`, `"parent":null`, `"description":null`, `"stale":false`} {
		if !strings.Contains(string(body), field) {
			t.Fatalf("missing %s: %s", field, body)
		}
	}
}
func TestFindVersionReadsLaterPagesAndCapsAt100(t *testing.T) {
	count := 0
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		count++
		if r.URL.Query().Get("page") == "2" {
			fmt.Fprint(w, `{"data":[{"id":9,"version":"1","link":"url","content_length":0}]}`)
		} else {
			fmt.Fprint(w, `{"data":[],"meta":{"last_page":200}}`)
		}
	})
	v, stale, err := s.findVersion(context.Background(), s.endpoint(), "mod", 1, 9, "4", false)
	if err != nil || stale || v["id"] != uint64(9) || count != 2 {
		t.Fatal(v, stale, err, count)
	}
	// Cached pages keep the test below the network quota while verifying the cap.
	for p := 3; p <= 100; p++ {
		u := fmt.Sprintf("%s/mod/1/versions?filter%%5Bspt_version%%5D=4&include=dependencies&page=%d&per_page=50", s.BaseURL, p)
		s.Client.cache[u] = CachedResponse{time.Now(), json.RawMessage(`{"data":[]}`)}
	}
	_, _, err = s.findVersion(context.Background(), s.endpoint(), "mod", 1, 10, "4", false)
	assertCode(t, err, "ParseError")
	if count != 2 {
		t.Fatal("pagination cap failed", count)
	}
}
func TestDownloadSizeMismatchRemovesGeneratedArchive(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "abc") })
	root := t.TempDir()
	v := object{"itemId": uint64(1), "id": uint64(2), "link": s.BaseURL + "/a.zip", "contentLength": uint64(4)}
	_, err := s.downloadArchive(context.Background(), v, root, func(models.TaskProgressStage, *float64) {})
	assertCode(t, err, "ParseError")
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestDownloadVersionBlocksMetadataDerivedArchiveURLBeforeTransport(t *testing.T) {
	t.Setenv(testnetwork.PolicyEnv, "")
	if !testnetwork.Enabled() {
		t.Fatal("Go test binary did not enable the default loopback-only policy")
	}

	metadataLink := "https://files.sp-mod.com/mods/metadata/archive.zip"
	var apiRequests atomic.Int32
	service := testService(t, func(w http.ResponseWriter, r *http.Request) {
		apiRequests.Add(1)
		switch r.URL.Path {
		case "/mod/1":
			fmt.Fprint(w, `{"data":{"id":1,"guid":"g","name":"Example"}}`)
		case "/mod/1/versions":
			fmt.Fprintf(w, `{"data":[{"id":2,"version":"1.0.0","link":%q,"content_length":3}]}`, metadataLink)
		default:
			t.Errorf("unexpected Forge fixture path %q", r.URL.Path)
		}
	})
	probe := &forgeTransportProbe{}
	service.Client.HTTP.Transport = probe.transport()

	stageRoot := filepath.Join(t.TempDir(), "archive-stage")
	completed := make(chan error, 1)
	released := make(chan string, 1)
	var installCalls atomic.Int32
	service.Hooks = InstallHooks{
		Admit: func(ForgeDownloadVersionInput, context.CancelFunc) (string, string, models.OperationAccepted, error) {
			return "4.0.11", stageRoot, models.OperationAccepted{
				Accepted: true, ExecutionID: "inert-forge-download", AdmissionCursor: 1, ServerEpoch: "fixture",
			}, nil
		},
		Install: func(context.Context, ForgeDownloadVersionInput, string, InstallMetadata, *AddonConstraint, Progress) error {
			installCalls.Add(1)
			return nil
		},
		SendProgress: func(models.TaskProgressEvent) error { return nil },
		Complete:     func(_ ForgeDownloadVersionInput, _ models.OperationAccepted, err error) { completed <- err },
		Release:      func(taskID string) { released <- taskID },
	}
	if _, err := service.DownloadVersion(ForgeDownloadVersionInput{
		TaskID: "inert-task", LibraryID: "fixture-library", Kind: "mod", ItemID: 1, VersionID: 2,
	}); err != nil {
		t.Fatalf("metadata download was not admitted: %v", err)
	}
	select {
	case err := <-completed:
		assertCode(t, err, "IOError")
		if !strings.Contains(err.Error(), "test network policy") {
			t.Fatalf("metadata archive error = %v, want policy rejection", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("metadata archive request did not complete")
	}
	select {
	case taskID := <-released:
		if taskID != "inert-task" {
			t.Fatalf("released task = %q, want inert-task", taskID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("metadata archive task was not released")
	}
	if apiRequests.Load() != 2 {
		t.Fatalf("loopback Forge fixture received %d metadata requests, want detail and versions", apiRequests.Load())
	}
	if installCalls.Load() != 0 {
		t.Fatalf("install hook ran %d times after the metadata URL was rejected", installCalls.Load())
	}
	probe.assertUnused(t)
	if _, err := os.Stat(stageRoot); !os.IsNotExist(err) {
		t.Fatalf("rejected metadata URL created archive staging root: %v", err)
	}
}

func TestMatchInstalledModPassesSelectedIdentityAndAddonConstraint(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "versions") {
			fmt.Fprint(w, `{"data":[{"id":2,"version":"1.2.0","link":"url","content_length":0}]}`)
		} else {
			fmt.Fprint(w, `{"data":{"id":1,"guid":"a","name":"addon","mod_version_constraint":"^1.0","mod":{"id":3,"guid":"p","name":"parent"}}}`)
		}
	})
	s.Hooks.AssertLibrary = func(id string) error {
		if id != "l" {
			t.Fatal(id)
		}
		return nil
	}
	s.Hooks.Match = func(input ForgeMatchInstalledModInput, m InstallMetadata, c *AddonConstraint) (*models.LibraryWorkspace, error) {
		if input.InstalledModID != "local" || m.ForgeGUID != "a" || m.Version != "1.2.0" || c == nil || *c.ParentForgeID != 3 || *c.ParentGUID != "p" || *c.VersionConstraint != "^1.0" {
			t.Fatal(input, m, c)
		}
		return &models.LibraryWorkspace{}, nil
	}
	_, err := s.MatchInstalledMod(ForgeMatchInstalledModInput{LibraryID: "l", InstalledModID: "local", Kind: "addon", ItemID: 1, VersionID: 2})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMatchInstalledModFailsClosedWithoutMatchHook(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "versions") {
			fmt.Fprint(w, `{"data":[{"id":2,"version":"1.2.0","link":"url","content_length":0}]}`)
			return
		}
		fmt.Fprint(w, `{"data":{"id":1,"guid":"a","name":"mod"}}`)
	})
	s.Hooks.AssertLibrary = func(string) error { return nil }
	_, err := s.MatchInstalledMod(ForgeMatchInstalledModInput{LibraryID: "l", InstalledModID: "local", Kind: "mod", ItemID: 1, VersionID: 2})
	assertCode(t, err, "Unexpected")
}

func TestStaleMetadataCannotInstallOrMatch(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	u := s.BaseURL + "/mod/1"
	s.Client.cache[u] = CachedResponse{time.Now().Add(-48 * time.Hour), json.RawMessage(`{"data":{"id":1,"guid":"g","name":"n"}}`)}
	for _, action := range []string{"installing", "matching"} {
		_, _, err := s.metadata(context.Background(), s.endpoint(), "mod", 1, 2, "4", action, false, func(models.TaskProgressStage, *float64) {})
		assertCode(t, err, "IOError")
	}
}
func TestRateQuotaWaitsForTenSecondAndMinuteWindows(t *testing.T) {
	for _, n := range []int{40, 200} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			c := NewClient()
			window := 10 * time.Second
			if n == 200 {
				window = time.Minute
			}
			stamp := time.Now().Add(-window + 20*time.Millisecond)
			for i := 0; i < n; i++ {
				c.requests = append(c.requests, stamp)
			}
			start := time.Now()
			if err := c.acquire(context.Background()); err != nil {
				t.Fatal(err)
			}
			if time.Since(start) < 10*time.Millisecond {
				t.Fatal("quota did not wait")
			}
		})
	}
}
func TestRedirectHopBound(t *testing.T) {
	count := 0
	s := testService(t, func(w http.ResponseWriter, r *http.Request) { count++; http.Redirect(w, r, "/again", 302) })
	_, err := s.Client.Get(s.BaseURL)
	assertCode(t, err, "IOError")
	if count != 10 {
		t.Fatal(count)
	}
}

func TestRedirectDoesNotDowngradeHTTPS(t *testing.T) {
	c := NewClient()
	from, _ := http.NewRequest(http.MethodGet, "https://example.test/start", nil)
	to, _ := http.NewRequest(http.MethodGet, "http://example.test/end", nil)
	if err := c.HTTP.CheckRedirect(to, []*http.Request{from}); err != http.ErrUseLastResponse {
		t.Fatalf("expected HTTPS downgrade to be refused, got %v", err)
	}
}

func TestSingleResponseObjectsEmbedStale(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	expired := time.Now().Add(-2 * cacheTTL)
	prime := func(path string, params map[string]string, body string) {
		t.Helper()
		u, err := url.Parse(s.BaseURL + "/" + path)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		for key, value := range params {
			q.Set(key, value)
		}
		u.RawQuery = q.Encode()
		s.Client.cache[u.String()] = CachedResponse{StoredAt: expired, Body: json.RawMessage(body)}
	}
	prime("mods", map[string]string{"filter[spt_version]": "4.0.11", "include": "versions", "page": "1", "per_page": "20"}, `{"data":[{"id":1,"guid":"g","name":"n"}]}`)
	prime("addons", map[string]string{"include": "mod", "page": "1", "per_page": "20"}, `{"data":[{"id":2,"guid":"a","name":"a"}]}`)
	prime("mod/1", nil, `{"data":{"id":1,"guid":"g","name":"n"}}`)
	prime("addon/2", map[string]string{"include": "mod"}, `{"data":{"id":2,"guid":"a","name":"a","mod_id":1}}`)
	prime("mod/1/versions", map[string]string{"filter[spt_version]": "4.0.11", "include": "dependencies", "page": "2", "per_page": "50"}, `{"data":[{"id":9,"version":"1","link":"url","content_length":0}]}`)
	prime("addon/2/versions", map[string]string{"filter[spt_version]": "4.0.11", "include": "dependencies", "page": "3", "per_page": "50"}, `{"data":[{"id":8,"version":"1","link":"url","content_length":0}]}`)

	calls := map[string]func() (json.RawMessage, error){
		"search":         func() (json.RawMessage, error) { return s.Search("", 1, 1, 20) },
		"mod detail":     func() (json.RawMessage, error) { return s.Detail("mod", 1) },
		"addon detail":   func() (json.RawMessage, error) { return s.Detail("addon", 2) },
		"mod versions":   func() (json.RawMessage, error) { return s.Versions("mod", 1, 2) },
		"addon versions": func() (json.RawMessage, error) { return s.Versions("addon", 2, 3) },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			body, err := call()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), `"stale":true`) {
				t.Fatalf("stale flag missing: %s", body)
			}
		})
	}
}
