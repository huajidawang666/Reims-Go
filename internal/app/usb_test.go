package app

import (
	"testing"

	"github.com/Nwflower/reims-go/internal/console"
	"github.com/Nwflower/reims-go/internal/host"
)

func TestUSBRows(t *testing.T) {
	devices := []host.USBDevice{{ID: "A", Kind: "radio"}}
	claims := []console.USBClaim{
		{Instance: "a", Kind: "radio", Token: "1", Available: true},
		{Instance: "B", Owner: "self", Token: "2"},
		{Instance: "C", Owner: "other"},
	}
	rows := usbRows(devices, claims, true)
	if len(rows) != 2 || rows[0]["status"] != "attach" || rows[1]["status"] != "release" {
		t.Fatal(rows)
	}
	rows = usbRows(devices, claims, false)
	if len(rows) != 1 || rows[0]["status"] != "unsupported" || rows[0]["token"] != "" {
		t.Fatal(rows)
	}
}
