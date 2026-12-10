package logger

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRingLoggerWritesFileAndRing(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	rl := NewRingLogger(dir, &stderr)
	defer rl.Close()

	_, _ = rl.Write([]byte("line one\nline two\n"))

	recent := rl.Recent(10)
	if len(recent) != 2 || recent[0] != "line one" || recent[1] != "line two" {
		t.Fatalf("unexpected ring buffer entries: %v", recent)
	}
	if !strings.Contains(stderr.String(), "line two") {
		t.Fatalf("expected stderr to contain logged text")
	}

	data, err := os.ReadFile(filepath.Join(dir, "autobasix-print.log"))
	if err != nil {
		t.Fatalf("expected log file to exist: %v", err)
	}
	if !strings.Contains(string(data), "line one") {
		t.Fatalf("expected log file to contain line one")
	}
}
