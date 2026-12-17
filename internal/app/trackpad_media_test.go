package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Nwflower/reims-go/internal/config"
	"github.com/Nwflower/reims-go/internal/guesttools"
)

// Set REIMS_TEST_PREVIEW_PROFILE to an isolated profile with the local Intel runtime.
func TestTrackpadPreviewMedia(t *testing.T) {
	root := os.Getenv("REIMS_TEST_PREVIEW_PROFILE")
	if root == "" {
		t.Skip("requires preview assets")
	}
	cfg := &config.Config{DataRoot: root, TouchpadGestures: true}
	a := &App{cfg: cfg, needsSetup: true}
	files := a.trackpadFiles()
	if len(files) != 5 {
		t.Fatalf("got %d receiver files", len(files))
	}
	dest := filepath.Join(root, "receiver-test.img")
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatal("test output path occupied")
	}
	defer os.Remove(dest)
	if err := a.buildToolsHFSImage(dest, guesttools.VMConfig{Port: 1234, Token: strings.Repeat("a", 64), VMName: "fixture"}); err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if !bytes.Contains(image, file.Data) {
			t.Fatalf("missing %s in HFS+", file.Name)
		}
	}
	cfg.TouchpadGestures = false
	if len(a.trackpadFiles()) != 0 {
		t.Fatal("receiver still included when disabled")
	}
}
