package host

import "slices"

// Touchpads reports collection types, never attributes a synthesized wheel
// event to a particular device. Boot Camp may expose only vendor HID.
func Touchpads() ([]string, error) {
	var kinds []string
	for _, bus := range []string{"HID", "USB"} {
		ids, err := presentDeviceIDs(bus)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			node, ok := locateUSBNode(id)
			if !ok {
				continue
			}
			kind := touchpadKind(id, node.text(13)+" "+node.text(1), append(node.strings(2), node.strings(3)...))
			if kind != "" && !slices.Contains(kinds, kind) {
				kinds = append(kinds, kind)
			}
		}
	}
	return kinds, nil
}
