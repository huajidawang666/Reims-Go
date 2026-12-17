package guesttools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrackpadMediaRejectsMissingOrChangedReceiver(t *testing.T) {
	root := t.TempDir()
	if files, err := TrackpadFiles(root); err == nil || len(files) != 0 {
		t.Fatal("accepted missing receiver")
	}
	dir := filepath.Join(root, "trackpad")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reims-touchd"), []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if files, err := TrackpadFiles(root); err == nil || !strings.Contains(err.Error(), "checksum") || len(files) != 0 {
		t.Fatalf("expected checksum failure, got %v", err)
	}
}

func TestTrackpadMediaOptIn(t *testing.T) {
	for _, file := range ToolsProvisionFiles(VMConfig{}) {
		if file.Name == "Apply-Trackpad.command" || receiverHashes[file.Name] != "" {
			t.Fatalf("unexpected privileged file: %s", file.Name)
		}
	}
	for _, file := range ToolsDiskFiles(VMConfig{}) {
		if file.Name == "Apply-Trackpad.command" || receiverHashes[file.Name] != "" {
			t.Fatalf("unexpected privileged file: %s", file.Name)
		}
	}
}
