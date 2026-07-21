package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/go-telegram/bot"
	"github.com/rs/zerolog"
)

func main() {
	cfg := loadConfig()

	// Default level is info: debug output includes full message payloads
	// (private user content), so it must be an explicit operator opt-in.
	if lvl, err := zerolog.ParseLevel(cfg.LogLevel); err == nil {
		lg = lg.Level(lvl)
	} else {
		log.Printf("invalid LOG_LEVEL %q: %v — using level info", cfg.LogLevel, err)
		lg = lg.Level(zerolog.InfoLevel)
	}

	h := newHandler(cfg)

	b, err := bot.New(cfg.BotToken, bot.WithDefaultHandler(h.handle))
	if err != nil {
		log.Fatalf("failed to create bot: %v", err)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if len(cfg.AllowedUserIDs) > 0 {
		log.Printf("bot started — %d allowed user(s)", len(cfg.AllowedUserIDs))
	} else {
		log.Println("bot started — no user restrictions (set ALLOWED_USER_IDS to restrict access)")
	}

	b.Start(ctx)
}
