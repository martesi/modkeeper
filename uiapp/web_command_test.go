package uiapp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPickerHTTPCommandCancelsRequest(t *testing.T) {
	for _, tc := range []struct {
		command  string
		deadline time.Duration
		want     error
	}{
		{CommandHomeDirectory, 5 * time.Second, context.Canceled},
		{CommandListDirectory, 5 * time.Second, context.Canceled},
		{commandListHostImportDirectory, 250 * time.Millisecond, context.DeadlineExceeded},
	} {
		t.Run(tc.command, func(t *testing.T) {
			started, disconnected, stop := make(chan struct{}), make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				close(started)
				select {
				case <-r.Context().Done():
					close(disconnected)
				case <-stop:
				}
			}))
			defer server.Close()
			defer close(stop)
			ctx, cancel := context.WithTimeout(t.Context(), tc.deadline)
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- doWebCommand(ctx, server.Client(), server.URL, tc.command, nil, nil) }()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("server did not receive picker request")
			}
			if tc.want == context.Canceled {
				cancel()
			}
			select {
			case err := <-result:
				if !errors.Is(err, tc.want) {
					t.Fatalf("HTTP command returned %v, want %v", err, tc.want)
				}
			case <-time.After(time.Second):
				t.Fatal("picker command remained blocked")
			}
			select {
			case <-disconnected:
			case <-time.After(time.Second):
				t.Fatal("HTTP server did not observe request cancellation")
			}
		})
	}
}
