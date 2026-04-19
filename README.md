# whisper-tg-bot

A minimal Telegram bot that transcribes voice messages and audio files via a
remote [whisper-asr-webservice](https://github.com/ahmetoner/whisper-asr-webservice)
endpoint. No local Whisper model supported.

## What it does

1. Receive a voice message or audio file upload.
2. Sends the user an info message with **file duration, size, and estimated
   transcription time**.
3. Re-encodes the audio to 16 kHz mono MP3 via `ffmpeg`.
4. Upload the re-encoded file to the remote ASR server (`POST /asr`).
5. Returns the transcript followed by a **timing summary**:

```
Time:
total/re-encoding/transcription
14.83s / 1.20s / 13.41s
```

## Prerequisites
* `ffmpeg` for audio re-encoding before upload
* A running [whisper-asr-webservice](https://github.com/ahmetoner/whisper-asr-webservice) for remote transcription
(could be run locally or on a server with GPU, or use a hosted API service with compatible interface)

## Quick start

Clone, configure, and build:
```bash
git clone https://github.com/grbit/go-asr-telegram-transcriber # clone the repo
cd go-asr-telegram-transcriber                                 # change to the project directory
go mod tidy                                                    # fetch dependencies
```

Configure (copy and edit the env example)
```bash
cp .env.example .env
$EDITOR .env          # set TELEGRAM_BOT_TOKEN, ASR_URL, ALLOWED_USER_IDS
```

Source env and run
```bash
set -a && source .env && set +a
go run .
```

— or build a binary —
```bash
go build -o whisper-tg-bot .
set -a && source .env && set +a
./whisper-tg-bot
```

## Configuration

All settings are environment variables (see `.env.example`).

| Variable | Default | Description |
|----------|---------|-------------|
| `TELEGRAM_BOT_TOKEN` | *(required)* | Bot token from @BotFather; or place in `config/bot_token.txt` |
| `ALLOWED_USER_IDS` | *(empty = all)* | Comma-separated Telegram user IDs who will be able to use the bot (use @username_to_id_bot to know users IDs) |
| `ASR_URL` | `http://localhost:9000` | Remote Whisper ASR URL |
| `ASR_LANGUAGE` | `auto` | Whisper language code, or `auto` for detection |
| `ASR_ENGINE` | `faster_whisper` | `faster_whisper` \| `whisperx` \| `openai_whisper` |
| `ASR_TIMEOUT` | `300` | Per-request timeout (seconds) |
| `ASR_RETRIES` | `3` | Retry count with exponential back-off |
| `FFMPEG_BITRATE` | `64k` | Output bitrate for re-encoding. |
| `FFMPEG_SAMPLERATE` | `16000` | Output sample rate (Hz). Set to the same value as your Whisper ASR instance. |
| `TEMP_DIR` | system temp | Directory for temporary files |
| `EST_FACTOR` | `0.3` | `est_min = (dur_sec / 60) × factor` |

## File layout

```
.
├── main.go       — bot initialisation, signal handling
├── config.go     — configuration loading (env vars + token file)
├── handler.go    — Telegram message routing, download, timing, replies
├── asr.go        — ffmpeg re-encoding + remote ASR HTTP client
└── go.mod
```
