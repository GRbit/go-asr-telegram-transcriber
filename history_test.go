package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppendAndLoadTimings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timings.log")

	if err := appendTiming(path, 120, 36*time.Second); err != nil {
		t.Fatalf("appendTiming: %v", err)
	}
	if err := appendTiming(path, 60, 20*time.Second); err != nil {
		t.Fatalf("appendTiming: %v", err)
	}

	// Every line on disk must be a standalone JSON object (JSONL).
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines on disk, want 2", len(lines))
	}
	for i, line := range lines {
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Errorf("line %d is not valid JSON: %v (%q)", i, err, line)
		}
	}

	records, err := loadTimings(path)
	if err != nil {
		t.Fatalf("loadTimings: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("got %d records, want 2", len(records))
	}
	if records[0].AudioSec != 120 || math.Abs(records[0].ElapsedSec-36) > 0.01 {
		t.Errorf("record 0 = %+v, want audio=120 elapsed=36", records[0])
	}
	if records[1].AudioSec != 60 || math.Abs(records[1].ElapsedSec-20) > 0.01 {
		t.Errorf("record 1 = %+v, want audio=60 elapsed=20", records[1])
	}
}

func TestLoadTimingsMissingFile(t *testing.T) {
	records, err := loadTimings(filepath.Join(t.TempDir(), "does-not-exist.log"))
	if err != nil {
		t.Fatalf("loadTimings on missing file: %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("got %d records, want 0", len(records))
	}
}

func TestLoadTimingsSkipsMalformedLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timings.jsonl")
	content := "garbage line\n" +
		`{"time":"2026-07-21T10:00:00Z","audio_sec":100,"elapsed_sec":30}` + "\n" +
		`{"time":"2026-07-21T10:01:00Z","audio_sec":"abc","elapsed_sec":30}` + "\n" +
		`{"time":"2026-07-21T10:02:00Z","audio_sec":0,"elapsed_sec":30}` + "\n" +
		`{"time":"2026-07-21T10:03:00Z","audio_sec":50,"elapsed_sec":-1}` + "\n" +
		`{"time":"2026-07-21T10:04:00Z","audio_sec":50}` + "\n" +
		"\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	records, err := loadTimings(path)
	if err != nil {
		t.Fatalf("loadTimings: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("got %d records, want 1 (only the valid line)", len(records))
	}
	if records[0].AudioSec != 100 || records[0].ElapsedSec != 30 {
		t.Errorf("record = %+v, want audio=100 elapsed=30", records[0])
	}
}

func TestDefaultTimingLogPathXDG(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/custom/state")
	want := filepath.Join("/custom/state", "go-transcriber", "timing_log.jsonl")
	if got := defaultTimingLogPath(); got != want {
		t.Errorf("with XDG_STATE_HOME: got %q, want %q", got, want)
	}

	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "/home/testuser")
	want = filepath.Join("/home/testuser", ".local", "state", "go-transcriber", "timing_log.jsonl")
	if got := defaultTimingLogPath(); got != want {
		t.Errorf("without XDG_STATE_HOME: got %q, want %q", got, want)
	}
}

func TestEstimateFactorFallbackWhenEmpty(t *testing.T) {
	if got := estimateFactor(nil, 0.3); got != 0.3 {
		t.Errorf("estimateFactor(nil) = %v, want fallback 0.3", got)
	}
}

func TestEstimateFactorFromRecords(t *testing.T) {
	records := []timingRecord{
		{AudioSec: 100, ElapsedSec: 25},
		{AudioSec: 300, ElapsedSec: 75},
	}
	// sum(elapsed)/sum(audio) = 100/400 = 0.25
	if got := estimateFactor(records, 0.3); math.Abs(got-0.25) > 1e-9 {
		t.Errorf("estimateFactor = %v, want 0.25", got)
	}
}

func TestEstimateFactorUsesOnlyRecentRecords(t *testing.T) {
	// Old records with factor 1.0, then maxTimingRecords records with
	// factor 0.5 — only the recent window must be used.
	var records []timingRecord
	for i := 0; i < 50; i++ {
		records = append(records, timingRecord{AudioSec: 10, ElapsedSec: 10})
	}
	for i := 0; i < maxTimingRecords; i++ {
		records = append(records, timingRecord{AudioSec: 10, ElapsedSec: 5})
	}
	if got := estimateFactor(records, 0.3); math.Abs(got-0.5) > 1e-9 {
		t.Errorf("estimateFactor = %v, want 0.5 (recent window only)", got)
	}
}
