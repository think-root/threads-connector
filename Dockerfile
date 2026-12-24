# Build
FROM golang:1.25.5-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG APP_VERSION=dev
RUN go build -ldflags="-X 'github.com/think-root/threads-connector/internal/config.Version=${APP_VERSION}'" -o threads-connector ./cmd/server/main.go

# Runtime
FROM alpine:3.16
WORKDIR /app
COPY --from=builder /app/threads-connector .
COPY .env /app/.env
EXPOSE ${PORT}

HEALTHCHECK --interval=30s --timeout=3s \
  CMD wget --no-verbose --tries=1 --spider http://localhost:${PORT}/health || exit 1

CMD ["./threads-connector"]