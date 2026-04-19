package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/go-telegram/bot"
)

func main() {
	cfg := loadConfig()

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
