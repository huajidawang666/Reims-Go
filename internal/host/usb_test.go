package host

import "testing"

func TestUSBIdentity(t *testing.T) {
	for _, id := range []string{`USB\ROOT_HUB30\1`, `USB\VID_05AC&PID_1234&MI_01\23`, `HID\VID_05AC&PID_1234\23`} {
		if _, ok := usbDevice(id, "", "", "", "", false); ok {
			t.Fatal(id)
		}
	}
	id := `USB\VID_05AC&PID_1234\6&123&0&2`
	d, ok := usbDevice(id, "USB", "usbccgp", "", "port", false)
	if !ok || d.Serial != "" || d.Kind != "blocked" || d.VID != "05AC" {
		t.Fatal(d)
	}
	d, ok = usbDevice(`USB\VID_1234&PID_3456\abcd`, "USB", "USBSTOR", "", "", true)
	if !ok || d.Serial != "abcd" || d.Kind != "storage" {
		t.Fatal(d)
	}
}
