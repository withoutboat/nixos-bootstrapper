package main

import (
	"strings"
	"testing"
)

func TestSanitizeCrashLogText(t *testing.T) {
	got := sanitizeCrashLogText("wifi=secret AGE-SECRET-KEY-1ABC123", "secret")
	if strings.Contains(got, "secret") || strings.Contains(got, "AGE-SECRET-KEY-1ABC123") {
		t.Fatalf("sensitive value was not redacted: %q", got)
	}
	if !strings.Contains(got, "[REDACTED]") || !strings.Contains(got, "[REDACTED_AGE_SECRET]") {
		t.Fatalf("expected redaction markers, got %q", got)
	}
}
