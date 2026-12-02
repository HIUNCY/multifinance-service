package logger

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

// New creates a JSON structured logger writing to stdout with an environment-aware log level.
func New(env string) *slog.Logger {
	return NewWithWriter(env, os.Stdout)
}

// NewWithWriter creates a JSON structured logger writing to the provided io.Writer.
func NewWithWriter(env string, w io.Writer) *slog.Logger {
	level := slog.LevelInfo
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "development", "test":
		level = slog.LevelDebug
	}

	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: level,
	})

	return slog.New(handler).With(
		slog.String("service", "multifinance-service"),
		slog.String("env", env),
	)
}

// MaskNIK redacts the middle characters of an Indonesian NIK to prevent PII leakage in logs.
// Example: "3201234567890001" -> "3201********0001".
func MaskNIK(nik string) string {
	trimmed := strings.TrimSpace(nik)
	runes := []rune(trimmed)
	n := len(runes)
	if n == 0 {
		return ""
	}
	if n <= 4 {
		return strings.Repeat("*", n)
	}
	if n <= 8 {
		return string(runes[:2]) + strings.Repeat("*", n-4) + string(runes[n-2:])
	}
	return string(runes[:4]) + strings.Repeat("*", n-8) + string(runes[n-4:])
}

// MaskEmail redacts the local part of an email address while preserving the domain for troubleshooting.
// Example: "budi.santoso@example.com" -> "b**********o@example.com".
func MaskEmail(email string) string {
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "***"
	}

	local := []rune(parts[0])
	domain := parts[1]
	switch len(local) {
	case 1:
		return "*@" + domain
	case 2:
		return string(local[0]) + "*@" + domain
	default:
		return string(local[0]) + strings.Repeat("*", len(local)-2) + string(local[len(local)-1]) + "@" + domain
	}
}
