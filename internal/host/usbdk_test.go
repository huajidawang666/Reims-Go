package host

import (
	"errors"
	"testing"
)

func TestUsbDkExit(t *testing.T) {
	for code, want := range map[uint32]error{0: nil, 1602: ErrElevationDeclined, 1618: ErrUsbDkBusy, 3010: ErrUsbDkRebootRequired, 1641: ErrUsbDkRebootRequired} {
		if got := usbDkExit(code); !errors.Is(got, want) {
			t.Fatalf("%d: %v", code, got)
		}
	}
	if usbDkExit(1603) == nil {
		t.Fatal("1603 must fail")
	}
}
