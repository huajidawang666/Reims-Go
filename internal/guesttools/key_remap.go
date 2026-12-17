package guesttools

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Key remaps run inside the guest through hidutil's UserKeyMapping, so the
// host installs no keyboard hook for them and host remappers such as
// PowerToys keep working. Windows keys reach macOS by position: Win is ⌘,
// Alt is ⌥. Each preset rewrites HID keyboard usages (page 7).
const hidKeyboardPage = 0x700000000

const (
	hidCapsLock = 0x39
	hidLCtrl    = 0xE0
	hidLAlt     = 0xE2
	hidLGUI     = 0xE3
	hidRCtrl    = 0xE4
	hidRAlt     = 0xE6
	hidRGUI     = 0xE7
)

// keyRemapPresets maps preset ids to src→dst usage pairs.
var keyRemapPresets = map[string][][2]uint64{
	// The key beside the space bar (Alt) acts as ⌘, as on a Mac keyboard.
	"alt_cmd": {{hidLAlt, hidLGUI}, {hidLGUI, hidLAlt}, {hidRAlt, hidRGUI}, {hidRGUI, hidRAlt}},
	// Ctrl acts as ⌘ (Ctrl+C copies, as on Windows) and Win as Control.
	"ctrl_cmd": {{hidLCtrl, hidLGUI}, {hidLGUI, hidLCtrl}, {hidRCtrl, hidRGUI}, {hidRGUI, hidRCtrl}},
	// Caps Lock acts as Control.
	"caps_ctrl": {{hidCapsLock, hidLCtrl}},
}

// keyRemapExclusive lists presets that remap the same keys.
var keyRemapExclusive = [][2]string{{"alt_cmd", "ctrl_cmd"}}

// NormalizeKeyRemap validates presets and returns them sorted and unique.
func NormalizeKeyRemap(presets []string) ([]string, error) {
	out := make([]string, 0, len(presets))
	for _, p := range presets {
		p = strings.TrimSpace(p)
		if _, ok := keyRemapPresets[p]; !ok {
			return nil, fmt.Errorf("unknown key remap preset %q", p)
		}
		out = append(out, p)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	for _, pair := range keyRemapExclusive {
		if slices.Contains(out, pair[0]) && slices.Contains(out, pair[1]) {
			return nil, fmt.Errorf("key remap presets %s and %s cannot be combined", pair[0], pair[1])
		}
	}
	return out, nil
}

// keyRemapPairs encodes presets for the agent as "src:dst,..." in decimal
// HID usages. Invalid input encodes as no remap.
func keyRemapPairs(presets []string) string {
	presets, err := NormalizeKeyRemap(presets)
	if err != nil {
		return ""
	}
	var parts []string
	for _, p := range presets {
		for _, m := range keyRemapPresets[p] {
			parts = append(parts, strconv.FormatUint(hidKeyboardPage|m[0], 10)+":"+strconv.FormatUint(hidKeyboardPage|m[1], 10))
		}
	}
	return strings.Join(parts, ",")
}

// SetKeyRemap updates the remap served on the guest's next config poll.
func (s *Server) SetKeyRemap(vmKey, token string, presets []string) {
	pairs := keyRemapPairs(presets)
	s.mu.Lock()
	defer s.mu.Unlock()
	if vm := s.vms[normalizeVMRegistryKey(vmKey)]; vm != nil && vm.token == token {
		vm.keyRemap = pairs
	}
}
