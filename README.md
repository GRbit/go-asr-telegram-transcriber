# go-asr-telegram-transcriber

+[![Go Reference](https://pkg.go.dev/badge/github.com/grbit/go-asr-telegram-transcriber.svg)](https://pkg.go.dev/github.com/grbit/go-asr-telegram-transcriber)
+[![Go Report Card](https://goreportcard.com/badge/github.com/grbit/go-asr-telegram-transcriber)](https://goreportcard.com/report/github.com/grbit/go-asr-telegram-transcriber)
+[![Go Version](https://img.shields.io/github/go-mod/go-version/GRbit/go-asr-telegram-transcriber)](go.mod)
+[![License: AGPL-3.0](https://img.shields.io/github/license/GRbit/go-asr-telegram-transcriber)](LICENSE)

A minimal Telegram bot that transcribes voice messages and audio files via a
remote [whisper-asr-webservice](https://github.com/ahmetoner/whisper-asr-webservice)
endpoint. No local Whisper model supported.

## What it does

1. Receives a voice message, video note, audio file, or video file.
2. Sends the user an info message with file duration, size, and estimated
   response time (learned from previous runs, see below).
3. Re-encodes the audio to 16 kHz mono MP3 via `ffmpeg`.
4. Uploads the re-encoded file to the remote ASR server (`POST /asr`).
5. Returns the transcript followed by a timing summary:

```
Re-encoding/transcription: 1.20s/13.41s
Total: 14.83s
```

## Prerequisites for running locally (not in docker)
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
go build -o go-asr-telegram-transcriber .
set -a && source .env && set +a
./go-asr-telegram-transcriber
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
| `FFMPEG_SAMPLERATE` | `16000` | Output sample rate (Hz). Set to the same value as your Whisper ASR instance. Also selects the MP3 bitrate: 64k, or 128k for rates >= 24000 Hz |
| `TEMP_DIR` | system temp | Directory for temporary files |
| `EST_FACTOR` | `0.3` | Fallback estimate factor used until the timing log has data |
| `TIMING_LOG_PATH` | `$XDG_STATE_HOME/go-transcriber/timing_log.jsonl` | Timing history used for response-time estimates (`$XDG_STATE_HOME` defaults to `~/.local/state`) |

## Response time estimation

The "Estimated response time" in the info message is learned from previous
runs. After every successful transcription the bot appends one JSON record
to the timing log (JSONL, one object per line):

```json
{"time":"2026-07-21T14:02:11Z","audio_sec":143,"elapsed_sec":41.2}
```

To reset the statistics (e.g. after moving to different hardware or a
different Whisper model), simply delete the history file:

```bash
rm ~/.local/state/go-transcriber/timing_log.jsonl
# or, when running via docker compose:
docker compose exec go-asr-telegram-transcriber rm /var/lib/go-transcriber/timing_log.jsonl
```
