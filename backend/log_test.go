package backend

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestLogWritesStructuredDiagnostic(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	if err := (&App{}).Log("diagnostic"); err != nil {
		t.Fatalf("Log returned error: %v", err)
	}

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("parse log record: %v; output = %q", err, output.String())
	}
	if record["msg"] != "diagnostic" {
		t.Errorf("message = %v, want diagnostic", record["msg"])
	}
	if record["source"] != "frontend" {
		t.Errorf("source = %v, want frontend", record["source"])
	}
	if record["level"] != "INFO" {
		t.Errorf("level = %v, want INFO", record["level"])
	}
}
