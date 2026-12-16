package app

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"time"

	"github.com/Nwflower/reims-go/internal/driver"
	"github.com/Nwflower/reims-go/internal/host"
	"github.com/Nwflower/reims-go/internal/macos/reims"
	rt "github.com/Nwflower/reims-go/internal/runtime"
)

// USBDeviceRow is one host USB device as seen from a running VM. ID is the
// DEVICE argument reims-ctl takes for it. Status is attach, release,
// unopenable (QEMU's libusb cannot open it: no UsbDk, and no WinUSB driver),
// lastInput (it holds the host's only keyboard or pointer), mounted (a disk
// Windows uses), blocked (no host-side check could run) or unsupported (the
// runtime lacks usb-host-win32-v1).
type USBDeviceRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Model  string `json:"model"`
	Port   string `json:"port"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

// USBDeviceList is the USB panel snapshot. Supported reports whether the
// active runtime has usb-host-win32-v1; Unlisted is the runtime's reason when
// it could list no device; Touchpads lists the host touchpad families
// detected (display only). UsbDk says whether QEMU can open any device or
// only those bound to WinUSB.
type USBDeviceList struct {
	Supported bool            `json:"supported"`
	Unlisted  string          `json:"unlisted"`
	UsbDk     host.UsbDkState `json:"usbdk"`
	Devices   []USBDeviceRow  `json:"devices"`
	Touchpads []string        `json:"touchpads"`
}

var errUSBUnavailable = errors.New("USB passthrough is unavailable for this VM")

const usbTimeout = 20 * time.Second

// usbClient returns a reims-ctl client when the VM is a running x86 macOS VM
// on Windows and the active runtime declares usb-host-win32-v1. Older or
// missing runtimes get no client, and the panel stays read-only.
func (a *App) usbClient(driverID, name string) (*reims.Client, bool) {
	id := driver.CanonicalDriverID(driverID)
	if id == "" {
		id = driver.BuiltinReimsMacOSDriverID
	}
	if runtime.GOOS != "windows" || id != driver.BuiltinReimsMacOSDriverID {
		return nil, false
	}
	vm, ok := a.polledVMForDriver(driverID, name)
	if !ok || vm.RunningPID() <= 0 || a.requireMacOSEnabled() != nil {
		return nil, false
	}
	cfg := a.runtimeConfig()
	active, err := rt.ResolveActive(&cfg)
	if err != nil || !active.Manifest.HasCapability(reims.USBCapability) {
		return nil, false
	}
	return reims.NewClient(&cfg, *active), true
}

// ListUSBDevices lists the host's USB devices with the VM's choice of them.
// Without runtime support it lists what Windows sees, read-only. Touchpad
// detection failure is not fatal.
func (a *App) ListUSBDevices(driverID, name string) (USBDeviceList, error) {
	pads, _ := host.Touchpads()
	client, ok := a.usbClient(driverID, name)
	if !ok {
		devices, err := host.USBDevices()
		if err != nil {
			return USBDeviceList{}, err
		}
		rows := make([]USBDeviceRow, 0, len(devices))
		for _, d := range devices {
			rows = append(rows, USBDeviceRow{ID: d.ID, Name: d.Name, Model: strings.ToLower(d.VID + ":" + d.PID),
				Port: d.Port, Kind: d.Kind, Status: "unsupported"})
		}
		return USBDeviceList{Devices: rows, Touchpads: pads, UsbDk: host.UsbDkStatus()}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), usbTimeout)
	defer cancel()
	state, err := client.USB(ctx, name, nil, nil)
	if err != nil {
		return USBDeviceList{}, err
	}
	hosts, err := host.USBDevices()
	rows := usbRows(state.Devices, hostUSBHazards(hosts, err))
	return USBDeviceList{Supported: true, Unlisted: state.Unlisted, Devices: rows, Touchpads: pads,
		UsbDk: host.UsbDkStatus()}, nil
}

// AttachUSBDevice gives the VM a host device: reims-ctl hot-plugs it and keeps
// it in the VM's settings for its next start.
func (a *App) AttachUSBDevice(driverID, name, device string) error {
	return a.usbAction(driverID, name, device, true)
}

// ReleaseUSBDevice takes a device back from the VM and out of its settings.
func (a *App) ReleaseUSBDevice(driverID, name, device string) error {
	return a.usbAction(driverID, name, device, false)
}

func (a *App) usbAction(driverID, name, device string, attach bool) error {
	client, ok := a.usbClient(driverID, name)
	if !ok || strings.TrimSpace(device) == "" {
		return errUSBUnavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), usbTimeout)
	defer cancel()
	if !attach {
		_, err := client.USB(ctx, name, nil, []string{device})
		return err
	}
	// Re-check right before the change: state may have moved since the list.
	state, err := client.USB(ctx, name, nil, nil)
	if err != nil {
		return err
	}
	hosts, err := host.USBDevices()
	for _, row := range usbRows(state.Devices, hostUSBHazards(hosts, err)) {
		if row.ID != device {
			continue
		}
		switch row.Status {
		case "attach":
			_, err := client.USB(ctx, name, []string{device}, nil)
			return err
		case "release":
			return nil
		case "lastInput":
			return errors.New("passing this device through would leave the host without a keyboard or pointer")
		case "mounted":
			return errors.New("eject this drive in Windows before passing it through")
		}
		return errUSBUnavailable
	}
	return errUSBUnavailable
}

// usbHazards maps a lower-case vvvv:pppp to the host-side reason it must not
// be given to a guest. A nil map means Windows' device list could not be
// read, so every device fails closed.
type usbHazards map[string]string

// hostUSBHazards runs the checks reims-ctl does not: the host's last
// keyboard or pointer (directly, or behind a Bluetooth adapter) and mounted
// volumes. Two devices with the same IDs share the worse answer, as the
// runtime names devices by IDs and port, not by Windows instance.
func hostUSBHazards(devices []host.USBDevice, err error) usbHazards {
	if err != nil {
		return nil
	}
	out := usbHazards{}
	for _, d := range devices {
		id := strings.ToLower(d.VID + ":" + d.PID)
		reason := hostUSBHazard(d.ID)
		if _, seen := out[id]; !seen || reason != "" {
			out[id] = reason
		}
	}
	return out
}

// hostUSBHazard checks one Windows device instance. Each check is a no-op for
// devices without keyboards, pointers or disks; errors fail closed.
func hostUSBHazard(instance string) string {
	if spare, err := host.SpareInput(instance); err != nil || !spare {
		return "lastInput"
	}
	if mounted, err := host.USBStorageMounted(instance); err != nil || mounted {
		return "mounted"
	}
	return ""
}

func usbRows(entries []reims.USBEntry, hazards usbHazards) []USBDeviceRow {
	rows := make([]USBDeviceRow, 0, len(entries))
	for _, e := range entries {
		reason, known := hazards[e.ID]
		status := "attach"
		switch {
		case e.Chosen:
			// Taking a device back is always allowed, plugged in or not.
			status = "release"
		case !e.Plugged:
			continue
		case e.Held:
			status = "mounted"
		case !e.Usable:
			status = "unopenable"
		case !known:
			status = "blocked"
		case reason != "":
			status = reason
		}
		rows = append(rows, USBDeviceRow{ID: e.Selector(), Name: e.Name, Model: e.ID, Port: e.Port,
			Kind: usbKind(e.Kinds), Status: status})
	}
	return rows
}

// usbKind folds reims-ctl's interface kinds into the panel's: storage asks
// for an extra confirmation, input and radio for the spare-input warning.
func usbKind(kinds []string) string {
	kind := ""
	for _, k := range kinds {
		switch k {
		case "storage":
			return "storage"
		case "keyboard", "mouse":
			kind = "input"
		case "Bluetooth", "network":
			if kind == "" {
				kind = "radio"
			}
		}
	}
	return kind
}
