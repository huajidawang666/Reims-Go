package host

import "testing"

func TestTouchpadKinds(t *testing.T) {
	const apple = `HID\VID_05AC&PID_1234`
	usage := []string{"HID_DEVICE_UP:000D_U:0005"}
	if touchpadKind(apple, "Mouse", nil) != "" ||
		touchpadKind(apple, "Apple Internal Trackpad", nil) != "Apple HID" ||
		touchpadKind(apple, "", usage) != "Apple PTP" ||
		touchpadKind("HID", "", usage) != "PTP" {
		t.Fatal("incorrect touchpad classification")
	}
}
