package instrumentation

import (
	"io"
	"log/slog"
	"os"
)

// LoggerConfig configures the logger created by NewLogger. A nil Writer
// defaults to stdout.
type LoggerConfig struct {
	Level  LogLevel
	Format LogFormat
	Writer io.Writer
}

// LogLevel is the minimum level of log records to emit.
type LogLevel int

const (
	LogLevelInfo LogLevel = iota
	LogLevelDebug
	LogLevelWarning
	LogLevelError
)

// ParseLogLevel parses a log level name. Unknown values fall back to
// LogLevelInfo.
func ParseLogLevel(s string) LogLevel {
	switch s {
	case "debug":
		return LogLevelDebug
	case "warning":
		return LogLevelWarning
	case "error":
		return LogLevelError
	default:
		return LogLevelInfo
	}
}

// LogFormat is the output format of log records.
type LogFormat int

const (
	LogFormatJSON LogFormat = iota
	LogFormatPlain
)

// ParseLogFormat parses a log format name. Unknown values fall back to
// LogFormatJSON.
func ParseLogFormat(s string) LogFormat {
	switch s {
	case "plain":
		return LogFormatPlain
	default:
		return LogFormatJSON
	}
}

// LoggerConfigFromEnv creates a logger config from the LOG_LEVEL, LOG_FORMAT
// and LOG_WRITER environment variables. Unset or unknown values fall back to
// the defaults of ParseLogLevel, ParseLogFormat and ParseWriter.
func LoggerConfigFromEnv() LoggerConfig {
	return LoggerConfig{
		Level:  ParseLogLevel(os.Getenv("LOG_LEVEL")),
		Format: ParseLogFormat(os.Getenv("LOG_FORMAT")),
		Writer: ParseWriter(os.Getenv("LOG_WRITER")),
	}
}

// NewLogger creates a logger from the given config. A nil config falls back to
// the zero value (info level, JSON format) and a nil writer to stdout.
//
// Records logged with a context, e.g. via slog.InfoContext, include the
// trace_id and span_id of the span in the context, if any, and the attrs
// stored with ContextWithAttrs.
func NewLogger(cfg *LoggerConfig) *slog.Logger {
	if cfg == nil {
		cfg = &LoggerConfig{}
	}

	w := cfg.Writer
	if w == nil {
		w = os.Stdout
	}

	var level slog.Level
	switch cfg.Level {
	case LogLevelDebug:
		level = slog.LevelDebug
	case LogLevelWarning:
		level = slog.LevelWarn
	case LogLevelError:
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{
		Level: level,
	}

	var handler slog.Handler
	switch cfg.Format {
	case LogFormatPlain:
		handler = slog.NewTextHandler(w, opts)
	default:
		handler = slog.NewJSONHandler(w, opts)
	}

	return slog.New(contextHandler{handler})
}
