package uiapp

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestPublishReplayKeepsAuthoritativeResetForLateConsumer(t *testing.T) {
	for _, reason := range []string{"replay_expired", "future_cursor"} {
		t.Run(reason, func(t *testing.T) {
			bus := NewEventBus()
			events := make([]apiEvent, 0, maxReplayEvents+1)
			if reason == "replay_expired" {
				events = append(events, apiEvent{Kind: EventReset, Data: json.RawMessage(`{"reason":"replay_expired"}`)})
				for i := 0; i < maxReplayEvents; i++ {
					events = append(events, apiEvent{Kind: EventProgress, Data: json.RawMessage(fmt.Sprintf(`{"index":%d}`, i))})
				}
			} else {
				events = append(events, apiEvent{Kind: EventReset, Data: json.RawMessage(`{"reason":"future_cursor"}`)})
			}

			workspace := json.RawMessage(`{"activeLibraryId":"authoritative","libraries":[{"id":"authoritative"}]}`)
			reset, err := json.Marshal(map[string]any{
				"reason":    reason,
				"epoch":     "server-epoch",
				"workspace": json.RawMessage(workspace),
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := publishReplay(bus, events, reset); err != nil {
				t.Fatal(err)
			}

			lateEvents, _ := bus.EventsAfter(0)
			for _, event := range lateEvents {
				if event.Kind != EventReset {
					continue
				}
				var got struct {
					Reason    string          `json:"reason"`
					Epoch     string          `json:"epoch"`
					Workspace json.RawMessage `json:"workspace"`
				}
				if err := json.Unmarshal(event.Data, &got); err != nil {
					t.Fatal(err)
				}
				if got.Reason == reason && got.Epoch == "server-epoch" {
					if string(got.Workspace) != string(workspace) {
						t.Fatalf("late reset workspace = %s, want authoritative snapshot %s", got.Workspace, workspace)
					}
					return
				}
			}
			t.Fatalf("late consumer did not receive %s reset with authoritative workspace", reason)
		})
	}
}
