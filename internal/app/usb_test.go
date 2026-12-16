package app

import (
	"testing"

	"github.com/Nwflower/reims-go/internal/console"
	"github.com/Nwflower/reims-go/internal/host"
)

func TestUSBRows(t *testing.T) {
	devices := []host.USBDevice{{ID: "A", Kind: "radio"}, {ID: "D", Kind: "storage"}}
	claims := []console.USBClaim{
		{Instance: "a", Kind: "radio", Token: "1", Available: true},
		{Instance: "B", Owner: "self", Token: "2"},
		{Instance: "C", Owner: "other"},
		// Storage still mounted on the host must not be offered.
		{Instance: "D", Kind: "storage", Token: "3", Available: true},
	}
	rows := usbRows(devices, claims, true)
	if len(rows) != 3 || rows[0].Status != "attach" || rows[1].Status != "blocked" || rows[2].Status != "release" {
		t.Fatal(rows)
	}
	rows = usbRows(devices, claims, false)
	if len(rows) != 2 || rows[0].Status != "unsupported" || rows[0].Token != "" {
		t.Fatal(rows)
	}
}
