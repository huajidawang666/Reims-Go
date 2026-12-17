package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTouchpadGesturesOptIn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for _, raw := range []string{"", `{"auto_pin_pcores":false}`, `{"touchpad_gestures":true}`, `{"touchpad_gestures":false}`} {
		if raw != "" {
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
		}
		cfg, err := Load(path)
		if err != nil || cfg.TouchpadGestures != (raw == `{"touchpad_gestures":true}`) {
			t.Fatal(raw, err)
		}
	}
}
