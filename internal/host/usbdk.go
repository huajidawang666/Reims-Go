package host

import (
	"errors"
	"fmt"
)

// UsbDk is the system-wide USB filter driver QEMU's libusb prefers on
// Windows; without it QEMU only opens devices bound to WinUSB. The client
// installs it only when the user asks, from its official release.
const (
	UsbDkInstallerURL    = "https://github.com/daynix/UsbDk/releases/download/v1.00-22/UsbDk_1.0.22_x64.msi"
	UsbDkInstallerSHA256 = "91f6f695e1e13c656024e6d3b55620bf08d8835ef05ee0496935ba6bb62466a5"
	UsbDkInstallerFile   = "UsbDk_1.0.22_x64.msi"
)

// UsbDkState is what the host says about UsbDk. Installed means its service
// is registered; Running that the driver is loaded. HVCI reports Memory
// Integrity, which may refuse to load the 2021-signed driver (待验证).
type UsbDkState struct {
	Installed bool `json:"installed"`
	Running   bool `json:"running"`
	HVCI      bool `json:"hvci"`
}

var (
	ErrUsbDkRebootRequired = errors.New("UsbDk needs a Windows restart to finish")
	ErrUsbDkBusy           = errors.New("another Windows installation is in progress")
	ErrUsbDkNotLoaded      = errors.New("UsbDk was installed but its driver is not running")
)

// usbDkExit maps an msiexec exit code to the error the user sees.
func usbDkExit(code uint32) error {
	switch code {
	case 0:
		return nil
	case 1602:
		return ErrElevationDeclined
	case 1618:
		return ErrUsbDkBusy
	case 1641, 3010:
		return ErrUsbDkRebootRequired
	default:
		return fmt.Errorf("msiexec failed with exit code %d", code)
	}
}
