package main

import (
	"log"
	"os"
	"strconv"
	"strings"
)

// Config holds all runtime settings for the bot.
type Config struct {
	// Telegram
	BotToken       string
	AllowedUserIDs map[int64]bool // empty = allow everyone

	// Remote ASR server (whisper-asr-webservice or compatible)
	ASRURL      string
	ASRLanguage string // "auto" lets the server detect
	ASREngine   string // "faster_whisper" | "whisperx" | "openai_whisper"
	ASRTimeout  int    // seconds
	ASRRetries  int

	// Audio re-encoding (via ffmpeg before upload)
	FFmpegSample string // e.g. "16000"

	// Misc
	TempDir       string
	EstFactor     float64 // fallback factor when the timing log has no data yet
	TimingLogPath string  // append-only log of (audio length, response time) records
	LogLevel      string  // zerolog level name; "debug" includes full message payloads
}

func loadConfig() *Config {
	cfg := &Config{
		ASRURL:        envOr("ASR_URL", "http://localhost:9000"),
		ASRLanguage:   envOr("ASR_LANGUAGE", "auto"),
		ASREngine:     envOr("ASR_ENGINE", "faster_whisper"),
		ASRTimeout:    envIntOr("ASR_TIMEOUT", 300),
		ASRRetries:    envIntOr("ASR_RETRIES", 3),
		FFmpegSample:  envOr("FFMPEG_SAMPLERATE", "16000"),
		TempDir:       envOr("TEMP_DIR", os.TempDir()),
		EstFactor:     envFloatOr("EST_FACTOR", 0.3),
		TimingLogPath: envOr("TIMING_LOG_PATH", defaultTimingLogPath()),
		LogLevel:      envOr("LOG_LEVEL", "info"),
	}

	cfg.BotToken = os.Getenv("TELEGRAM_BOT_TOKEN")
	if cfg.BotToken == "" {
		if data, err := os.ReadFile("config/bot_token.txt"); err == nil {
			cfg.BotToken = strings.TrimSpace(string(data))
		}
	}
	if cfg.BotToken == "" {
		log.Fatal("bot token not found — set TELEGRAM_BOT_TOKEN or create config/bot_token.txt")
	}

	// Allowed users: comma-separated Telegram user IDs.
	// Leave ALLOWED_USER_IDS empty to allow every user.
	cfg.AllowedUserIDs = make(map[int64]bool)
	if raw := os.Getenv("ALLOWED_USER_IDS"); raw != "" {
		for _, s := range strings.Split(raw, ",") {
			s = strings.TrimSpace(s)
			if id, err := strconv.ParseInt(s, 10, 64); err == nil && id > 0 {
				cfg.AllowedUserIDs[id] = true
			}
		}
	}

	return cfg
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envIntOr(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envFloatOr(key string, def float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return def
}
