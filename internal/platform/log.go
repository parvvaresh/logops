package platform

import (
	"io"
	"log/slog"
	"strings"
)

func Logger(out io.Writer, service, level string) *slog.Logger {
	minimum := slog.LevelInfo
	switch strings.ToUpper(level) {
	case "DEBUG":
		minimum = slog.LevelDebug
	case "WARN":
		minimum = slog.LevelWarn
	case "ERROR":
		minimum = slog.LevelError
	}
	return slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{
		Level: minimum,
	})).With("service", service)
}
