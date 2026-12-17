package host

import "strings"

func touchpadKind(id, name string, compatible []string) string {
	id = strings.ToUpper(id)
	name = strings.ToUpper(name)
	apple := strings.Contains(id, "VID_05AC") || strings.Contains(id, "VID&0001004C") ||
		strings.Contains(name, "APPLE") || strings.Contains(name, "MAGIC TRACKPAD")
	for _, usage := range compatible {
		if strings.EqualFold(usage, "HID_DEVICE_UP:000D_U:0005") {
			if apple {
				return "Apple PTP"
			}
			return "PTP"
		}
	}
	if apple && (strings.Contains(name, "TRACKPAD") || strings.Contains(name, "TOUCHPAD")) {
		return "Apple HID"
	}
	return ""
}
