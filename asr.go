package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"strconv"
)

// recodeAudio converts the input audio file to a cfg.FFmpegSample kHz mono MP3 using ffmpeg.
// This normalises the format before sending to the ASR server and gives us a
// reliable "re-encoding time" measurement.
//
// If ffmpeg is not available or fails, the caller falls back to the original file.
// Returns the output path; if no conversion was performed, it may equal inputPath.
func recodeAudio(cfg *Config, inputPath string) (string, error) {
	outputPath := strings.TrimSuffix(inputPath, filepath.Ext(inputPath)) + "_asr.mp3"

	bitrate := "64k"
	if s, err := strconv.Atoi(cfg.FFmpegSample); err == nil && s >= 24000 {
		bitrate = "128k"
	}

	cmd := exec.Command("ffmpeg",
		"-v", "error", // suppress all but errors
		"-y", // overwrite without asking
		"-i", inputPath,
		"-vn", // no video (just in case)
		"-c:a", "libmp3lame",
		"-b:a", bitrate,
		"-ar", cfg.FFmpegSample,
		"-ac", "1", // mono
		outputPath,
	)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("ffmpeg: %w — %s", err, strings.TrimSpace(stderr.String()))
	}

	return outputPath, nil
}

// transcribeFile uploads audioPath to the remote ASR server and returns the
// plain-text transcript.  It retries up to cfg.ASRRetries times with
// exponential back-off on transient errors.
func transcribeFile(ctx context.Context, cfg *Config, audioPath string) (string, error) {
	endpoint := strings.TrimRight(cfg.ASRURL, "/") + "/asr"

	q := url.Values{}
	q.Set("task", "transcribe")
	q.Set("output", "txt")
	q.Set("encode", "true") // let the server re-encode if needed too
	if cfg.ASRLanguage != "" && cfg.ASRLanguage != "auto" {
		q.Set("language", cfg.ASRLanguage)
	}
	if cfg.ASREngine == "faster_whisper" {
		q.Set("vad_filter", "true")
	}
	fullURL := endpoint + "?" + q.Encode()

	// Read the file once; bytes are reused across retry attempts.
	fileBytes, err := os.ReadFile(audioPath)
	if err != nil {
		return "", fmt.Errorf("read audio file: %w", err)
	}

	client := &http.Client{Timeout: time.Duration(cfg.ASRTimeout) * time.Second}

	var lastErr error
	for attempt := 1; attempt <= cfg.ASRRetries; attempt++ {
		if attempt > 1 {
			wait := time.Duration(1<<(attempt-1)) * time.Second // 2s, 4s, 8s …
			log.Printf("ASR retry %d/%d in %s…", attempt, cfg.ASRRetries, wait)
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(wait):
			}
		}

		body, contentType, err := buildMultipart(fileBytes, filepath.Base(audioPath))
		if err != nil {
			return "", fmt.Errorf("build multipart body: %w", err)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, body)
		if err != nil {
			return "", fmt.Errorf("create request: %w", err)
		}
		req.Header.Set("Content-Type", contentType)

		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("attempt %d: %w", attempt, err)
			log.Printf("ASR request failed: %v", lastErr)
			continue
		}

		respBytes, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("attempt %d: read response: %w", attempt, err)
			continue
		}

		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("attempt %d: server %d: %s",
				attempt, resp.StatusCode, clip(string(respBytes), 300))
			log.Printf("ASR server error: %v", lastErr)
			continue
		}

		return strings.TrimSpace(string(respBytes)), nil
	}

	return "", fmt.Errorf("all %d ASR attempt(s) failed; last error: %w", cfg.ASRRetries, lastErr)
}

// buildMultipart creates a multipart/form-data body with the audio file.
func buildMultipart(fileBytes []byte, filename string) (io.Reader, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	part, err := w.CreateFormFile("audio_file", filename)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(fileBytes); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &buf, w.FormDataContentType(), nil
}

// clip truncates s to at most n bytes, appending "…" if trimmed.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
