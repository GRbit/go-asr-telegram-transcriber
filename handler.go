package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/rs/zerolog"
)

// Handler holds a reference to Config and implements the bot message handler.
type Handler struct {
	cfg *Config
}

func newHandler(cfg *Config) *Handler {
	return &Handler{cfg: cfg}
}

// audioMeta captures the fields we need regardless of voice vs. audio message type.
type audioMeta struct {
	fileID      string
	durationSec int
	fileSize    int64
	fileName    string
}

var lg = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr})

// handle is the bot's default handler — called for every incoming update.
func (h *Handler) handle(ctx context.Context, b *bot.Bot, update *models.Update) {
	msg := update.Message
	if msg == nil || msg.From == nil {
		return
	}

	if !h.isAllowed(msg.From.ID) {
		sendPlain(ctx, b, msg.Chat.ID, "You are not authorized to use this bot.")
		return
	}

	lg.Info().Any("msg", msg).Send()

	var meta audioMeta
	switch {
	case msg.Voice != nil:
		meta = audioMeta{
			fileID:      msg.Voice.FileID,
			durationSec: msg.Voice.Duration,
			fileSize:    msg.Voice.FileSize,
			fileName:    fmt.Sprintf("voice_%d.ogg", msg.ID),
		}
	case msg.VideoNote != nil:
		meta = audioMeta{
			fileID:      msg.VideoNote.FileID,
			durationSec: msg.VideoNote.Duration,
			fileSize:    int64(msg.VideoNote.FileSize),
			fileName:    fmt.Sprintf("videonote_%d.mp4", msg.ID),
		}
	case msg.Audio != nil:
		name := msg.Audio.FileName
		if name == "" {
			name = fmt.Sprintf("audio_%d", msg.ID)
		}
		meta = audioMeta{
			fileID:      msg.Audio.FileID,
			durationSec: msg.Audio.Duration,
			fileSize:    msg.Audio.FileSize,
			fileName:    name,
		}
	case msg.Video != nil:
		name := msg.Video.FileName
		if name == "" {
			name = fmt.Sprintf("video_%d.mp4", msg.ID)
		}
		meta = audioMeta{
			fileID:      msg.Video.FileID,
			durationSec: int(msg.Video.Duration),
			fileSize:    msg.Video.FileSize,
			fileName:    name,
		}
	default: // not a supported media type
		sendPlain(ctx, b, msg.Chat.ID, "Please send an audio file or voice message for transcription, other formats are not supported.")
		return
	}

	totalStart := time.Now()

	sendHTML(ctx, b, msg.Chat.ID, h.buildInfoMessage(meta))

	tgFile, err := b.GetFile(ctx, &bot.GetFileParams{FileID: meta.fileID})
	if err != nil {
		log.Printf("[user %d] GetFile: %v", msg.From.ID, err)
		sendPlain(ctx, b, msg.Chat.ID, "❌ Failed to retrieve file metadata from Telegram.")
		return
	}

	downloadURL := fmt.Sprintf("https://api.telegram.org/file/bot%s/%s",
		h.cfg.BotToken, tgFile.FilePath)

	tmpIn := filepath.Join(h.cfg.TempDir, meta.fileName)
	if err := downloadToFile(ctx, downloadURL, tmpIn); err != nil {
		log.Printf("[user %d] download: %v", msg.From.ID, err)
		sendPlain(ctx, b, msg.Chat.ID, "❌ Failed to download file from Telegram.")
		return
	}
	defer os.Remove(tmpIn)

	// re-encode with ffmpeg
	recodeStart := time.Now()
	recodedPath, recodeErr := recodeAudio(h.cfg, tmpIn)
	recodeDur := time.Since(recodeStart)

	if recodeErr != nil {
		// fall back to the original file and keep going.
		log.Printf("[user %d] recode warning (using original): %v", msg.From.ID, recodeErr)
		recodedPath = tmpIn
	} else if recodedPath != tmpIn {
		defer os.Remove(recodedPath)
	}

	// send to remote ASR server
	asrStart := time.Now()
	transcript, err := transcribeFile(ctx, h.cfg, recodedPath)
	asrDur := time.Since(asrStart)

	if err != nil {
		log.Printf("[user %d] transcription: %v", msg.From.ID, err)
		sendPlain(ctx, b, msg.Chat.ID, fmt.Sprintf("Transcription failed: %v", err))
		return
	}

	totalDur := time.Since(totalStart)
	if strings.TrimSpace(transcript) == "" {
		transcript = "(no speech detected)"
	}
	sendLong(ctx, b, msg.Chat.ID, transcript)

	if meta.durationSec > 0 {
		if err := appendTiming(h.cfg.TimingLogPath, meta.durationSec, totalDur); err != nil {
			lg.Warn().Err(err).Str("path", h.cfg.TimingLogPath).Msg("failed to record timing")
		}
	}

	sendHTML(ctx, b, msg.Chat.ID, buildTimingSummaryMessage(totalDur, recodeDur, asrDur))
}

