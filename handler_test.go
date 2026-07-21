package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestTempFilePathStaysInsideTempDir proves that an attacker-controlled
// Telegram file name (Audio.FileName / Video.FileName) cannot make the
// bot write or delete files outside the configured temp directory.
//
// The check: for every hostile name, the resulting path (after Clean,
// which the OS effectively applies) must still be strictly inside
// tempDir, and must never be tempDir itself.
func TestTempFilePathStaysInsideTempDir(t *testing.T) {
	tempDir := filepath.Join("/", "srv", "bot-tmp")

	hostile := []string{
		"../../home/user/.ssh/authorized_keys",
		"../../../etc/cron.d/evil",
		"..",
		"../",
		"/etc/passwd",
		"foo/../../etc/passwd",
		".",
		"",
	}

	for _, name := range hostile {
		got := filepath.Clean(tempFilePath(tempDir, name))
		if got == tempDir || !strings.HasPrefix(got, tempDir+string(filepath.Separator)) {
			t.Errorf("tempFilePath(%q, %q) = %q — escapes the temp dir", tempDir, name, got)
		}
	}
}

// TestTempFilePathKeepsHarmlessNames documents that ordinary file names
// keep working: the base name (with its extension, which ffmpeg and the
// ASR upload rely on) must survive sanitization.
func TestTempFilePathKeepsHarmlessNames(t *testing.T) {
	tempDir := t.TempDir()

	cases := map[string]string{
		"voice_42.ogg":     "voice_42.ogg",
		"song.mp3":         "song.mp3",
		"my recording.m4a": "my recording.m4a",
	}
	for name, wantBase := range cases {
		got := tempFilePath(tempDir, name)
		if got != filepath.Join(tempDir, wantBase) {
			t.Errorf("tempFilePath(%q, %q) = %q, want %q", tempDir, name, got, filepath.Join(tempDir, wantBase))
		}
	}
}
