package main

import (
	"bytes"
	"testing"
)

func TestRun(t *testing.T) {
	const usage = "uso: securevault version\n"
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"version", []string{"version"}, 0, "securevault dev\n", ""},
		{"sin argumentos", nil, 2, "", usage},
		{"comando desconocido", []string{"otro"}, 2, "", usage},
		{"argumentos de más", []string{"version", "extra"}, 2, "", usage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.wantCode {
				t.Errorf("código = %d, se esperaba %d", code, tt.wantCode)
			}
			if got := stdout.String(); got != tt.wantStdout {
				t.Errorf("stdout = %q, se esperaba %q", got, tt.wantStdout)
			}
			if got := stderr.String(); got != tt.wantStderr {
				t.Errorf("stderr = %q, se esperaba %q", got, tt.wantStderr)
			}
		})
	}
}
