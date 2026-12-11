package instrumentation

import (
	"io"
	"os"
)

// ParseWriter parses the log destination as used by LOG_WRITER. "stderr"
// selects [os.Stderr]; anything else selects [os.Stdout].
func ParseWriter(s string) io.Writer {
	switch s {
	case "stderr":
		return os.Stderr
	default:
		return os.Stdout
	}
}
