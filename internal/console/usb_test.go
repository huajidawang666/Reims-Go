package console

import "testing"

func TestUSBClaimSafety(t *testing.T) {
	d := USBClaim{Kind: "input", Instance: "A", Available: true, Token: "generation"}
	if d.CanAttach("input") {
		t.Fatal("unique input")
	}
	d.Spare = true
	if !d.CanAttach("input") || d.CanAttach("radio") {
		t.Fatal("class mismatch")
	}
	d.Kind = "storage"
	if d.CanAttach("storage") {
		t.Fatal("online storage")
	}
	d.Offline = true
	if !d.CanAttach("storage") {
		t.Fatal("offline storage")
	}
	d.Owner = "other"
	if d.CanAttach("storage") || usbID("A") != usbID("a") || usbID("A") == usbID("B") {
		t.Fatal("ownership")
	}
}
