package forge

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
)

func TestForgeInstallAndMatchKeepOriginalEndpoint(t *testing.T) {
	for _, name := range []string{"download", "match"} {
		t.Run(name, func(t *testing.T) {
			var originalRequests, changedRequests atomic.Int32
			changed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				changedRequests.Add(1)
				w.WriteHeader(http.StatusBadGateway)
			}))
			t.Cleanup(changed.Close)

			var configured atomic.Value
			s := testService(t, func(w http.ResponseWriter, r *http.Request) {
				originalRequests.Add(1)
				switch r.URL.Path {
				case "/addon/2":
					configured.Store(changed.URL)
					fmt.Fprint(w, `{"data":{"id":2,"guid":"fixture.addon","name":"Addon","mod_id":1}}`)
				case "/mod/1":
					fmt.Fprint(w, `{"data":{"id":1,"guid":"fixture.parent","name":"Parent"}}`)
				case "/addon/2/versions":
					if r.URL.Query().Get("page") == "1" {
						fmt.Fprint(w, `{"data":[],"meta":{"last_page":2}}`)
						return
					}
					fmt.Fprintf(w, `{"data":[{"id":9,"version":"1.0.0","link":%q,"content_length":3}]}`, "http://"+r.Host+"/archive.zip")
				case "/archive.zip":
					fmt.Fprint(w, "zip")
				default:
					http.NotFound(w, r)
				}
			})
			configured.Store(s.BaseURL)
			s.Endpoint = func() string { return configured.Load().(string) }

			checkMetadata := func(m InstallMetadata, parent *AddonConstraint) error {
				if m.ForgeGUID != "fixture.addon" || m.VersionID != 9 || parent == nil ||
					parent.ParentGUID == nil || *parent.ParentGUID != "fixture.parent" {
					return fmt.Errorf("unexpected identity or parent: %v, %v", m, parent)
				}
				return nil
			}
			wantRequests := int32(4)
			if name == "download" {
				wantRequests++
				staging := t.TempDir()
				done := make(chan error, 1)
				s.Hooks = InstallHooks{
					Admit: func(ForgeDownloadVersionInput, context.CancelFunc) (string, string, models.OperationAccepted, error) {
						return "4.0.11", staging, models.OperationAccepted{Accepted: true, ExecutionID: "download"}, nil
					},
					Install: func(_ context.Context, _ ForgeDownloadVersionInput, path string, m InstallMetadata, parent *AddonConstraint, _ Progress) error {
						b, err := os.ReadFile(path)
						if err != nil {
							return err
						}
						if string(b) != "zip" {
							return fmt.Errorf("unexpected fixture archive: %q", b)
						}
						return checkMetadata(m, parent)
					},
					Complete: func(_ ForgeDownloadVersionInput, _ models.OperationAccepted, err error) { done <- err },
					Release:  func(string) {},
				}
				_, err := s.DownloadVersion(ForgeDownloadVersionInput{TaskID: "download", LibraryID: "lib", Kind: "addon", ItemID: 2, VersionID: 9})
				if err != nil {
					t.Fatal(err)
				}
				select {
				case err := <-done:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("download did not finish")
				}
			} else {
				s.Hooks.AssertLibrary = func(string) error { return nil }
				s.Hooks.Match = func(_ ForgeMatchInstalledModInput, m InstallMetadata, parent *AddonConstraint) (*models.LibraryWorkspace, error) {
					return &models.LibraryWorkspace{}, checkMetadata(m, parent)
				}
				_, err := s.MatchInstalledMod(ForgeMatchInstalledModInput{InstalledModID: "local", LibraryID: "lib", Kind: "addon", ItemID: 2, VersionID: 9})
				if err != nil {
					t.Fatal(err)
				}
			}
			if configured.Load() != changed.URL || originalRequests.Load() != wantRequests || changedRequests.Load() != 0 {
				t.Fatalf("requests after switch: original=%d changed=%d, want %d and 0", originalRequests.Load(), changedRequests.Load(), wantRequests)
			}
		})
	}
}
