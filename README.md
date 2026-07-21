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
2. Sends the user an info message with **file duration, size, and estimated
   response time** (learned from previous runs, see below).
3. Re-encodes the audio to 16 kHz mono MP3 via `ffmpeg`.
4. Uploads the re-encoded file to the remote ASR server (`POST /asr`).
5. Returns the transcript followed by a **timing summary**:

```
Re-encoding/transcription: 1.20s/13.41s
Total: 14.83s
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

`audio_sec` is the audio length, `elapsed_sec` is the total response time
(download + re-encoding + transcription). The bot loads the log once at
startup, keeps the history in memory, and computes the factor as
`sum(elapsed) / sum(audio)` over the last 100 records, so the estimate
tracks your actual hardware and model speed. Until there is history, the
static `EST_FACTOR` is used.

The log file is best-effort: if it is missing or not accessible (e.g. a
read-only filesystem), the bot still learns from transcriptions completed
during the current run — the history is just lost on restart.

The file is append-only, so several bot processes can safely share it
(each process picks up the others' records when it starts).
By default it lives in the XDG state directory
(`~/.local/state/go-transcriber/timing_log.jsonl` unless `$XDG_STATE_HOME`
is set); the bot creates the directory on first write, no root rights
needed. Override the location with `TIMING_LOG_PATH`.

In Docker the image runs as a non-root user (uid `1000` by default,
override with the `APP_UID` build arg or an `APP_UID` variable in `.env`)
and stores the log in `/var/lib/go-transcriber/timing_log.jsonl`; the
compose files mount the named volume `transcriber-state` there so the
history survives container rebuilds. The uid is pinned, so rebuilds and
image updates keep the volume writable. If you change `APP_UID` (or are
upgrading from an image that used an auto-allocated uid), fix the volume
ownership once:

```bash
docker compose down
docker volume rm <project>_transcriber-state   # drops timing history
docker compose up -d --build
# or, to keep the history, instead of removing the volume:
docker run --rm -v <project>_transcriber-state:/data busybox chown -R 1000 /data
```

To reset the statistics (e.g. after moving to different hardware or a
different Whisper model), simply delete the history file:

```bash
rm ~/.local/state/go-transcriber/timing_log.jsonl
# or, when running via docker compose:
docker compose exec go-asr-telegram-transcriber rm /var/lib/go-transcriber/timing_log.jsonl
```

## File layout

```
.
├── main.go       — bot initialisation, signal handling
├── config.go     — configuration loading (env vars + token file)
├── handler.go    — Telegram message routing, download, timing, replies
├── asr.go        — ffmpeg re-encoding + remote ASR HTTP client
├── history.go    — timing log (JSONL) + response-time estimation
└── go.mod
```
