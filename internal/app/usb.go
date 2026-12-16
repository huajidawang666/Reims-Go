package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Nwflower/reims-go/internal/console"
	"github.com/Nwflower/reims-go/internal/driver"
	"github.com/Nwflower/reims-go/internal/host"
)

// USBDeviceRow is one host USB device as seen from a running VM.
// Status is attach, release, busy, blocked, unsupported, lastInput (it holds
// the host's only keyboard or pointer) or mounted (a Windows volume is open).
type USBDeviceRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Model  string `json:"model"`
	Class  string `json:"class"`
	Serial string `json:"serial"`
	Port   string `json:"port"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Token  string `json:"token"`
}

// USBDeviceList is the USB panel snapshot. Supported reports whether the
// VM's runtime answered the usb-host-win32-v1 probe; Touchpads lists the host
// touchpad families detected (display only, never used for attribution).
type USBDeviceList struct {
	Supported bool           `json:"supported"`
	Devices   []USBDeviceRow `json:"devices"`
	Touchpads []string       `json:"touchpads"`
}

var errUSBUnavailable = errors.New("USB passthrough is unavailable for this VM")

// usbTarget resolves the running QMP-backed VM a USB request applies to.
func (a *App) usbTarget(driverID, name string) (*console.Manager, string, bool) {
	vm, ok := a.polledVMForDriver(driverID, name)
	manager, managed := a.computerUseInternalService().(*console.Manager)
	ready := ok && managed && vm.RunningPID() > 0 && vm.Dir != "" &&
		driverID != "" && vm.DriverID == driverID && !driver.IsHosted(vm.Capabilities) &&
		driver.HasCapability(vm.Capabilities, driver.CapQMP)
	if !ready {
		return nil, "", false
	}
	return manager, vm.Dir, true
}

// ListUSBDevices enumerates host USB devices and, when the runtime supports
// passthrough, merges in its claim state. Touchpad detection failure is not
// fatal to the USB list.
func (a *App) ListUSBDevices(driverID, name string) (USBDeviceList, error) {
	devices, err := host.USBDevices()
	if err != nil {
		return USBDeviceList{}, err
	}
	var claims []console.USBClaim
	manager, dir, ready := a.usbTarget(driverID, name)
	if ready {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		claims, err = manager.USB(ctx, dir, "list", "", "", "")
		cancel()
		ready = err == nil
	}
	rows := usbRows(devices, claims, ready)
	for i := range rows {
		if rows[i].Status == "attach" {
			if reason := hostUSBHazard(rows[i].ID, rows[i].Kind); reason != "" {
				rows[i].Status = reason
			}
		}
	}
	pads, _ := host.Touchpads()
	return USBDeviceList{Supported: ready, Devices: rows, Touchpads: pads}, nil
}

// hostUSBHazard runs the host-side checks that do not depend on the runtime.
// Errors fail closed.
func hostUSBHazard(instance, kind string) string {
	switch kind {
	case "input", "radio":
		// A Bluetooth adapter carries every Bluetooth keyboard and mouse
		// paired to the host; they sit below it in the device tree.
		if spare, err := host.SpareInput(instance); err != nil || !spare {
			return "lastInput"
		}
	case "storage":
		if mounted, err := host.USBStorageMounted(instance); err != nil || mounted {
			return "mounted"
		}
	}
	return ""
}

// AttachUSBDevice hands a host device to the VM. The token is the runtime's
// claim generation from the last list; a stale token is refused.
func (a *App) AttachUSBDevice(driverID, name, instance, token string) error {
	return a.usbAction(driverID, name, "attach", instance, token)
}

// ReleaseUSBDevice returns a passed-through device to the host.
func (a *App) ReleaseUSBDevice(driverID, name, instance, token string) error {
	return a.usbAction(driverID, name, "release", instance, token)
}

func (a *App) usbAction(driverID, name, action, instance, token string) error {
	manager, dir, ready := a.usbTarget(driverID, name)
	if !ready || instance == "" || token == "" {
		return errUSBUnavailable
	}
	kind := ""
	if action == "attach" {
		devices, err := host.USBDevices()
		if err != nil {
			return err
		}
		for _, d := range devices {
			if strings.EqualFold(d.ID, instance) {
				kind = d.Kind
			}
		}
		if kind == "" {
			return errUSBUnavailable
		}
		// Re-check right before the claim: state may have changed since the list.
		switch hostUSBHazard(instance, kind) {
		case "lastInput":
			return errors.New("passing this device through would leave the host without a keyboard or pointer")
		case "mounted":
			return errors.New("eject this drive in Windows before passing it through")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := manager.USB(ctx, dir, action, instance, kind, token)
	return err
}

func usbRows(devices []host.USBDevice, claims []console.USBClaim, ready bool) []USBDeviceRow {
	index := make(map[string]console.USBClaim)
	if ready {
		for _, claim := range claims {
			index[strings.ToUpper(claim.Instance)] = claim
		}
	}
	rows := make([]USBDeviceRow, 0, len(devices))
	for _, d := range devices {
		key := strings.ToUpper(d.ID)
		claim := index[key]
		delete(index, key)
		status := "blocked"
		switch {
		case !ready:
			status = "unsupported"
		case claim.Owner == "self":
			status = "release"
		case claim.CanAttach(d.Kind):
			status = "attach"
		case claim.Owner != "":
			status = "busy"
		}
		rows = append(rows, USBDeviceRow{
			ID: d.ID, Name: d.Name, Port: d.Port, Class: d.Class, Serial: d.Serial,
			Model: d.VID + ":" + d.PID, Kind: d.Kind, Status: status, Token: claim.Token,
		})
	}
	// A device this VM owns may have vanished from the host PnP tree; keep it
	// releasable so the guest-side device can still be removed.
	for _, claim := range index {
		if claim.Owner == "self" {
			rows = append(rows, USBDeviceRow{ID: claim.Instance, Name: claim.Instance,
				Status: "release", Kind: claim.Kind, Token: claim.Token})
		}
	}
	return rows
}
