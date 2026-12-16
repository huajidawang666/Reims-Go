package app

import (
	"log"
	"math"
	"sync"
	"time"

	"github.com/Nwflower/reims-go/internal/driver"
	"github.com/Nwflower/reims-go/internal/guesttools"
	"github.com/Nwflower/reims-go/internal/host"
	"github.com/Nwflower/reims-go/internal/host/ptp"
)

// touchRelayPump forwards precision touchpad frames to the guest of the VM
// whose window has focus. It runs only while some running VM's guest
// reports a touch consumer (touch_consumer in its status): the touchpad is
// read by no one otherwise.
type touchRelayPump struct {
	mu      sync.Mutex
	reader  *ptp.Reader
	targets map[string]uint32 // VM key → its process, whose window takes focus
}

// syncTouchRelay brings the pump in line with the polled VMs.
func (a *App) syncTouchRelay(vms []driver.VMListItem, gt *guesttools.Server) {
	p := &a.display.touch
	targets := map[string]uint32{}
	if gt != nil {
		for _, vm := range vms {
			key := driver.NewVMRef(vm.DriverID, vm.Name).Key()
			if vm.Headless || vm.RunningPID() <= 0 || !gt.Status(key, 30*time.Second).TouchConsumer {
				continue
			}
			targets[key] = uint32(vm.RunningPID())
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for key := range p.targets {
		if _, ok := targets[key]; !ok && gt != nil {
			gt.SetTouchRelay(key, false, guesttools.TouchSurface{})
		}
	}
	p.targets = targets
	if len(targets) == 0 {
		p.closeLocked()
		return
	}
	surface, ok := touchSurface()
	if !ok {
		p.closeLocked()
		return
	}
	for key := range targets {
		gt.SetTouchRelay(key, true, surface)
	}
	if p.reader != nil {
		return
	}
	r, err := ptp.Open()
	if err != nil {
		log.Printf("touch relay: %v", err)
		return
	}
	p.reader = r
	go p.pump(r, gt)
}

// touchSurface is the first precision touchpad's size, which the guest's
// multitouch driver reports as its trackpad.
func touchSurface() (guesttools.TouchSurface, bool) {
	pads, err := ptp.Touchpads()
	if err != nil || len(pads) == 0 {
		return guesttools.TouchSurface{}, false
	}
	return guesttools.TouchSurface{WidthMM: pads[0].WidthMM, HeightMM: pads[0].HeightMM, MaxContacts: pads[0].MaxContacts}, true
}

func (p *touchRelayPump) pump(r *ptp.Reader, gt *guesttools.Server) {
	last := ""
	for f := range r.Frames() {
		key := p.focused(host.ForegroundPID())
		if key != last && last != "" {
			// Focus moved on: lift every finger in the guest it left.
			gt.RelayTouch(last, f.At, nil)
		}
		last = key
		if key != "" {
			gt.RelayTouch(key, f.At, touchContacts(f.Contacts))
		}
	}
}

func (p *touchRelayPump) focused(pid uint32) string {
	if pid == 0 {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, owner := range p.targets {
		if owner == pid {
			return key
		}
	}
	return ""
}

func touchContacts(in []ptp.Contact) []guesttools.TouchContact {
	out := make([]guesttools.TouchContact, len(in))
	for i, c := range in {
		out[i] = guesttools.TouchContact{ID: c.ID, Tip: c.Tip,
			X: uint16(math.Round(c.X * guesttools.TouchScale)), Y: uint16(math.Round(c.Y * guesttools.TouchScale))}
	}
	return out
}

func (p *touchRelayPump) closeLocked() {
	if p.reader != nil {
		p.reader.Close()
		p.reader = nil
	}
}

func (p *touchRelayPump) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.targets = nil
	p.closeLocked()
}
