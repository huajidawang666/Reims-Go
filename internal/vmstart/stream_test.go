package vmstart

import "testing"

func TestStreamHelp(t *testing.T) {
	if !hasStreamBackend([]byte("Available backends:\r\nuser\r\nstream\r\n")) ||
		hasStreamBackend([]byte("user stream-test upstream")) || hasStreamBackend(nil) {
		t.Fatal("stream backend must be an exact token")
	}
}
