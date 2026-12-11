package instrumentation

import (
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseWriter(t *testing.T) {
	tests := []struct {
		in   string
		want io.Writer
	}{
		{in: "stderr", want: os.Stderr},
		{in: "stdout", want: os.Stdout},
		{in: "", want: os.Stdout},
		{in: "file.log", want: os.Stdout},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			assert.Same(t, tt.want, ParseWriter(tt.in))
		})
	}
}
