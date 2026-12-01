package logger

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestNewWithWriter_JSONAndLevels(t *testing.T) {
	t.Run("development logs debug messages", func(t *testing.T) {
		var buf bytes.Buffer
		log := NewWithWriter("development", &buf)
		log.Debug("debug event", "key", "val")

		if buf.Len() == 0 {
			t.Fatalf("expected debug log output in development mode")
		}

		var entry map[string]any
		if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
			t.Fatalf("expected valid JSON log output, got error: %v", err)
		}
		if entry["service"] != "multifinance-service" {
			t.Errorf("expected service field, got %v", entry["service"])
		}
		if entry["msg"] != "debug event" {
			t.Errorf("expected msg=debug event, got %v", entry["msg"])
		}
	})

	t.Run("production suppresses debug messages", func(t *testing.T) {
		var buf bytes.Buffer
		log := NewWithWriter("production", &buf)
		log.Debug("should not appear")
		if buf.Len() != 0 {
			t.Errorf("expected debug log to be suppressed in production, got %s", buf.String())
		}

		log.Info("info event")
		if buf.Len() == 0 {
			t.Errorf("expected info log output in production")
		}
	})
}

func TestMaskNIK(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "", want: ""},
		{input: "1234", want: "****"},
		{input: "123456", want: "12**56"},
		{input: "3201234567890001", want: "3201********0001"},
		{input: "  3201234567890001  ", want: "3201********0001"},
	}

	for _, tc := range tests {
		if got := MaskNIK(tc.input); got != tc.want {
			t.Errorf("MaskNIK(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestMaskEmail(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "", want: ""},
		{input: "not-an-email", want: "***"},
		{input: "a@example.com", want: "*@example.com"},
		{input: "ab@example.com", want: "a*@example.com"},
		{input: "budi@example.com", want: "b**i@example.com"},
		{input: "annisa.putri@example.com", want: "a**********i@example.com"},
	}

	for _, tc := range tests {
		if got := MaskEmail(tc.input); got != tc.want {
			t.Errorf("MaskEmail(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
