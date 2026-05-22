// Package logging exposes a small shared logger writing to stderr.
// Plugins use plain log/print on stderr; the framework uses this.
package logging

import (
	"fmt"
	"os"
	"strings"
	"sync"
)

type Level int

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

type Logger struct {
	mu    sync.Mutex
	level Level
}

var (
	once   sync.Once
	logger *Logger
)

// Get returns the framework's logger. Level is taken from PBES_LOG_LEVEL
// (DEBUG/INFO/WARN/ERROR), defaulting to WARN.
func Get() *Logger {
	once.Do(func() {
		logger = &Logger{level: levelFromEnv(os.Getenv("PBES_LOG_LEVEL"))}
	})
	return logger
}

func levelFromEnv(raw string) Level {
	switch strings.ToUpper(raw) {
	case "DEBUG":
		return LevelDebug
	case "INFO":
		return LevelInfo
	case "ERROR":
		return LevelError
	default:
		return LevelWarn
	}
}

func (l *Logger) Enabled(level Level) bool {
	return level >= l.level
}

func (l *Logger) Debug(msg string, keyvals ...any) { l.write(LevelDebug, "DEBUG", msg, keyvals...) }

func (l *Logger) Info(msg string, keyvals ...any) { l.write(LevelInfo, "INFO", msg, keyvals...) }

func (l *Logger) Warn(msg string, keyvals ...any) { l.write(LevelWarn, "WARN", msg, keyvals...) }

func (l *Logger) Error(msg string, keyvals ...any) { l.write(LevelError, "ERROR", msg, keyvals...) }

func (l *Logger) write(level Level, label, msg string, keyvals ...any) {
	if !l.Enabled(level) {
		return
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	fmt.Fprintf(os.Stderr, "level=%s msg=%q component=pbes", label, msg)
	for i := 0; i < len(keyvals); i += 2 {
		key := fmt.Sprint(keyvals[i])
		value := "<missing>"
		if i+1 < len(keyvals) {
			value = fmt.Sprint(keyvals[i+1])
		}
		fmt.Fprintf(os.Stderr, " %s=%q", key, value)
	}
	fmt.Fprintln(os.Stderr)
}
