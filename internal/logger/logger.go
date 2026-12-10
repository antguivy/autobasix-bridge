package logger

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	maxLogBytes    = 5 << 20 // 5 MiB per file
	maxLogBackups  = 3
	maxRingEntries = 100
)

// RingLogger writes log lines to stderr, a size-rotated log file, and an
// in-memory ring buffer exposed by GET /diagnostics.
type RingLogger struct {
	mu       sync.Mutex
	logDir   string
	filePath string
	file     *os.File
	size     int64
	ring     []string
	stderr   io.Writer
}

var (
	defaultOnce sync.Once
	defaultLog  *RingLogger
)

// Init initializes the global log output to write to stderr and ~/.autobasix/logs.
func Init() *RingLogger {
	defaultOnce.Do(func() {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			homeDir = os.TempDir()
		}
		logDir := filepath.Join(homeDir, ".autobasix", "logs")
		defaultLog = NewRingLogger(logDir, os.Stderr)
		log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
		log.SetOutput(defaultLog)
	})
	return defaultLog
}

// Default returns the initialized global RingLogger (initializing if needed).
func Default() *RingLogger {
	return Init()
}

// NewRingLogger creates a rotating logger in logDir. If logDir cannot be created,
// it continues operating with stderr and the in-memory ring buffer.
func NewRingLogger(logDir string, stderr io.Writer) *RingLogger {
	rl := &RingLogger{
		logDir:   logDir,
		filePath: filepath.Join(logDir, "autobasix-print.log"),
		ring:     make([]string, 0, maxRingEntries),
		stderr:   stderr,
	}
	_ = rl.openFile()
	return rl
}

func (rl *RingLogger) openFile() error {
	if rl.logDir == "" {
		return nil
	}
	if err := os.MkdirAll(rl.logDir, 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(rl.filePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err == nil {
		rl.size = info.Size()
	}
	rl.file = f
	return nil
}

func (rl *RingLogger) rotateLocked() {
	if rl.file != nil {
		_ = rl.file.Close()
		rl.file = nil
	}
	for i := maxLogBackups - 1; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", rl.filePath, i)
		dst := fmt.Sprintf("%s.%d", rl.filePath, i+1)
		_ = os.Rename(src, dst)
	}
	_ = os.Rename(rl.filePath, rl.filePath+".1")
	rl.size = 0
	_ = rl.openFile()
}

func (rl *RingLogger) Write(p []byte) (int, error) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if rl.stderr != nil {
		_, _ = rl.stderr.Write(p)
	}

	if rl.file != nil {
		if rl.size+int64(len(p)) > maxLogBytes {
			rl.rotateLocked()
		}
		if rl.file != nil {
			n, _ := rl.file.Write(p)
			rl.size += int64(n)
		}
	}

	line := strings.TrimRight(string(p), "\r\n")
	if line != "" {
		for _, part := range strings.Split(line, "\n") {
			if len(rl.ring) >= maxRingEntries {
				copy(rl.ring, rl.ring[1:])
				rl.ring[len(rl.ring)-1] = part
			} else {
				rl.ring = append(rl.ring, part)
			}
		}
	}

	return len(p), nil
}

// Recent returns a copy of the most recent log lines.
func (rl *RingLogger) Recent(limit int) []string {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if limit <= 0 || limit > len(rl.ring) {
		limit = len(rl.ring)
	}
	start := len(rl.ring) - limit
	out := make([]string, limit)
	copy(out, rl.ring[start:])
	return out
}

// LogDir returns the directory where log files are stored.
func (rl *RingLogger) LogDir() string {
	return rl.logDir
}

// Close closes the underlying log file if open.
func (rl *RingLogger) Close() error {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if rl.file != nil {
		err := rl.file.Close()
		rl.file = nil
		return err
	}
	return nil
}
