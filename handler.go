package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/rs/zerolog"
)

// Handler holds a reference to Config and implements the bot message handler.
type Handler struct {
	cfg     *Config
	timings *timingStore
}

func newHandler(cfg *Config) *Handler {
	return &Handler{
		cfg:     cfg,
		timings: newTimingStore(cfg.TimingLogPath, cfg.EstFactor),
	}
}

// audioMeta captures the fields we need regardless of voice vs. audio message type.
type audioMeta struct {
	fileID      string
	durationSec int
	fileSize    int64
	fileName    string
}

var lg = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr})

// logIncoming records one incoming message. At info level only routing
// metadata is logged: message text, captions, and sender names are
// private user content and belong in logs only when the operator opts
// into debug logging.
func logIncoming(msg *models.Message) {
	lg.Info().
		Int64("user_id", msg.From.ID).
		Int64("chat_id", msg.Chat.ID).
		Int("message_id", msg.ID).
		Msg("incoming message")
	lg.Debug().Any("msg", msg).Msg("incoming message payload")
}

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

	logIncoming(msg)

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

	tmpIn, cleanup, err := requestTempFile(h.cfg.TempDir, meta.fileName)
	if err != nil {
		log.Printf("[user %d] temp file: %v", msg.From.ID, err)
		sendPlain(ctx, b, msg.Chat.ID, "❌ Internal error, please try again later.")
		return
	}
	defer cleanup()

	if err := downloadToFile(ctx, downloadURL, tmpIn); err != nil {
		log.Printf("[user %d] download: %v", msg.From.ID, err)
		sendPlain(ctx, b, msg.Chat.ID, "❌ Failed to download file from Telegram.")
		return
	}

	// re-encode with ffmpeg
	recodeStart := time.Now()
	recodedPath, recodeErr := recodeAudio(h.cfg, tmpIn)
	recodeDur := time.Since(recodeStart)

	if recodeErr != nil {
		// fall back to the original file and keep going.
		log.Printf("[user %d] recode warning (using original): %v", msg.From.ID, recodeErr)
		recodedPath = tmpIn
	}
	// recodedPath sits next to tmpIn in the per-request dir, so the
	// deferred cleanup removes it as well.

	// send to remote ASR server
	asrStart := time.Now()
	transcript, err := transcribeFile(ctx, h.cfg, recodedPath)
	asrDur := time.Since(asrStart)

	if err != nil {
		log.Printf("[user %d] transcription: %v", msg.From.ID, err)
		sendPlain(ctx, b, msg.Chat.ID, transcriptionFailureMessage(err))
		return
	}

	totalDur := time.Since(totalStart)
	if strings.TrimSpace(transcript) == "" {
		transcript = "(no speech detected)"
	}
	sendLong(ctx, b, msg.Chat.ID, transcript)

	if meta.durationSec > 0 {
		h.timings.add(meta.durationSec, totalDur)
	}

	sendHTML(ctx, b, msg.Chat.ID, buildTimingSummaryMessage(totalDur, recodeDur, asrDur))
}

func (h *Handler) buildInfoMessage(m audioMeta) string {
	factor := h.timings.factor()
	lg.Debug().Float64("factor", factor).Msg("estimate factor computed")
	estSec := float64(m.durationSec) * factor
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

// transcriptionFailureMessage builds the user-facing text for a failed
// transcription. The error itself never goes to the chat: it embeds raw
// ASR backend responses and the internal ASR URL, which are operator
// details — they are logged server-side at the call site instead.
func transcriptionFailureMessage(err error) string {
	lg.Debug().Err(err).Msg("building user-facing transcription failure message")
	return "Transcription failed, please try again later. If the problem persists, contact the bot operator."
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

// requestTempFile returns the download destination for one incoming file
// and a cleanup function releasing everything the request created on disk.
// Each request gets its own directory under baseDir: file names arrive
// from the Telegram client, so concurrent requests may carry the same
// name and must not share a path — one user's audio would overwrite
// another's mid-flight. MkdirTemp also creates the directory with mode
// 0700, keeping user audio unreadable to other local users, and lets
// cleanup drop derived files (the recoded ffmpeg output) in one call.
func requestTempFile(baseDir, name string) (string, func(), error) {
	dir, err := os.MkdirTemp(baseDir, "transcribe-")
	if err != nil {
		return "", nil, fmt.Errorf("create request temp dir: %w", err)
	}
	lg.Debug().Str("dir", dir).Str("name", name).Msg("request temp dir created")

	cleanup := func() {
		if err := os.RemoveAll(dir); err != nil {
			lg.Warn().Err(err).Str("dir", dir).Msg("failed to remove request temp dir")
			return
		}
		lg.Debug().Str("dir", dir).Msg("request temp dir removed")
	}
	return tempFilePath(dir, name), cleanup, nil
}

// tempFilePath returns the download destination inside tempDir for an
// incoming file name. Audio/Video file names arrive verbatim from the
// Telegram client, so the name is attacker-controlled: only its base
// name is used, which confines the path to tempDir.
func tempFilePath(tempDir, name string) string {
	base := filepath.Base(filepath.Clean(name))
	if base == "." || base == ".." || base == string(filepath.Separator) {
		lg.Debug().Str("name", name).Msg("unusable incoming file name, using fallback")
		base = "file"
	}
	return filepath.Join(tempDir, base)
}

// botTokenRe matches the token part of a Telegram Bot API URL
// (".../file/bot<id>:<secret>/...") so it can be redacted from errors.
var botTokenRe = regexp.MustCompile(`bot\d+:[\w-]+`)

// redactBotToken masks the bot token in s so URLs pointing at the
// Telegram Bot API are safe to log.
func redactBotToken(s string) string {
	return botTokenRe.ReplaceAllString(s, "bot<redacted>")
}

func downloadToFile(ctx context.Context, url, dest string) error {
	lg.Debug().Str("url", redactBotToken(url)).Str("dest", dest).Msg("downloading telegram file")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		// The error text embeds the request URL, which contains the bot
		// token; flatten to a redacted string so no wrapped error in the
		// chain keeps the secret either.
		return errors.New(redactBotToken(err.Error()))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return errors.New(redactBotToken(err.Error()))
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
