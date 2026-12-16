package host

import (
	"regexp"
	"strings"
)

type USBDevice struct {
	ID, VID, PID, Serial, Port, Class, Name, Kind string
}

var usbInstance = regexp.MustCompile(`(?i)^USB\\VID_([0-9a-f]{4})&PID_([0-9a-f]{4})\\([^\\]+)$`)

// usbInterface is one child function of a composite USB device.
type usbInterface struct{ Class, Service string }

// usbKind classifies one function by its bound driver, then its setup class.
func usbKind(class, service string) string {
	switch strings.ToLower(service) {
	case "usbstor", "uaspstor":
		return "storage"
	case "hidusb":
		return "input"
	case "bthusb":
		return "radio"
	}
	switch strings.ToLower(class) {
	case "net", "bluetooth":
		return "radio"
	}
	return "blocked"
}

// compositeKind accepts a composite device only when every function has the
// same passable kind, e.g. a keyboard exposing keys and media keys as two HID
// interfaces. A webcam (video + audio) or a keyboard with a card reader
// (input + storage) stays blocked.
func compositeKind(ifaces []usbInterface) string {
	kind := ""
	for _, iface := range ifaces {
		k := usbKind(iface.Class, iface.Service)
		if k == "blocked" || (kind != "" && k != kind) {
			return "blocked"
		}
		kind = k
	}
	if kind == "" {
		return "blocked"
	}
	return kind
}

func usbDevice(id, class, service, name, port string, unique bool, ifaces []usbInterface) (USBDevice, bool) {
	match := usbInstance.FindStringSubmatch(id)
	if match == nil {
		return USBDevice{}, false
	}
	d := USBDevice{ID: id, VID: match[1], PID: match[2], Port: port, Class: class, Name: name, Kind: "blocked"}
	if unique {
		d.Serial = match[3]
	}
	switch strings.ToLower(service) {
	case "usbhub", "usbhub3":
	case "usbccgp":
		d.Kind = compositeKind(ifaces)
	default:
		d.Kind = usbKind(class, service)
	}
	return d, true
}
