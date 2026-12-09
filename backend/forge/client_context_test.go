package forge

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestForgeQuotaWaitHonorsCancellation(t *testing.T) {
	client := NewClient()
	now := time.Now()
	for range 40 {
		client.requests = append(client.requests, now)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := client.acquire(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("quota wait returned %v, want request deadline", err)
	}
	if len(client.requests) != 40 {
		t.Fatal("canceled wait allocated a request")
	}
}
