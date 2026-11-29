package instrumentation

import (
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseWriter(t *testing.T) {
	tests := []struct {
		name       string
		s          string
		wantWriter io.Writer
	}{
		{name: "stdout", s: "stdout", wantWriter: os.Stdout},
		{name: "stderr", s: "stderr", wantWriter: os.Stderr},
		{name: "empty defaults to stdout", s: "", wantWriter: os.Stdout},
		{name: "unknown defaults to stdout", s: "file", wantWriter: os.Stdout},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// arrange
			// act
			w := ParseWriter(tt.s)

			// assert
			assert.Same(t, tt.wantWriter, w)
		})
	}
}
