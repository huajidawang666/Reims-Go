package app

import (
	"errors"
	"testing"

	"github.com/Nwflower/reims-go/internal/macos/reims"
)

func TestUSBRows(t *testing.T) {
	entries := []reims.USBEntry{
		{ID: "0781:5583", Name: "Drive", Port: "1-1", Kinds: []string{"storage"}, Usable: true, Plugged: true},
		{ID: "0bda:9210", Port: "1-2", Kinds: []string{"storage"}, Plugged: true, Held: true},
		{ID: "05ac:8103", Port: "1-3", Plugged: true},
		{ID: "046d:c52b", Port: "1-4", Kinds: []string{"keyboard", "mouse"}, Usable: true, Plugged: true},
		{ID: "8087:0029", Port: "1-5", Usable: true, Plugged: true},
		{ID: "1234:5678", Chosen: true},
		{ID: "9999:0001", Port: "1-6"},
	}
	hazards := usbHazards{"0781:5583": "", "046d:c52b": "lastInput", "0bda:9210": "mounted"}
	rows := usbRows(entries, hazards)
	want := []struct{ id, status, kind string }{
		{"1-1", "attach", "storage"},
		{"1-2", "mounted", "storage"},
		{"1-3", "unopenable", ""},
		{"1-4", "lastInput", "input"},
		// Usable to the runtime but unknown to Windows' device tree: fail closed.
		{"1-5", "blocked", ""},
		// Chosen but not plugged in: releasable by its IDs.
		{"1234:5678", "release", ""},
	}
	if len(rows) != len(want) {
		t.Fatal(rows)
	}
	for i, w := range want {
		if rows[i].ID != w.id || rows[i].Status != w.status || rows[i].Kind != w.kind {
			t.Fatalf("row %d = %+v, want %+v", i, rows[i], w)
		}
	}
	for _, row := range usbRows(entries[:1], hostUSBHazards(nil, errors.New("cfgmgr"))) {
		if row.Status != "blocked" {
			t.Fatal(row)
		}
	}
}
