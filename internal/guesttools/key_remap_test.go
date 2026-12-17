package guesttools

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeKeyRemap(t *testing.T) {
	got, err := NormalizeKeyRemap([]string{"caps_ctrl", "alt_cmd", "caps_ctrl"})
	if err != nil || strings.Join(got, ",") != "alt_cmd,caps_ctrl" {
		t.Fatal(got, err)
	}
	if _, err := NormalizeKeyRemap([]string{"alt_cmd", "ctrl_cmd"}); err == nil {
		t.Fatal("alt_cmd and ctrl_cmd remap the same keys")
	}
	if _, err := NormalizeKeyRemap([]string{"nope"}); err == nil {
		t.Fatal("unknown preset accepted")
	}
	if keyRemapPairs([]string{"caps_ctrl"}) != "30064771129:30064771296" || keyRemapPairs(nil) != "" {
		t.Fatal(keyRemapPairs([]string{"caps_ctrl"}))
	}
}

func TestKeyRemapConfig(t *testing.T) {
	srv := NewTransportServer(nil)
	srv.RegisterVM(VMConfig{VMName: "mac", Token: "token", KeyRemap: []string{"caps_ctrl"}})
	config := func() string {
		req := httptest.NewRequest("GET", "/v1/config", nil)
		req.Header.Set("Authorization", "Bearer token")
		w := httptest.NewRecorder()
		srv.handleConfig(w, req)
		return w.Body.String()
	}
	if !strings.Contains(config(), `"key_remap":"30064771129:30064771296"`) {
		t.Fatal(config())
	}
	srv.SetKeyRemap("mac", "token", nil)
	if !strings.Contains(config(), `"key_remap":""`) {
		t.Fatal(config())
	}
}

// keyRemapFixture fakes hidutil: --get prints the state as hidutil does,
// --set logs the request and stores it. The user's own F13→Esc mapping is
// there from the start.
const keyRemapFixture = `set -eu
PATH="/usr/bin:/bin:$PATH"
hidutil() {
    case "$2" in
        --get) cat state ;;
        --set)
            printf '%s\n' "$3" >> set.log
            printf '%s\n' "$3" | sed 's/{"UserKeyMapping":\[/(/; s/\]}$/)/; s/"HIDKeyboardModifierMappingSrc":/HIDKeyboardModifierMappingSrc = /g; s/,"HIDKeyboardModifierMappingDst":/; HIDKeyboardModifierMappingDst = /g' > state
            ;;
        *) return 1 ;;
    esac
}
printf '%s\n' '({' 'HIDKeyboardModifierMappingSrc = 0x700000068;' 'HIDKeyboardModifierMappingDst = 0x700000029;' '})' > state
`

const keyRemapExercise = `
sync_key_remap '{"vm":"mac"}'
[ ! -f set.log ]
sync_key_remap '{"key_remap":"30064771129:30064771296"}'
sync_key_remap '{"key_remap":"30064771129:30064771296"}'
sync_key_remap '{"key_remap":""}'
sync_key_remap '{"key_remap":""}'
sync_key_remap '{"key_remap":"30064771129:30064771296"}'
clear_key_remap
`

func TestGuestAgentKeyRemapScript(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		sh = "C:/Program Files/Git/bin/sh.exe"
		if _, err := os.Stat(sh); err != nil {
			t.Skip("POSIX sh is unavailable")
		}
	}
	lockShellFixture(t)
	agent := string(GuestAgentScript())
	start := strings.Index(agent, `key_remap_owned=""`)
	end := strings.Index(agent, "cleanup() {")
	if start < 0 || end <= start || !strings.Contains(agent[end:], "clear_key_remap") ||
		!strings.Contains(agent, `sync_key_remap "$cfg_json"`) {
		t.Fatal("agent lacks key remap sync or exit cleanup")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "remap.sh")
	body := keyRemapFixture + strings.ReplaceAll(agent[start:end], "/usr/bin/hidutil", "hidutil") + keyRemapExercise
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, script)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("shell fixture: %v\n%s", err, out)
	}
	data, err := os.ReadFile(filepath.Join(dir, "set.log"))
	if err != nil {
		t.Fatal(err)
	}
	user := map[uint64]uint64{0x700000068: 0x700000029}
	withCaps := map[uint64]uint64{0x700000068: 0x700000029, 0x700000039: 0x7000000E0}
	// Apply, take back, apply again, take back on exit: unchanged requests
	// write nothing, and the user's mapping survives each write.
	want := []map[uint64]uint64{withCaps, user, withCaps, user}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != len(want) {
		t.Fatalf("hidutil writes:\n%s", data)
	}
	for i, line := range lines {
		var result struct {
			Mappings []struct {
				Src uint64 `json:"HIDKeyboardModifierMappingSrc"`
				Dst uint64 `json:"HIDKeyboardModifierMappingDst"`
			} `json:"UserKeyMapping"`
		}
		if err := json.Unmarshal([]byte(line), &result); err != nil {
			t.Fatal(err)
		}
		got := map[uint64]uint64{}
		for _, m := range result.Mappings {
			got[m.Src] = m.Dst
		}
		if len(got) != len(want[i]) {
			t.Fatalf("write %d = %v, want %v", i, got, want[i])
		}
		for src, dst := range want[i] {
			if got[src] != dst {
				t.Fatalf("write %d = %v, want %v", i, got, want[i])
			}
		}
	}
}
