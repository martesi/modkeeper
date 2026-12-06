package logic

import "testing"

func TestDeriveArchiveOutcomeCountsSubmittedOccurrences(t *testing.T) {
	failure := ArchiveFailure{ArchivePath: "a.zip", Error: TaskError{Code: "ParseError"}}
	got := DeriveArchiveOutcome([]ArchiveFailure{failure}, []string{"a.zip", "a.zip"}, "task", "lib")
	if got.SuccessCount == nil || *got.SuccessCount != 1 || len(got.FailedPaths) != 1 {
		t.Fatalf("outcome = %#v", got)
	}
	got = DeriveArchiveOutcome([]ArchiveFailure{failure, failure}, []string{"a.zip"}, "task", "lib")
	if got.SuccessCount != nil {
		t.Fatalf("inconsistent state must be unknown: %#v", got)
	}
}

func TestDeriveArchiveOutcomePreservesUnknownDiskState(t *testing.T) {
	got := DeriveArchiveOutcome(nil, nil, "task", "lib")
	if got.SubmittedCount != nil || got.SuccessCount != nil || got.DiskStateUncertain {
		t.Fatalf("unknown counts must not mean disk-state failure: %#v", got)
	}
	backendFailure := DeriveArchiveOutcomeWithDiskState(nil, nil, "task", "lib", true)
	if !backendFailure.DiskStateUncertain || len(backendFailure.FailureSummary()) != 1 {
		t.Fatalf("backend-reported disk state was lost: %#v", backendFailure)
	}
}

func TestSyncAndCacheOutcomeHistoryStatusParity(t *testing.T) {
	for _, cause := range []string{"discovery", "initial_persistence", "deployment", "final_persistence", "disk_state_uncertain"} {
		outcome := DeriveSyncOutcome(nil, "lib", "task", "failure", cause)
		if outcome.Status != "failure" || outcome.Cause != cause || outcome.Succeeded {
			t.Errorf("cause %q outcome = %#v", cause, outcome)
		}
		entry, ok := MakeTaskHistoryEntry(outcome, "", nil, "2026-11-18")
		if !ok || entry.Status != "failure" || entry.Cause != cause || entry.Timestamp != "2026-11-18T00:00:00.000Z" {
			t.Errorf("cause %q history = %#v, valid=%v", cause, entry, ok)
		}
	}
	cancelled := DeriveSyncOutcome(nil, "lib", "task", "cancelled", "")
	if entry, ok := MakeTaskHistoryEntry(cancelled, "", nil, "2026-11-18T00:00:00Z"); !ok || entry.Status != "cancelled" {
		t.Errorf("cancelled status = %#v valid=%v", entry, ok)
	}
	message := "Cache index could not be written"
	cache := DeriveCacheOutcome("failed", &message, "lib", "cache")
	if got := StatusForCacheOutcome(cache); got != "failure" || cache.Message == nil || *cache.Message != message {
		t.Errorf("failed cache history status = %q", got)
	}
	unknown := DeriveSyncOutcome(nil, "lib", "task", "backend-added-status", "backend-added-cause")
	if unknown.Status != "unknown" || unknown.Cause != "" || unknown.Succeeded {
		t.Errorf("unknown sync values were trusted: %#v", unknown)
	}
}

func TestInstallOutcomeToHistoryStatusParity(t *testing.T) {
	zero, one := 0, 1
	cases := []struct {
		name    string
		outcome InstallTaskOutcome
		want    string
	}{
		{"no failures", InstallTaskOutcome{}, "success"},
		{"partial success", InstallTaskOutcome{Failures: []ArchiveFailure{{}}, SuccessCount: &one}, "partial_failure"},
		{"all failed", InstallTaskOutcome{Failures: []ArchiveFailure{{}}, SuccessCount: &zero}, "failure"},
		{"unknown result count", InstallTaskOutcome{Failures: []ArchiveFailure{{}}}, "unknown"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StatusForInstallOutcome(tc.outcome); got != tc.want {
				t.Fatalf("install status = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseForgeParentGateFailure(t *testing.T) {
	cases := []struct {
		name string
		err  TaskError
		kind string
		want bool
	}{
		{"missing parent", TaskError{Code: "ParseError", Data: "Forge addon requires installed parent 2658 (author.parent)"}, "missing", true},
		{"missing version", TaskError{Code: "ParseError", Data: "Installed Forge parent author.parent has no recorded version"}, "missing-version", true},
		{"version mismatch", TaskError{Code: "ParseError", Data: "Forge addon requires parent author.parent at ^1.20, installed version is 1.18.0"}, "mismatch", true},
		{"unrelated", TaskError{Code: "ParseError", Data: "bad archive"}, "", false},
		{"wrong error", TaskError{Code: "IOError", Data: "Forge addon requires installed parent 1 (a.b)"}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseForgeParentGateFailure(tc.err)
			if ok != tc.want || (ok && got.Kind != tc.kind) {
				t.Fatalf("got %#v, %v", got, ok)
			}
		})
	}
}
