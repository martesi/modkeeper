// Command fixture serves pinned Forge responses for Registry browser checks.
package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: fixture MODE_FILE")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	base := "http://" + listener.Addr().String()
	fmt.Println(base)
	log.Fatal(http.Serve(listener, fixture(os.Args[1], base)))
}

func fixture(modeFile, base string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode, err := os.ReadFile(modeFile)
		if err != nil {
			http.Error(w, "fixture mode unavailable", http.StatusInternalServerError)
			return
		}
		// Browser image fetches are cross-origin. This fixture is public test data.
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.URL.Path == "/image.png" {
			w.Header().Set("Content-Type", "image/png")
			img := image.NewRGBA(image.Rect(0, 0, 8, 8))
			for y := 0; y < 8; y++ {
				for x := 0; x < 8; x++ {
					img.Set(x, y, color.RGBA{R: 255, A: 255})
				}
			}
			if err := png.Encode(w, img); err != nil {
				log.Printf("encode fixture image: %v", err)
			}
			return
		}
		if r.URL.Path == "/mod/101" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"data":{"id":101,"guid":"fixture.mod","name":"Pinned Mod","description":"Fixture Forge detail"}}`)
			return
		}
		if r.URL.Path == "/mod/101/versions" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"data":[{"id":1001,"version":"1.0.0","link":"http://127.0.0.1:1/archive.zip","content_length":12,"spt_version_constraint":"^4.0.0"}],"meta":{"current_page":1,"last_page":1,"total":1}}`)
			return
		}
		if r.URL.Path != "/mods" && r.URL.Path != "/addons" {
			http.NotFound(w, r)
			return
		}
		state := strings.TrimSpace(string(mode))
		if state != "empty" && state != "populated" && state != "error" && state != "paged" {
			http.Error(w, "invalid fixture mode", http.StatusInternalServerError)
			return
		}
		if state == "error" && r.URL.Path == "/addons" {
			http.Error(w, "fixture unavailable", http.StatusServiceUnavailable)
			return
		}
		items := []map[string]any{}
		if state != "empty" && r.URL.Path == "/mods" {
			items = append(items,
				map[string]any{"id": 101, "guid": "fixture.mod", "name": "Pinned Mod", "thumbnail": base + "/image.png"},
				map[string]any{"id": 102, "guid": "fixture.failed", "name": "Failed Image", "thumbnail": base + "/missing.png"},
			)
		}
		if state != "empty" && r.URL.Path == "/addons" {
			items = append(items, map[string]any{"id": 201, "name": "Pinned Addon", "is_detached": true})
		}
		page, last, total := 1, 1, len(items)
		if state == "paged" {
			if r.URL.Path == "/mods" {
				last, total = 2, 3
			}
			switch requested := r.URL.Query().Get("page"); requested {
			case "", "1":
			case "2":
				if last != 2 {
					http.NotFound(w, r)
					return
				}
				page = 2
				items = []map[string]any{{"id": 103, "guid": "fixture.second", "name": "Page Two Mod"}}
			default:
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"data": items, "meta": map[string]int{"current_page": page, "last_page": last, "total": total}}); err != nil {
			log.Printf("encode fixture response: %v", err)
		}
	})
}
