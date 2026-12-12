//go:build !js || !wasm

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/martes/modkeeper/backend/models"
	"github.com/martes/modkeeper/uiapp"
)

type testBackend struct {
	uiapp.Backend
}

func (b testBackend) GetLibraryWorkspace() (*models.LibraryWorkspace, error) {
	return nil, fmt.Errorf("outer backend context: %w", models.Fail("WrappedContractFailure", map[string]string{"detail": "structured"}))
}

type testProxy struct {
	mu                  sync.Mutex
	mode                string
	eventRequests       int
	checkpointRequests  int
	responseEpochs      []string
	checkpointDetails   []string
	failWorkspace       bool
	queries             []string
	replacement         http.Handler
	eventCounts         []int
	afterCheckpoint     func()
	checkpointPublished bool
	uploadNames         []string
	uploadBytes         [][]byte
	installInputs       []models.InstallModArchivesInput
	commandResponses    []string
}

func (p *testProxy) serve(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.mode == "picker" && r.URL.Path == "/api/archive" {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "read test upload", http.StatusBadRequest)
				return
			}
			_ = r.Body.Close()
			contentType := r.Header.Get("Content-Type")
			request, err := http.NewRequestWithContext(r.Context(), r.Method, r.URL.String(), bytes.NewReader(body))
			if err != nil {
				http.Error(w, "rebuild test upload", http.StatusBadRequest)
				return
			}
			request.Header = r.Header.Clone()
			request.Header.Set("Content-Type", contentType)
			request.Host = r.Host
			request.ContentLength = int64(len(body))
			media, params, _ := mime.ParseMediaType(contentType)
			if media == "multipart/form-data" {
				reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
				if part, partErr := reader.NextPart(); partErr == nil {
					data, _ := io.ReadAll(part)
					p.mu.Lock()
					p.uploadNames = append(p.uploadNames, part.FileName())
					p.uploadBytes = append(p.uploadBytes, data)
					p.mu.Unlock()
				}
			}
			response := httptest.NewRecorder()
			next.ServeHTTP(response, request)
			copyResponse(w, response)
			return
		}
		if p.mode == "picker" && r.URL.Path == "/api/command" {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "read test command", http.StatusBadRequest)
				return
			}
			_ = r.Body.Close()
			var command struct {
				Name  string                         `json:"name"`
				Input models.InstallModArchivesInput `json:"input"`
			}
			_ = json.Unmarshal(body, &command)
			request, err := http.NewRequestWithContext(r.Context(), r.Method, r.URL.String(), bytes.NewReader(body))
			if err != nil {
				http.Error(w, "rebuild test command", http.StatusBadRequest)
				return
			}
			request.Header = r.Header.Clone()
			request.Host = r.Host
			request.ContentLength = int64(len(body))
			response := httptest.NewRecorder()
			next.ServeHTTP(response, request)
			p.mu.Lock()
			p.commandResponses = append(p.commandResponses, fmt.Sprintf("%s status=%d body=%s", command.Name, response.Code, strings.TrimSpace(response.Body.String())))
			p.mu.Unlock()
			if command.Name == "InstallModArchives" && response.Code == http.StatusOK {
				p.mu.Lock()
				p.installInputs = append(p.installInputs, command.Input)
				p.mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, "{") // Accepted by the server, but the receipt is lost.
				return
			}
			copyResponse(w, response)
			return
		}
		if r.URL.Path == "/api/events" {
			p.mu.Lock()
			p.eventRequests++
			count := p.eventRequests
			p.queries = append(p.queries, r.URL.Query().Get("after"))
			mode := p.mode
			nextHandler := next
			if mode == "restart" && count >= 2 && p.replacement != nil {
				nextHandler = p.replacement
			}
			p.mu.Unlock()
			if mode == "future" && count == 2 {
				r.URL.RawQuery = "after=1"
			}
			response := httptest.NewRecorder()
			nextHandler.ServeHTTP(response, r)
			var eventPage struct {
				Epoch string `json:"epoch"`
			}
			if json.Unmarshal(response.Body.Bytes(), &eventPage) == nil && eventPage.Epoch != "" {
				p.mu.Lock()
				p.responseEpochs = append(p.responseEpochs, eventPage.Epoch)
				p.mu.Unlock()
			}
			if mode == "replay" {
				var page struct {
					Events []json.RawMessage `json:"events"`
				}
				if json.Unmarshal(response.Body.Bytes(), &page) == nil {
					p.mu.Lock()
					p.eventCounts = append(p.eventCounts, len(page.Events))
					p.mu.Unlock()
				}
			}
			copyResponse(w, response)
			return
		}
		if r.URL.Path == "/api/checkpoint" && (p.mode == "restart" || p.mode == "replay") {
			p.mu.Lock()
			p.checkpointRequests++
			nextHandler := next
			if p.mode == "restart" && p.eventRequests >= 2 && p.replacement != nil {
				nextHandler = p.replacement
			}
			fail := p.mode == "restart" && p.eventRequests >= 2 && !p.failWorkspace
			if fail {
				p.failWorkspace = true
			}
			publishAfterCheckpoint := p.afterCheckpoint
			if p.checkpointPublished {
				publishAfterCheckpoint = nil
			} else if publishAfterCheckpoint != nil {
				p.checkpointPublished = true
			}
			p.mu.Unlock()
			if fail {
				http.Error(w, "test proxy transient failure", http.StatusServiceUnavailable)
				return
			}
			response := httptest.NewRecorder()
			nextHandler.ServeHTTP(response, r)
			var checkpoint struct {
				Error  string `json:"error"`
				Result struct {
					Epoch     string `json:"epoch"`
					Workspace struct {
						ServerEpoch string `json:"serverEpoch"`
						Revision    uint64 `json:"workspaceRevision"`
					} `json:"versionedWorkspace"`
				} `json:"result"`
			}
			if json.Unmarshal(response.Body.Bytes(), &checkpoint) == nil {
				p.mu.Lock()
				p.checkpointDetails = append(p.checkpointDetails, fmt.Sprintf("error=%q epoch=%q workspaceEpoch=%q revision=%d", checkpoint.Error, checkpoint.Result.Epoch, checkpoint.Result.Workspace.ServerEpoch, checkpoint.Result.Workspace.Revision))
				p.mu.Unlock()
			}
			if publishAfterCheckpoint != nil {
				publishAfterCheckpoint()
			}
			copyResponse(w, response)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func copyResponse(w http.ResponseWriter, response *httptest.ResponseRecorder) {
	for name, values := range response.Header() {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(response.Code)
	_, _ = w.Write(response.Body.Bytes())
}
