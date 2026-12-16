package reims

import (
	"slices"
	"testing"
)

func TestBuildUSBArgs(t *testing.T) {
	got := BuildUSBArgs("vm", []string{"1-2"}, []string{"05ac:8103"})
	want := []string{"usb", "vm", "--json", "--add", "1-2", "--remove", "05ac:8103"}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestParseUSBState(t *testing.T) {
	s, err := ParseUSBState([]byte(`{
  "devices": [
    {"id": "0bda:9210", "name": "Ugreen", "plugged": true, "notes": ["storage"],
     "chosen": false, "port": "2-1", "kinds": ["storage"], "usable": false, "held": true},
    {"id": "046d:c52b", "name": "USB device", "plugged": false, "notes": ["not plugged in"], "chosen": true}
  ],
  "said": ["vm: Receiver is the guest's from its next start"]
}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Devices) != 2 || !s.Devices[0].Held || s.Devices[0].Selector() != "2-1" ||
		s.Devices[1].Selector() != "046d:c52b" || len(s.Said) != 1 || s.Unlisted != "" {
		t.Fatalf("%+v", s)
	}
	if _, err := ParseUSBState([]byte("Give vm one with: reims-ctl usb vm --add NUMBER")); err == nil {
		t.Fatal("text output must not parse")
	}
}
