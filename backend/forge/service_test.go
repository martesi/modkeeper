package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
)

func testService(t *testing.T, handler http.HandlerFunc) *Service {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	s := NewService(NewClient(), func() (string, error) { return "4.0.11", nil })
	s.BaseURL = server.URL
	return s
}
func assertCode(t *testing.T, err error, code string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("expected %s, got %v", code, err)
	}
}
func TestApiRecordRequiresIdentityFields(t *testing.T) {
	r, err := record(json.RawMessage(`{"data":{"id":1,"name":"Example"}}`))
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.convert("mod", false, false)
	assertCode(t, err, "ParseError")
}

func TestAddonSearchCanOmitItsOwnGUID(t *testing.T) {
	r, err := record(json.RawMessage(`{"data":{"id":2,"name":"Example addon","mod_id":1,"mod":{"id":1,"guid":"parent-guid","name":"Parent"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.convert("addon", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if got["guid"] != "" || got["parentModId"] != uint64(1) || got["parentModGuid"] != "parent-guid" {
		t.Fatalf("addon search record lost parent identity or synthesized a GUID: %#v", got)
	}
}
func TestAddonSearchOmitsUnsupportedSptFilter(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("page") != "1" || q.Get("per_page") != "50" || q.Get("query") != "query" {
			t.Errorf("params: %v", q)
		}
		if r.URL.Path == "/mods" {
			if q.Get("filter[spt_version]") != "4.0.11" {
				t.Error("missing SPT")
			}
		} else {
			if q.Has("filter[spt_version]") || q.Get("include") != "mod" {
				t.Error("addon params")
			}
		}
		fmt.Fprint(w, `{"data":[{"id":1,"guid":"g","name":"n"}],"meta":{"current_page":1}}`)
	})
	body, err := s.Search("  query  ", 0, 0, 100)
	if err != nil || !strings.Contains(string(body), `"sptVersion":"4.0.11"`) {
		t.Fatalf("%s %v", body, err)
	}
}

func TestSearchUsesEndpointForEachRequestAndEmptyUsesDefault(t *testing.T) {
	var hosts []string
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hosts = append(hosts, "first")
		fmt.Fprint(w, `{"data":[],"meta":{"current_page":1}}`)
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hosts = append(hosts, "second")
		fmt.Fprint(w, `{"data":[],"meta":{"current_page":1}}`)
	}))
	defer second.Close()

	s := NewService(NewClient(), func() (string, error) { return "4.0.11", nil })
	endpoint := first.URL
	s.Endpoint = func() string { return endpoint }
	if _, err := s.Search("first", 1, 1, 20); err != nil {
		t.Fatal(err)
	}
	endpoint = second.URL
	if _, err := s.Search("second", 1, 1, 20); err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 4 || hosts[0] != "first" || hosts[1] != "first" || hosts[2] != "second" || hosts[3] != "second" {
		t.Fatalf("requests did not use endpoint per call: %v", hosts)
	}
	s.Endpoint = func() string { return "" }
	if got := s.endpoint(); got != APIBase {
		t.Fatalf("empty endpoint fallback: %q", got)
	}
}

func TestSearchPinsScopeAcrossHeldEndpointABA(t *testing.T) {
	type request struct {
		server, path, sptVersion string
	}
	requests := make(chan request, 2)
	releaseMod, releaseAddon := make(chan struct{}), make(chan struct{})
	var releaseModOnce, releaseAddonOnce sync.Once
	unblockMod := func() { releaseModOnce.Do(func() { close(releaseMod) }) }
	unblockAddon := func() { releaseAddonOnce.Do(func() { close(releaseAddon) }) }

	handler := func(server string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			requests <- request{server: server, path: r.URL.Path, sptVersion: r.URL.Query().Get("filter[spt_version]")}
			switch r.URL.Path {
			case "/mods":
				<-releaseMod
			case "/addons":
				<-releaseAddon
			default:
				t.Errorf("unexpected Forge request path %q", r.URL.Path)
			}
			fmt.Fprint(w, `{"data":[],"meta":{"current_page":1,"last_page":1}}`)
		}
	}
	first := httptest.NewServer(handler("A"))
	defer first.Close()
	second := httptest.NewServer(handler("B"))
	defer second.Close()
	defer unblockMod()
	defer unblockAddon()

	var scopeMu sync.Mutex
	endpoint, version := first.URL, "4.0.11"
	setScope := func(nextEndpoint, nextVersion string) {
		scopeMu.Lock()
		endpoint, version = nextEndpoint, nextVersion
		scopeMu.Unlock()
	}
	var endpointReads, versionReads atomic.Int32
	s := NewService(NewClient(), func() (string, error) {
		versionReads.Add(1)
		scopeMu.Lock()
		defer scopeMu.Unlock()
		return version, nil
	})
	s.Endpoint = func() string {
		endpointReads.Add(1)
		scopeMu.Lock()
		defer scopeMu.Unlock()
		return endpoint
	}
	type searchResult struct {
		body json.RawMessage
		err  error
	}
	done := make(chan searchResult, 1)
	go func() {
		body, err := s.Search("held ABA query", 2, 1, 20)
		done <- searchResult{body: body, err: err}
	}()

	var modRequest request
	select {
	case modRequest = <-requests:
	case <-time.After(time.Second):
		t.Fatal("held mod request did not reach the loopback Forge")
	}
	if modRequest.server != "A" || modRequest.path != "/mods" || modRequest.sptVersion != "4.0.11" {
		t.Fatalf("first scoped request = %+v; want Forge A mods filtered to SPT 4.0.11", modRequest)
	}

	setScope(second.URL, "4.0.12")
	unblockMod()
	var addonRequest request
	select {
	case addonRequest = <-requests:
	case <-time.After(time.Second):
		t.Fatal("add-on request did not follow the held mod request")
	}
	if addonRequest.path != "/addons" {
		t.Fatalf("second scoped request = %+v; want the add-on category", addonRequest)
	}
	// Restore the original visible scope before the held request completes. A
	// caller that re-reads the endpoint per category would accept mixed A/B data.
	setScope(first.URL, "4.0.11")
	unblockAddon()

	var result searchResult
	select {
	case result = <-done:
	case <-time.After(time.Second):
		t.Fatal("scoped search did not finish after releasing both categories")
	}
	if result.err != nil {
		t.Fatal(result.err)
	}
	if addonRequest.server != "A" {
		t.Fatalf("held ABA search mixed endpoints: mods=%s add-ons=%s", modRequest.server, addonRequest.server)
	}
	if endpointReads.Load() != 1 || versionReads.Load() != 1 {
		t.Fatalf("search resolved dynamic scope endpoint/version %d/%d times; want once each", endpointReads.Load(), versionReads.Load())
	}
	if !strings.Contains(string(result.body), `"sptVersion":"4.0.11"`) {
		t.Fatalf("search response did not retain its captured SPT version: %s", result.body)
	}
}
func TestSupportedDownloadExtensionsAreExplicit(t *testing.T) {
	for name, want := range map[string]string{"mod.zip": "zip", "mod.7z": "7z", "mod.rar": "", "MOD.ZIP": "zip"} {
		if got := supportedArchiveExtension(name); got != want {
			t.Fatalf("%s: %s", name, got)
		}
	}
}
func TestContentLengthMismatchEmitsVerificationStageBeforeFailing(t *testing.T) {
	var stages []models.TaskProgressStage
	err := verifyDownloadSize(9, 9, 10, func(s models.TaskProgressStage, p *float64) {
		stages = append(stages, s)
		if p != nil {
			t.Error("percent must be null")
		}
	})
	assertCode(t, err, "ParseError")
	if len(stages) != 1 || stages[0] != models.TaskStageForgeSizeVerification {
		t.Fatal(stages)
	}
}
func TestApiVersionRequiresDownloadSizeAndLink(t *testing.T) {
	var v apiVersion
	if err := json.Unmarshal([]byte(`{"id":5,"version":"1.2.0","link":"https://sp-mod.com/download"}`), &v); err != nil {
		t.Fatal(err)
	}
	_, err := v.convert("mod", 1)
	assertCode(t, err, "ParseError")
}
func TestRetryAfterAcceptsSecondsAndHttpDate(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	if retryAfter("30", now) != 30*time.Second || retryAfter(now.Add(time.Minute).Format(http.TimeFormat), now) != time.Minute {
		t.Fatal("retry parser")
	}
}
func TestCommandsMapMalformedJSONAndHTTPFailures(t *testing.T) {
	for _, command := range []string{"Search", "Detail", "Versions", "AddonVersions", "DownloadVersion"} {
		for _, bad := range []string{"json", "http", "shape"} {
			t.Run(command+"/"+bad, func(t *testing.T) {
				s := testService(t, func(w http.ResponseWriter, r *http.Request) {
					switch bad {
					case "http":
						w.WriteHeader(503)
					case "json":
						fmt.Fprint(w, "{")
					default:
						fmt.Fprint(w, `{"data":{}}`)
					}
				})
				var err error
				switch command {
				case "Search":
					_, err = s.Search("", 1, 1, 20)
				case "Detail":
					_, err = s.Detail("mod", 1)
				case "Versions":
					_, err = s.Versions("mod", 1, 1)
				case "AddonVersions":
					_, err = s.Versions("addon", 1, 1)
				case "DownloadVersion":
					done := make(chan error, 1)
					s.Hooks = InstallHooks{Admit: func(ForgeDownloadVersionInput, context.CancelFunc) (string, string, models.OperationAccepted, error) {
						return "4.0.11", t.TempDir(), models.OperationAccepted{Accepted: true, ExecutionID: "execution", AdmissionCursor: 1, ServerEpoch: "epoch"}, nil
					}, Install: func(context.Context, ForgeDownloadVersionInput, string, InstallMetadata, *AddonConstraint, Progress) error {
						return nil
					}, Complete: func(_ ForgeDownloadVersionInput, _ models.OperationAccepted, e error) { done <- e }, Release: func(string) {}}
					_, err = s.DownloadVersion(ForgeDownloadVersionInput{Kind: "mod", ItemID: 1, VersionID: 2})
					if err == nil {
						select {
						case err = <-done:
						case <-time.After(3 * time.Second):
							t.Fatal("completion timeout")
						}
					}
				}
				want := "ParseError"
				if bad == "http" {
					want = "IOError"
				}
				assertCode(t, err, want)
			})
		}
	}
}
func TestCommandsRequireActiveLibrary(t *testing.T) {
	s := NewService(nil, nil)
	for _, call := range []func() (json.RawMessage, error){func() (json.RawMessage, error) { return s.Search("", 1, 1, 1) }, func() (json.RawMessage, error) { return s.Detail("mod", 1) }, func() (json.RawMessage, error) { return s.Versions("mod", 1, 1) }, func() (json.RawMessage, error) { return s.Versions("addon", 1, 1) }} {
		_, err := call()
		assertCode(t, err, "NoActiveLibrary")
	}
	_, err := s.DownloadVersion(ForgeDownloadVersionInput{Kind: "mod"})
	assertCode(t, err, "NoActiveLibrary")
}
func TestVersionsPaginationParams(t *testing.T) {
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("page") != "2" || q.Get("per_page") != "50" || q.Get("include") != "dependencies" || q.Get("filter[spt_version]") != "4.0.11" {
			t.Error(q)
		}
		fmt.Fprint(w, `{"data":[{"id":2,"version":"1","link":"https://example.test/a.zip","content_length":3}]}`)
	})
	for _, kind := range []string{"mod", "addon"} {
		body, err := s.Versions(kind, 1, 2)
		if err != nil || !strings.Contains(string(body), `"contentLength":3`) {
			t.Fatalf("%s %v", body, err)
		}
	}
}

func TestEndpointIsResolvedForEachRequestAndEmptyUsesDefault(t *testing.T) {
	var hosts []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hosts = append(hosts, r.Host)
		fmt.Fprint(w, `{"data":[{"id":1,"guid":"g","name":"n"}]}`)
	})
	first := httptest.NewServer(handler)
	defer first.Close()
	second := httptest.NewServer(handler)
	defer second.Close()

	endpoint := first.URL
	s := NewService(NewClient(), func() (string, error) { return "4.0.11", nil })
	s.Endpoint = func() string { return endpoint }
	if _, err := s.Search("", 1, 1, 20); err != nil {
		t.Fatal(err)
	}
	endpoint = second.URL
	if _, err := s.Search("", 2, 2, 20); err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 4 || hosts[0] != strings.TrimPrefix(first.URL, "http://") || hosts[2] != strings.TrimPrefix(second.URL, "http://") {
		t.Fatalf("requests did not use endpoint per call: %v", hosts)
	}

	s.Endpoint = func() string { return "" }
	if s.endpoint() != APIBase {
		t.Fatalf("empty endpoint fallback: %q", s.endpoint())
	}
}
func TestDownloadWritesBytesAndReportsProgressWithoutTouchingSourceArchive(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source.zip")
	if err := os.WriteFile(source, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	var base string
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mod/1":
			fmt.Fprint(w, `{"data":{"id":1,"guid":"g","name":"n"}}`)
		case "/mod/1/versions":
			fmt.Fprintf(w, `{"data":[{"id":2,"version":"1.0.0","link":%q,"content_length":3}]}`, base+"/archive.zip")
		case "/archive.zip":
			fmt.Fprint(w, "zip")
		default:
			t.Error(r.URL.Path)
		}
	})
	base = s.BaseURL
	done := make(chan error, 1)
	released := make(chan struct{})
	var archive string
	var stages []models.TaskProgressStage
	s.Hooks = InstallHooks{
		Admit: func(ForgeDownloadVersionInput, context.CancelFunc) (string, string, models.OperationAccepted, error) {
			return "4.0.11", root, models.OperationAccepted{Accepted: true, ExecutionID: "execution", AdmissionCursor: 1, ServerEpoch: "epoch"}, nil
		},
		Install: func(_ context.Context, _ ForgeDownloadVersionInput, path string, m InstallMetadata, c *AddonConstraint, p Progress) error {
			archive = path
			bytes, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if string(bytes) != "zip" || m.ForgeGUID != "g" || c != nil {
				return fmt.Errorf("bad install %s %+v", bytes, m)
			}
			return nil
		},
		SendProgress: func(e models.TaskProgressEvent) error { stages = append(stages, e.Stage); return nil }, Complete: func(_ ForgeDownloadVersionInput, _ models.OperationAccepted, err error) { done <- err }, Release: func(string) { close(released) },
	}
	accepted, err := s.DownloadVersion(ForgeDownloadVersionInput{TaskID: "t", LibraryID: "l", Kind: "mod", ItemID: 1, VersionID: 2})
	var receipt models.OperationAccepted
	if err != nil || json.Unmarshal(accepted, &receipt) != nil || !receipt.Accepted || receipt.ExecutionID != "execution" || receipt.AdmissionCursor != 1 || receipt.ServerEpoch != "epoch" {
		t.Fatalf("%s %v", accepted, err)
	}
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout")
	}
	<-released
	if _, err = os.Stat(archive); !os.IsNotExist(err) {
		t.Fatalf("download left behind: %v", err)
	}
	bytes, err := os.ReadFile(source)
	if err != nil || string(bytes) != "original" {
		t.Fatal("source changed")
	}
	found := false
	for _, stage := range stages {
		if stage == models.TaskStageForgeSizeVerification {
			found = true
		}
	}
	if !found {
		t.Fatal(stages)
	}
}
func TestFreshCacheTTLAndRedirectTargetsAreNotPinned(t *testing.T) {
	requests := 0
	target := "/one"
	s := testService(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path == "/api" {
			http.Redirect(w, r, target, 302)
			return
		}
		fmt.Fprintf(w, `{"target":%q}`, r.URL.Path)
	})
	u := s.BaseURL + "/api"
	_, _, err := s.Client.CachedJSON(u)
	if err != nil {
		t.Fatal(err)
	}
	_, stale, err := s.Client.CachedJSON(u)
	if err != nil || stale || requests != 2 {
		t.Fatal(requests, stale, err)
	}
	entry := s.Client.cache[u]
	entry.StoredAt = time.Now().Add(-cacheTTL)
	s.Client.cache[u] = entry
	target = "/two"
	body, stale, err := s.Client.CachedJSON(u)
	if err != nil || stale || !strings.Contains(string(body), "two") {
		t.Fatalf("%s %v", body, err)
	}
	if _, ok := s.Client.cache[s.BaseURL+"/one"]; ok {
		t.Fatal("redirect target cached")
	}
}
func TestSearchSurfacesResolverError(t *testing.T) {
	resolverErr := errors.New("store unavailable")
	s := NewService(NewClient(), func() (string, error) { return "", resolverErr })
	if _, err := s.Search("", 1, 1, 20); !errors.Is(err, resolverErr) {
		t.Fatalf("Search: expected resolver error, got %v", err)
	}
	if _, err := s.Detail("mod", 1); !errors.Is(err, resolverErr) {
		t.Fatalf("Detail: expected resolver error, got %v", err)
	}
	if _, err := s.Versions("mod", 1, 1); !errors.Is(err, resolverErr) {
		t.Fatalf("Versions: expected resolver error, got %v", err)
	}
}
