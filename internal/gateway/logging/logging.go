// Package logging provides the process-wide structured logger.
//
// Log is a package-level *slog.Logger configured by Init; every Blade package
// writes through it. Fatal always emits its record (regardless of the
// configured level) and then exits the process.
package logging

import (
	"context"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"time"
)

// Log is the process-wide logger. Init replaces it; before that it is a
// plain text logger on stdout at info level so early misuse stays safe.
var Log = slog.New(slog.NewTextHandler(os.Stdout, nil))

// LevelFatal sits one step above slog.LevelError and renders as "FATAL".
const LevelFatal = slog.LevelError + 4

// Init builds the process logger on stdout, honouring LOG_LEVEL (default
// info; pretty mode implies debug). Unknown LOG_LEVEL values keep the default.
func Init(pretty bool) {
	level := slog.LevelInfo
	if pretty {
		level = slog.LevelDebug
	}
	if envLevel := os.Getenv("LOG_LEVEL"); envLevel != "" {
		if parsed, ok := parseLevel(strings.ToLower(envLevel)); ok {
			level = parsed
		}
	}
	Log = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level:     level,
		AddSource: true,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if len(groups) == 0 && a.Key == slog.LevelKey {
				if lvl, ok := a.Value.Any().(slog.Level); ok && lvl == LevelFatal {
					a.Value = slog.StringValue("FATAL")
				}
			}
			return a
		},
	}))
}

func parseLevel(name string) (slog.Level, bool) {
	switch name {
	case "trace", "debug":
		return slog.LevelDebug, true
	case "info":
		return slog.LevelInfo, true
	case "warn":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	case "fatal", "panic", "disabled":
		return LevelFatal, true
	}
	return slog.LevelInfo, false
}

// Fatal logs one record at LevelFatal and exits the process. The record is
// attributed to the caller of Fatal and emitted even when the configured
// level would suppress it.
func Fatal(msg string, args ...any) {
	var pcs [1]uintptr
	runtime.Callers(2, pcs[:])
	r := slog.NewRecord(time.Now(), LevelFatal, msg, pcs[0])
	r.Add(args...)
	_ = Log.Handler().Handle(context.Background(), r)
	os.Exit(1)
}
