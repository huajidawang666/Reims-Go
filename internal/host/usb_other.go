//go:build !windows

package host

import "errors"

func USBDevices() ([]USBDevice, error) {
	return nil, errors.New("Windows USB enumeration unavailable")
}
