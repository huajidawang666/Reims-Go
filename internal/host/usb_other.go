//go:build !windows

package host

import "errors"

func Touchpads() ([]string, error) {
	return nil, errors.New("Windows HID enumeration unavailable")
}

func USBDevices() ([]USBDevice, error) {
	return nil, errors.New("Windows USB enumeration unavailable")
}

func SpareInput(string) (bool, error) {
	return false, errors.New("Windows USB enumeration unavailable")
}

func USBStorageMounted(string) (bool, error) {
	return true, errors.New("Windows USB enumeration unavailable")
}
