package reims

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// USBCapability is the runtime manifest capability for `reims-ctl usb
// --json`: USB passthrough on Windows hosts through QEMU's usb-host (UsbDk,
// or WinUSB where a device has that driver).
const USBCapability = "usb-host-win32-v1"

// USBEntry is one row of `reims-ctl usb NAME --json`. Port is empty for a
// chosen device that names none and is not plugged in.
type USBEntry struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Port    string   `json:"port"`
	Kinds   []string `json:"kinds"`
	Notes   []string `json:"notes"`
	Usable  bool     `json:"usable"`
	Held    bool     `json:"held"`
	Plugged bool     `json:"plugged"`
	Chosen  bool     `json:"chosen"`
}

// Selector is the DEVICE argument that names this row to `--add` and
// `--remove`: its port while plugged in (unique on the host), else its IDs.
func (e USBEntry) Selector() string {
	if e.Plugged && e.Port != "" {
		return e.Port
	}
	return e.ID
}

// USBState is what `reims-ctl usb NAME --json` reports. Unlisted says why no
// device could be listed (QEMU or its libusb missing); Said is one sentence a
// device for what a change did.
type USBState struct {
	Devices  []USBEntry `json:"devices"`
	Unlisted string     `json:"unlisted"`
	Said     []string   `json:"said"`
}

// BuildUSBArgs is the reims-ctl command line for USB.
func BuildUSBArgs(name string, add, remove []string) []string {
	args := []string{"usb", name, "--json"}
	for _, d := range add {
		args = append(args, "--add", d)
	}
	for _, d := range remove {
		args = append(args, "--remove", d)
	}
	return args
}

// USB lists the host's USB devices with the VM's choice of them, after
// giving it the devices in add and taking back those in remove. reims-ctl
// saves the choice for the VM's next start and, while it runs, hot-plugs the
// change through QMP. Only call it on a runtime with USBCapability.
func (c *Client) USB(ctx context.Context, name string, add, remove []string) (USBState, error) {
	var out, errBuf bytes.Buffer
	if err := c.run(ctx, &out, &errBuf, BuildUSBArgs(name, add, remove)...); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		return USBState{}, fmt.Errorf("reims-ctl usb %s: %s", name, msg)
	}
	return ParseUSBState(out.Bytes())
}

// ParseUSBState decodes `reims-ctl usb --json` output.
func ParseUSBState(b []byte) (USBState, error) {
	var s USBState
	if err := json.Unmarshal(bytes.TrimSpace(b), &s); err != nil {
		return USBState{}, fmt.Errorf("parse usb --json: %w", err)
	}
	return s, nil
}
