package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// maxTimingRecords limits how many of the most recent records are used for
// the estimate, so the factor adapts if hardware or the ASR model changes.
const maxTimingRecords = 100

// defaultTimingLogPath returns the timing log location unless TIMING_LOG_PATH
// overrides it. Follows the XDG Base Directory spec: $XDG_STATE_HOME
// (default ~/.local/state) is the place for history and state that should
// survive restarts, and it needs no root rights.
func defaultTimingLogPath() string {
	stateDir := os.Getenv("XDG_STATE_HOME")
	if stateDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			lg.Warn().Err(err).Msg("cannot resolve home dir, keeping timing log in temp dir")
			return filepath.Join(os.TempDir(), "go-transcriber", "timing_log.jsonl")
		}
		stateDir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(stateDir, "go-transcriber", "timing_log.jsonl")
}

// timingRecord is one completed transcription: how long the audio was and
// how long the full response took. Serialized as one JSON object per line
// (JSONL) in the timing log.
type timingRecord struct {
	Time       string  `json:"time"`
	AudioSec   float64 `json:"audio_sec"`
	ElapsedSec float64 `json:"elapsed_sec"`
}

// appendTiming writes one JSON record to the timing log. The file is
// append-only, one record per line (JSONL), so several transcriber
// processes can share it safely.
func appendTiming(path string, audioSec int, elapsed time.Duration) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create timing log dir: %w", err)
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open timing log: %w", err)
	}
	defer f.Close()

	line, err := json.Marshal(timingRecord{
		Time:       time.Now().UTC().Format(time.RFC3339),
		AudioSec:   float64(audioSec),
		ElapsedSec: elapsed.Seconds(),
	})
	if err != nil {
		return fmt.Errorf("marshal timing record: %w", err)
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write timing log: %w", err)
	}

	lg.Debug().Str("path", path).Int("audio_sec", audioSec).
		Float64("elapsed_sec", elapsed.Seconds()).Msg("timing record appended")

	return nil
}

// loadTimings reads all records from the timing log. Malformed lines are
// skipped so a partially written or hand-edited file never breaks the bot.
func loadTimings(path string) ([]timingRecord, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("open timing log: %w", err)
	}
	defer f.Close()

	var records []timingRecord
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		rec, ok := parseTimingLine(sc.Text())
		if !ok {
			lg.Debug().Str("line", sc.Text()).Msg("skipping malformed timing log line")
			continue
		}
		records = append(records, rec)
	}
	if err := sc.Err(); err != nil {
		return records, fmt.Errorf("read timing log: %w", err)
	}

	lg.Debug().Str("path", path).Int("records", len(records)).Msg("timing log loaded")

	return records, nil
}

// parseTimingLine parses one JSONL record like
// {"time":"...","audio_sec":143,"elapsed_sec":41.2} and validates it.
func parseTimingLine(line string) (timingRecord, bool) {
	var rec timingRecord
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		return timingRecord{}, false
	}
	if rec.AudioSec <= 0 || rec.ElapsedSec <= 0 {
		return timingRecord{}, false
	}
	return rec, true
}

// estimateFactor derives elapsed/audio from the most recent records.
// Summing before dividing weights the estimate by audio length, so short
// clips with high fixed overhead do not dominate. Returns fallback when
// there is no usable history.
func estimateFactor(records []timingRecord, fallback float64) float64 {
	if len(records) > maxTimingRecords {
		records = records[len(records)-maxTimingRecords:]
	}

	var sumAudio, sumElapsed float64
	for _, r := range records {
		sumAudio += r.AudioSec
		sumElapsed += r.ElapsedSec
	}
	if sumAudio <= 0 {
		return fallback
	}

	return sumElapsed / sumAudio
}
