package instrumentation

import (
	"io"
	"os"
)

// ParseWriter parses the name of an output stream for the Writer field of
// LoggerConfig, TracerConfig and MeterConfig. Unknown values fall back to
// stdout.
func ParseWriter(s string) io.Writer {
	switch s {
	case "stderr":
		return os.Stderr
	default:
		return os.Stdout
	}
}
