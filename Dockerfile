# ── Build stage ─────────────────────────────────────────────────────────────
FROM golang:1.24-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o opencode-github .

# ── Runtime stage ────────────────────────────────────────────────────────────
FROM alpine:3.21

# Install Node.js (for opencode CLI) and git
RUN apk add --no-cache nodejs npm git ca-certificates && \
    npm install -g opencode-ai@latest

WORKDIR /app
COPY --from=builder /app/opencode-github .
COPY opencode.json .

EXPOSE 8080

ENTRYPOINT ["./opencode-github"]
