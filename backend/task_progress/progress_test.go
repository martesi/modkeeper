package task_progress

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/martes/modkeeper/backend/models"
)

func TestFailedKeepsPrivateCauseOutOfProgress(t *testing.T) {
	const privatePath = "/private/distinctive-game-path/file"
	var diagnostics bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&diagnostics, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	var events []models.TaskProgressEvent
	e := New("task", "library", models.TaskOperationSync, func(event models.TaskProgressEvent) error {
		events = append(events, event)
		return nil
	})
	e.Failed(errors.New("cannot open " + privatePath))
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), privatePath) {
		t.Fatalf("private path in progress: %s", encoded)
	}
	if len(events) != 1 || events[0].Log == nil || events[0].Log.Code != "task_failed" || events[0].Log.Message != "Operation failed" {
		t.Fatalf("unexpected progress: %s", encoded)
	}
	if !strings.Contains(diagnostics.String(), privatePath) {
		t.Fatalf("missing diagnostic cause: %s", diagnostics.String())
	}
}

func TestAdmissionOrderingAndSinkFailure(t *testing.T) {
	var events []models.TaskProgressEvent
	e := New("t", "l", models.TaskOperationInstall, func(v models.TaskProgressEvent) error { events = append(events, v); return nil })
	if e.StartAfterAdmission(assertErr{}) == nil {
		t.Fatal("admission error lost")
	}
	if len(events) != 0 {
		t.Fatal("rejected admission emitted")
	}
	if err := e.StartAfterAdmission(nil); err != nil {
		t.Fatal(err)
	}
	p := 50.0
	e.Progress(models.TaskStageInstallArchives, &p)
	e.Completed(Success)
	if len(events) != 3 || events[0].Sequence != 1 || events[2].Sequence != 3 || events[2].Stage != models.TaskStageTaskCompleted {
		t.Fatalf("bad order: %#v", events)
	}
	b, err := json.Marshal(events[0])
	if err != nil {
		t.Fatal(err)
	}
	var shape map[string]any
	_ = json.Unmarshal(b, &shape)
	if shape["percent"] != nil || shape["log"] != nil {
		t.Fatalf("nullable fields omitted: %s", b)
	}
}

func TestAcceptedCapabilityPropagatesThroughProgressEvents(t *testing.T) {
	for _, cancellable := range []bool{false, true} {
		capability := cancellable
		var events []models.TaskProgressEvent
		e := NewWithReceipt("task", "library", models.TaskOperationInstall, func(event models.TaskProgressEvent) error {
			events = append(events, event)
			return nil
		}, models.OperationAccepted{Accepted: true, Cancellable: &capability})
		e.StartAfterAdmission(nil)
		e.Progress(models.TaskStageInstallArchives, nil)
		e.Completed(Success)
		for _, event := range events {
			if event.Cancellable == nil || *event.Cancellable != cancellable {
				t.Fatalf("progress capability = %v, want %v", event.Cancellable, cancellable)
			}
		}
	}
	var legacy []models.TaskProgressEvent
	New("legacy", "library", models.TaskOperationSync, func(event models.TaskProgressEvent) error {
		legacy = append(legacy, event)
		return nil
	}).StartAfterAdmission(nil)
	if len(legacy) != 1 || legacy[0].Cancellable != nil {
		t.Fatalf("legacy emitter capability = %+v, want unknown", legacy)
	}
}

type assertErr struct{}

func (assertErr) Error() string { return "denied" }

func TestPercentagesAndArchiveOutcome(t *testing.T) {
	if ArchiveCountPercent(1, 4) == nil || *ArchiveCountPercent(1, 4) != 25 {
		t.Fatal("count percent")
	}
	if ArchiveCountPercent(0, 0) != nil {
		t.Fatal("empty total should be indeterminate")
	}
	if ArchiveOutcome(1, 4) != PartialFailure || ArchiveOutcome(4, 4) != Failure || ArchiveOutcome(0, 4) != Success {
		t.Fatal("outcome")
	}
	var es []models.TaskProgressEvent
	e := New("t", "l", models.TaskOperationSync, func(v models.TaskProgressEvent) error { es = append(es, v); return assertErr{} })
	e.StartAfterAdmission(nil)
	nan := math.NaN()
	e.Progress(models.TaskStageSyncPlan, &nan)
	e.Completed(Failure)
	if len(es) != 3 || es[1].Percent != nil || es[2].Log.Code != "task_failed" {
		t.Fatal(es)
	}
}

func TestByteThrottle(t *testing.T) {
	now := time.Now()
	th := NewByteThrottle(1000)
	if p := th.Update(100, now, false); p == nil || *p != 10 {
		t.Fatal(p)
	}
	if p := th.Update(105, now.Add(50*time.Millisecond), false); p != nil {
		t.Fatal(p)
	}
	if p := th.Update(105, now.Add(100*time.Millisecond), false); p == nil || *p != 10.5 {
		t.Fatal(p)
	}
	if NewByteThrottle(0).Update(1, now, true) != nil {
		t.Fatal("zero total")
	}
}
