package screens

import (
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
	"github.com/martes/modkeeper/backend/models"
)

func TestRegistryThumbnailLoadingAndFallback(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	requests := make(chan string, 4)
	failed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.URL.Path
		if r.URL.Path != "/image.png" {
			http.NotFound(w, r)
			close(failed)
			return
		}
		img := image.NewRGBA(image.Rect(0, 0, 4, 2))
		img.Set(0, 0, color.RGBA{R: 255, A: 255})
		if err := png.Encode(w, img); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	for _, tc := range []struct {
		name, url, want string
	}{
		{"supplied", server.URL + "/image.png", "registry.thumbnail.image"},
		{"missing", "", "registry.thumbnail.fallback"},
		{"failed", server.URL + "/missing.png", "registry.thumbnail.fallback"},
		{"untrusted", "https://example.invalid/image.png", "registry.thumbnail.fallback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var imageError error
			tester := ui.NewTester(func(c *ui.Context) {
				registryAvatar(c, "Example", models.ForgeKindMod, &tc.url, server.URL, 48)
				if tc.name == "failed" {
					_, imageError = netimage.Load(c, tc.url, netimage.Options{MaxSide: 144})
				}
			}, 100, 100)
			if tc.name == "supplied" || tc.name == "failed" {
				select {
				case path := <-requests:
					if tc.name == "failed" && path != "/missing.png" || tc.name == "supplied" && path != "/image.png" {
						t.Fatalf("unexpected request: %s", path)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("image request did not reach the test server")
				}
			}
			if tc.name == "failed" {
				<-failed
				tester.Frame()
			}
			deadline := time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				if _, ok := tester.Find(tc.want); ok && (tc.name != "failed" || imageError != nil) {
					return
				}
				time.Sleep(time.Millisecond)
				tester.Frame()
			}
			t.Fatalf("%s not rendered: %v", tc.want, tester.Texts())
		})
	}
}

func TestRegistryThumbnailRedirectCannotChangeOrigin(t *testing.T) {
	hit := make(chan struct{}, 1)
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit <- struct{}{} }))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()
	response, err := registryImageClient().Get(source.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusFound {
		t.Fatalf("redirect response = %d, want %d", response.StatusCode, http.StatusFound)
	}
	select {
	case <-hit:
		t.Fatal("cross-origin redirect reached the other server")
	default:
	}
}

func TestRegistryThumbnailAllowedOrigins(t *testing.T) {
	for _, tc := range []struct {
		url, endpoint string
		want          bool
	}{
		{"https://files.sp-mod.com/mods/a.png", "", true},
		{"http://files.sp-mod.com/mods/a.png", "", false},
		{"https://files.sp-mod.com.evil.test/a", "", false},
		{"http://localhost:9876/a", "http://localhost:9876/api", true},
		{"http://localhost:9877/a", "http://localhost:9876/api", false},
		{"http://user@localhost:9876/a", "http://localhost:9876/api", false},
		{"file:///etc/passwd", "", false},
	} {
		if got := allowedRegistryThumbnail(tc.url, tc.endpoint); got != tc.want {
			t.Errorf("allowedRegistryThumbnail(%q, %q) = %v, want %v", tc.url, tc.endpoint, got, tc.want)
		}
	}
}
