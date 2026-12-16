package app

import (
	"fmt"
	"os"
	"time"

	"github.com/Nwflower/reims-go/internal/driver"
	"github.com/Nwflower/reims-go/internal/guesttools"
)

// VMKeyRemapStatus is a VM's guest key remap presets and whether its Guest
// Tools agent can apply them.
type VMKeyRemapStatus struct {
	Presets              []string `json:"presets"`
	GuestConnected       bool     `json:"guest_connected"`
	GuestAgentVersion    int      `json:"guest_agent_version"`
	RequiredAgentVersion int      `json:"required_agent_version"`
	Running              bool     `json:"running"`
}

func (a *App) GetVMKeyRemap(driverID, name string) (VMKeyRemapStatus, error) {
	vm, err := a.resolveVMInfo(driverID, name)
	if err != nil {
		return VMKeyRemapStatus{}, err
	}
	unlock := a.lockGuestToolsVM(vm.Name)
	defer unlock()
	cfg, _, err := guesttools.ReadVMConfigStrict(vm.Directory)
	if err != nil {
		return VMKeyRemapStatus{}, err
	}
	return a.keyRemapStatus(vm, cfg.KeyRemap), nil
}

// SetVMKeyRemap saves the VM's presets and serves them to a running guest
// on its next config poll. An empty list takes the agent's remaps back and
// leaves the user's own hidutil mappings alone.
func (a *App) SetVMKeyRemap(driverID, name string, presets []string) (VMKeyRemapStatus, error) {
	if err := a.requireWritableDataRoot(); err != nil {
		return VMKeyRemapStatus{}, err
	}
	presets, err := guesttools.NormalizeKeyRemap(presets)
	if err != nil {
		return VMKeyRemapStatus{}, err
	}
	epoch := a.vmDeleteEpoch(name)
	vm, err := a.resolveVMInfo(driverID, name)
	if err != nil {
		return VMKeyRemapStatus{}, err
	}
	if vm.Directory == "" {
		return VMKeyRemapStatus{}, fmt.Errorf("VM %s has no directory", vm.Name)
	}
	unlock := a.lockGuestToolsVM(vm.Name)
	defer unlock()
	if a.vmDeleteEpoch(name) != epoch {
		return VMKeyRemapStatus{}, os.ErrNotExist
	}
	if vm.Ref().DriverID == driver.BuiltinReimsMacOSDriverID {
		if err := requireGuestToolsVM(vm.Directory); err != nil {
			return VMKeyRemapStatus{}, err
		}
	}
	a.mu.Lock()
	srv := a.guestTools
	a.mu.Unlock()
	cfg, err := guesttools.LoadOrCreateVMConfig(vm.Directory, vm.Name, "", 0)
	if err != nil {
		return VMKeyRemapStatus{}, err
	}
	cfg.DriverID = vm.DriverID
	cfg.KeyRemap = presets
	if err := guesttools.SaveVMConfig(vm.Directory, cfg); err != nil {
		return VMKeyRemapStatus{}, err
	}
	if srv != nil {
		srv.SetKeyRemap(vm.Ref().Key(), cfg.Token, presets)
	}
	a.emitStateChanged()
	return a.keyRemapStatus(vm, presets), nil
}

func (a *App) keyRemapStatus(vm driver.VMInfo, presets []string) VMKeyRemapStatus {
	if presets == nil {
		presets = []string{}
	}
	status := VMKeyRemapStatus{
		Presets:              presets,
		RequiredAgentVersion: guesttools.KeyRemapAgentVersion,
		Running:              vm.State == "running",
	}
	a.mu.Lock()
	srv := a.guestTools
	a.mu.Unlock()
	if srv != nil && status.Running {
		guest := srv.Status(vm.Ref().Key(), 30*time.Second)
		status.GuestConnected = guest.Connected
		status.GuestAgentVersion = guest.AgentVersion
	}
	return status
}
