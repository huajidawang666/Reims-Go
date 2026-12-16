package host

import "testing"

func TestUSBIdentity(t *testing.T) {
	for _, id := range []string{`USB\ROOT_HUB30\1`, `USB\VID_05AC&PID_1234&MI_01\23`, `HID\VID_05AC&PID_1234\23`} {
		if _, ok := usbDevice(id, "", "", "", "", false, nil); ok {
			t.Fatal(id)
		}
	}
	id := `USB\VID_05AC&PID_1234\6&123&0&2`
	d, ok := usbDevice(id, "USB", "usbccgp", "", "port", false, nil)
	if !ok || d.Serial != "" || d.Kind != "blocked" || d.VID != "05AC" {
		t.Fatal(d)
	}
	d, ok = usbDevice(`USB\VID_1234&PID_3456\abcd`, "USB", "USBSTOR", "", "", true, nil)
	if !ok || d.Serial != "abcd" || d.Kind != "storage" {
		t.Fatal(d)
	}
	d, _ = usbDevice(`USB\VID_05E3&PID_0610\5&1`, "USB", "USBHUB3", "", "", false,
		[]usbInterface{{Class: "HIDClass", Service: "HidUsb"}})
	if d.Kind != "blocked" {
		t.Fatal("hub must stay blocked", d)
	}
	d, _ = usbDevice(`USB\VID_8087&PID_0026\5&2`, "Bluetooth", "BTHUSB", "", "", false, nil)
	if d.Kind != "radio" {
		t.Fatal(d)
	}
}

func TestUSBCompositeKind(t *testing.T) {
	hid := usbInterface{Class: "HIDClass", Service: "HidUsb"}
	for _, tc := range []struct {
		ifaces []usbInterface
		want   string
	}{
		{nil, "blocked"},
		// Keyboard with a separate consumer-control interface.
		{[]usbInterface{hid, hid}, "input"},
		// Webcam: video + audio.
		{[]usbInterface{{Class: "Camera", Service: "usbvideo"}, {Class: "MEDIA", Service: "usbaudio"}}, "blocked"},
		// Keyboard with a card reader must not pass as either kind.
		{[]usbInterface{hid, {Class: "USB", Service: "USBSTOR"}}, "blocked"},
		{[]usbInterface{{Class: "Bluetooth", Service: "BTHUSB"}, {Class: "Bluetooth"}}, "radio"},
	} {
		d, _ := usbDevice(`USB\VID_1234&PID_5678\7&1`, "USB", "usbccgp", "", "", false, tc.ifaces)
		if d.Kind != tc.want {
			t.Errorf("%v: kind %q, want %q", tc.ifaces, d.Kind, tc.want)
		}
	}
}
