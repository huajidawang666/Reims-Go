//go:build windows

package ptp

import (
	"testing"
	"time"
	"unsafe"
)

// TestReaderReceivesRawInput checks the window, registration and WM_INPUT
// path with an injected mouse move, as no test can touch the touchpad.
func TestReaderReceivesRawInput(t *testing.T) {
	saved := registrations
	registrations = append([][2]uint16{{0x01, 0x02}}, saved...)
	t.Cleanup(func() { registrations = saved })
	r, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	type mouseInput struct {
		Type      uint32
		_         uint32
		Dx, Dy    int32
		MouseData uint32
		Flags     uint32
		Time      uint32
		_         uint32
		Extra     uintptr
	}
	sendInput := user32.NewProc("SendInput")
	for _, dx := range []int32{1, -1} {
		in := mouseInput{Dx: dx, Flags: 0x0001} // INPUT_MOUSE, MOUSEEVENTF_MOVE
		if n, _, err := sendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in)); n != 1 {
			t.Skipf("SendInput unavailable (no interactive desktop?): %v", err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if m, _, _ := r.Stats(); m > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no WM_INPUT reached the reader")
}
