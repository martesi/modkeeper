package uiapp

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestPublishReplayDeliversOrderedEventsToSubscribers(t *testing.T) {
	bus := NewEventBus()
	subscriber := bus.Subscribe()
	defer subscriber.Close()

	events := make([]apiEvent, 0, 3)
	for i := 0; i < 2; i++ {
		events = append(events, apiEvent{Kind: EventWorkspace, Data: json.RawMessage(fmt.Sprintf(`{"index":%d}`, i))})
	}
	reset := json.RawMessage(`{"reason":"replay_expired","epoch":"server-epoch","workspace":{}}`)
	if err := publishReplay(bus, events, reset); err != nil {
		t.Fatal(err)
	}
	timeout := time.NewTimer(time.Second)
	defer timeout.Stop()
	for i := 0; i < 3; i++ {
		var got Event
		var open bool
		select {
		case got, open = <-subscriber.Events():
		case <-timeout.C:
			t.Fatalf("timed out waiting for replay event %d", i)
		}
		if !open {
			t.Fatalf("subscriber closed before replay event %d", i)
		}
		wantKind := EventWorkspace
		if i == 2 {
			wantKind = EventReset
		}
		if got.Kind != wantKind || got.Sequence != uint64(i+1) {
			t.Fatalf("replay event %d = %#v, want kind %q and sequence %d", i, got, wantKind, i+1)
		}
	}
}

func TestPublishReplayDisconnectsSlowSubscriberWithReset(t *testing.T) {
	bus := NewEventBus()
	subscriber := bus.Subscribe()
	defer subscriber.Close()
	events := make([]apiEvent, 64+1)
	for i := range events {
		events[i] = apiEvent{Kind: EventWorkspace, Data: json.RawMessage(`{}`)}
	}
	if err := publishReplay(bus, events, nil); err != nil {
		t.Fatal(err)
	}
	var last Event
	select {
	case event, open := <-subscriber.Events():
		if !open {
			t.Fatal("overflow disconnected without a reset event")
		}
		last = event
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for overflow reset")
	}
	select {
	case _, open := <-subscriber.Events():
		if open {
			t.Fatal("overflow subscriber remained open after reset")
		}
	case <-time.After(time.Second):
		t.Fatal("overflow subscriber was not disconnected")
	}
	if last.Kind != EventReset {
		t.Fatalf("overflow ended with %#v, want reset before close", last)
	}
	var reset struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(last.Data, &reset); err != nil || reset.Reason != "subscriber_overflow" {
		t.Fatalf("overflow reset = %s, err = %v", last.Data, err)
	}
}
