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

# Set the working directory
WORKDIR /app

# Run the app
ENTRYPOINT ["go-asr-telegram-transcriber"]
