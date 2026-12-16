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

func (a *App) HostTouchpads() ([]string, error) {
	return host.Touchpads()
}

// USBDevices takes no caller-provided path, QOM id or device class.
func (a *App) USBDevices(driverID, name, action, instance, token string, confirmed bool) ([]map[string]string, error) {
	devices, err := host.USBDevices()
	if err != nil {
		return nil, err
	}
	vm, ok := a.polledVMForDriver(driverID, name)
	manager, managed := a.computerUseInternalService().(*console.Manager)
	ready := ok && managed && vm.RunningPID() > 0 && vm.Dir != "" &&
		driverID != "" && vm.DriverID == driverID && !driver.IsHosted(vm.Capabilities) &&
		driver.HasCapability(vm.Capabilities, driver.CapQMP)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if action != "list" {
		if !ready || !confirmed || instance == "" || (action != "attach" && action != "release") {
			return nil, errors.New("USB operation unavailable")
		}
		kind := ""
		for _, d := range devices {
			if strings.EqualFold(d.ID, instance) {
				kind = d.Kind
			}
		}
		_, err := manager.USB(ctx, vm.Dir, action, instance, kind, token)
		return nil, err
	}
	var claims []console.USBClaim
	if ready {
		claims, err = manager.USB(ctx, vm.Dir, action, "", "", "")
		ready = err == nil
	}
	return usbRows(devices, claims, ready), nil
}

func usbRows(devices []host.USBDevice, claims []console.USBClaim, ready bool) []map[string]string {
	index := make(map[string]console.USBClaim)
	if ready {
		for _, claim := range claims {
			index[strings.ToUpper(claim.Instance)] = claim
		}
	}
	rows := make([]map[string]string, 0, len(devices))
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
		rows = append(rows, map[string]string{
			"id": d.ID, "name": d.Name, "port": d.Port, "class": d.Class, "serial": d.Serial,
			"model": d.VID + ":" + d.PID, "kind": d.Kind, "status": status, "token": claim.Token,
		})
	}
	// Claimed devices may disappear from the host PnP tree.
	for _, claim := range index {
		if claim.Owner == "self" {
			rows = append(rows, map[string]string{"id": claim.Instance, "name": claim.Instance,
				"status": "release", "kind": claim.Kind, "token": claim.Token})
		}
	}
	return rows
}