// estFactor returns the elapsed/audio ratio learned from the timing log,
// falling back to the static cfg.EstFactor when there is no history yet.
// The log is re-read on every call so records appended by other transcriber
// processes are picked up immediately; the file stays tiny, so this is cheap.
func (h *Handler) estFactor() float64 {
	records, err := loadTimings(h.cfg.TimingLogPath)
	if err != nil {
		lg.Warn().Err(err).Str("path", h.cfg.TimingLogPath).
			Msg("failed to load timing log, using static estimate factor")
		return h.cfg.EstFactor
	}
	factor := estimateFactor(records, h.cfg.EstFactor)
	lg.Debug().Float64("factor", factor).Int("records", len(records)).Msg("estimate factor computed")
	return factor
}

func (h *Handler) buildInfoMessage(m audioMeta) string {
	estSec := float64(m.durationSec) * h.estFactor()
	var estStr string
	if estSec < 60 {
		estStr = fmt.Sprintf("~%.0f sec", estSec)
	} else {
		estStr = fmt.Sprintf("~%.1f min", estSec/60)
	}

	lines := []string{
		fmt.Sprintf("Duration: <code>%s</code>; Size: <code>%s</code>;",
			fmtDuration(m.durationSec), fmtBytes(m.fileSize)),
	}
	lines = append(lines,
		fmt.Sprintf("Estimated response time: <b>%s</b>", estStr),
	)
	return strings.Join(lines, "\n")
}

func buildTimingSummaryMessage(total, recode, asr time.Duration) string {
	return strings.Join([]string{
		fmt.Sprintf("Re-encoding/transcription: <code>%s/%s</code>", fmtElapsed(recode), fmtElapsed(asr)),
		fmt.Sprintf("Total: <code>%s</code>", fmtElapsed(total)),
	}, "\n")
}

func sendPlain(ctx context.Context, b *bot.Bot, chatID int64, text string) {
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: chatID,
		Text:   text,
	}); err != nil {
		log.Printf("SendMessage (plain): %v", err)
	}
}

func sendHTML(ctx context.Context, b *bot.Bot, chatID int64, text string) {
	if _, err := b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:    chatID,
		Text:      text,
		ParseMode: models.ParseModeHTML,
	}); err != nil {
		log.Printf("SendMessage (html): %v", err)
	}
}

// sendLong splits a plain-text message into ≤4000-char chunks.
func sendLong(ctx context.Context, b *bot.Bot, chatID int64, text string) {
	const maxLen = 4000
	for len(text) > 0 {
		if len(text) <= maxLen {
			sendPlain(ctx, b, chatID, text)
			break
		}
		// Prefer splitting at a newline.
		cut := maxLen
		if nl := strings.LastIndex(text[:cut], "\n"); nl > 0 {
			cut = nl + 1
		}
		sendPlain(ctx, b, chatID, text[:cut])
		text = text[cut:]
	}
}

func downloadToFile(ctx context.Context, url, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = io.Copy(f, resp.Body)
	return err
}

// fmtDuration formats a duration given as integer seconds.
func fmtDuration(sec int) string {
	h, rem := sec/3600, sec%3600
	m, s := rem/60, rem%60
	if h > 0 {
		return fmt.Sprintf("%dh %02dm %02ds", h, m, s)
	}
	if m > 0 {
		return fmt.Sprintf("%dm %02ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

// fmtElapsed formats a time.Duration for display.
func fmtElapsed(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.2fs", d.Seconds())
	default:
		m := int(d.Minutes())
		s := int(d.Seconds()) % 60
		return fmt.Sprintf("%dm %02ds", m, s)
	}
}

// fmtBytes formats a byte count as a human-readable string.
func fmtBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

func (h *Handler) isAllowed(userID int64) bool {
	if len(h.cfg.AllowedUserIDs) == 0 {
		return true // no restriction configured
	}
	return h.cfg.AllowedUserIDs[userID]
}
