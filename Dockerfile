# --- STAGE 1: Build the Go binary ---
FROM golang:1.26-bookworm AS builder

# Set the working directory
WORKDIR /app

# Copy dependency files first (for better caching)
COPY go.mod go.sum ./
RUN go mod download

# Copy source code and build
COPY . .
RUN go build -o /go-asr-telegram-transcriber .

# --- STAGE 2: Create the final lean image ---
FROM debian:bookworm-slim

# Install FFmpeg and clean up apt cache to keep image small
RUN apt-get update && apt-get install -y \
    ffmpeg \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# Copy the binary from the builder stage
COPY --from=builder /go-asr-telegram-transcriber /usr/local/bin/go-asr-telegram-transcriber

# Non-root user and a state directory for the timing log.
# The chown carries over into a named volume on its first mount.
# APP_UID is pinned via build arg (not auto-allocated) so rebuilds always
# produce the same uid and existing volume files stay writable; default 1000
# matches the first regular user on most hosts.
ARG APP_UID=1000
RUN useradd --uid ${APP_UID} --no-create-home transcriber \
    && mkdir -p /var/lib/go-transcriber \
    && chown transcriber /var/lib/go-transcriber

# The non-root user has no writable home, so point the timing log at the
# state directory (mount a volume there to persist it across recreations).
ENV TIMING_LOG_PATH=/var/lib/go-transcriber/timing_log.jsonl

USER transcriber

# Set the working directory
WORKDIR /app

# Run the app
ENTRYPOINT ["go-asr-telegram-transcriber"]
