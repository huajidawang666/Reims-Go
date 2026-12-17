package guesttools

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed scripts/Apply-Trackpad.command
var applyTrackpad string

// Only allow the reviewed receiver and its launch files onto privileged guest media.
var receiverHashes = map[string]string{
	"reims-touchd":             "e692d76f5dc275789e38f81bd4a353623583f4eb5815af8c209c43d84dc4c352",
	"run.sh":                   "3545664b7a13f8ce022c1c76a22e3a0e507892baeaea044760076a13ecf7219a",
	"session.sh":               "8f491445b948db66ef66302a10f172fee52dd9e787b3b9e47c16edc92d8780a8",
	"org.reims-go.touch.plist": "675224a4da9417f5ca3e733ed9d11acc8acf076e424667d0c74239ee9f71f59a",
}

func TrackpadFiles(dir string) ([]ProvisionFile, error) {
	files := []ProvisionFile{{Name: "Apply-Trackpad.command", Mode: 0o100755, Data: []byte(normalizeLF(applyTrackpad))}}
	for _, name := range []string{"reims-touchd", "run.sh", "session.sh", "org.reims-go.touch.plist"} {
		b, err := os.ReadFile(filepath.Join(dir, "trackpad", name))
		if err != nil {
			return nil, err
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(b))
		// Keep previously shipped runtimes usable without trusting arbitrary scripts.
		legacy := name == "session.sh" && digest == "afa8e9b25866244c39cd465adbf88554dbc4b80afc2bb16b7bce2b32b97bf3c6"
		if digest != receiverHashes[name] && !legacy {
			return nil, fmt.Errorf("trackpad receiver checksum mismatch: %s", name)
		}
		files = append(files, ProvisionFile{Name: name, Mode: 0o100755, Data: b})
	}
	return files, nil
}
