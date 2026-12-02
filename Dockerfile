# ==============================================================================
# Stage 1: Builder — compile static Go binary with stripped debug symbols
# ==============================================================================
FROM golang:1.27-alpine AS builder

ENV GOTOOLCHAIN=auto

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
COPY docs/swagger ./docs/swagger

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/multifinance-service ./cmd/api

# ==============================================================================
# Stage 2: Runtime — minimal Alpine image running as non-root user
# ==============================================================================
FROM alpine:3.21 AS runtime

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 appgroup \
    && adduser -S -u 10001 -G appgroup appuser \
    && mkdir -p /app/storage/uploads \
    && chown -R appuser:appgroup /app

WORKDIR /app

COPY --from=builder --chown=appuser:appgroup /out/multifinance-service /app/multifinance-service

USER appuser:appgroup

EXPOSE 8080

HEALTHCHECK --interval=15s --timeout=3s --start-period=10s --retries=3 \
    CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/app/multifinance-service"]
