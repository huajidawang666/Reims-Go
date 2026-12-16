package host

import (
	"regexp"
	"strings"
)

type USBDevice struct {
	ID, VID, PID, Serial, Port, Class, Name, Kind string
}

var usbInstance = regexp.MustCompile(`(?i)^USB\\VID_([0-9a-f]{4})&PID_([0-9a-f]{4})\\([^\\]+)$`)

func usbDevice(id, class, service, name, port string, unique bool) (USBDevice, bool) {
	match := usbInstance.FindStringSubmatch(id)
	if match == nil {
		return USBDevice{}, false
	}
	d := USBDevice{ID: id, VID: match[1], PID: match[2], Port: port, Class: class, Name: name, Kind: "blocked"}
	if unique {
		d.Serial = match[3]
	}
	switch strings.ToLower(service) {
	case "usbccgp", "usbhub", "usbhub3":
		return d, true
	case "usbstor", "uaspstor":
		d.Kind = "storage"
	case "hidusb":
		d.Kind = "input"
	default:
		switch strings.ToLower(class) {
		case "net", "bluetooth":
			d.Kind = "radio"
		}
	}
	return d, true
}
