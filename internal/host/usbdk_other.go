//go:build !windows

package host

import (
	"context"
	"errors"
)

var errUsbDkWindowsOnly = errors.New("UsbDk is Windows-only")

// UsbDkStatus reports nothing installed off Windows.
func UsbDkStatus() UsbDkState { return UsbDkState{} }

// InstallUsbDk is Windows-only.
func InstallUsbDk(context.Context, string) error { return errUsbDkWindowsOnly }

// UninstallUsbDk is Windows-only.
func UninstallUsbDk(context.Context, string) error { return errUsbDkWindowsOnly }
