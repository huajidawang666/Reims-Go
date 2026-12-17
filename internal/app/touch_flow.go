package app

import (
	"log"
	"math"
	"sync"
	"time"

	"github.com/Nwflower/reims-go/internal/config"
	"github.com/Nwflower/reims-go/internal/driver"
	"github.com/Nwflower/reims-go/internal/guesttools"
	"github.com/Nwflower/reims-go/internal/host"
	"github.com/Nwflower/reims-go/internal/host/ptp"
)

type touchServer interface {
	TouchRelayAttached(string) bool
	RelayTouch(string, time.Duration, []guesttools.TouchContact) bool
	SetTouchRelay(string, bool, guesttools.TouchSurface) bool
}

// touchRelayPump forwards precision touchpad frames to the guest of the VM
// whose window has focus. It runs only while some running VM's guest
// reports a touch consumer (touch_consumer in its status): the touchpad is
// read by no one otherwise.
type touchRelayPump struct {
	mu           sync.Mutex
	guard        interface{ Set(bool) error }
	server       touchServer
	closed       bool
	last         string
	at           time.Duration
	active       bool
	contactsDown bool
	surface      guesttools.TouchSurface
	pinch        pinchTracker
	reader       *ptp.Reader
	targets      map[string]uint32 // VM key → its process, whose window takes focus
}

func (a *App) SetTouchpadGestures(enabled bool) error {
	if enabled && !host.Platform().TouchpadGestures {
		return ptp.ErrUnsupported
	}
	if err := a.requireWritableDataRoot(); err != nil {
		return err
	}
	if err := a.setPreference(func(c *config.Config) { c.TouchpadGestures = enabled }); err != nil {
		return err
	}
	if !enabled {
		p := &a.display.touch
		p.mu.Lock()
		p.closeLocked()
		p.mu.Unlock()
	}
	a.emitStateChanged()
	return nil
}

// syncTouchRelay brings the pump in line with the polled VMs.
func (a *App) syncTouchRelay(vms []driver.VMListItem, gt *guesttools.Server) {
	p := &a.display.touch
	targets := map[string]uint32{}
	a.mu.Lock()
	enabled := a.cfg.TouchpadGestures && !a.shell.shuttingDown
	a.mu.Unlock()
	if enabled && gt != nil {
		for _, vm := range vms {
			key := driver.NewVMRef(vm.DriverID, vm.Name).Key()
			if vm.Headless || vm.RunningPID() <= 0 {
				continue
			}
			status := gt.Status(key, 30*time.Second)
			// SleepActive means caffeinate is keeping macOS awake.
			if !status.TouchConsumer {
				continue
			}
			targets[key] = uint32(vm.RunningPID())
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	a.mu.Lock()
	enabled = a.cfg.TouchpadGestures && !a.shell.shuttingDown
	a.mu.Unlock()
	if !enabled {
		targets = nil
	}
	if len(targets) == 0 {
		p.closeLocked()
		return
	}
	if p.server != nil && gt != p.server {
		p.closeLocked()
	}
	for key := range p.targets {
		if _, ok := targets[key]; !ok {
			if key == p.last {
				p.releaseLocked()
			}
			gt.SetTouchRelay(key, false, guesttools.TouchSurface{})
		}
	}
	p.targets = targets
	p.server = gt
	surface, ok := touchSurface()
	if !ok {
		p.closeLocked()
		return
	}
	p.surface = surface
	for key := range targets {
		gt.SetTouchRelay(key, true, surface)
	}
	if p.reader != nil {
		return
	}
	r, err := ptp.Open()
	if err != nil {
		p.closeLocked()
		log.Printf("touch relay: %v", err)
		return
	}
	p.reader = r
	go p.pump(r)
}

// touchSurface is the first precision touchpad's size, which the guest's
// multitouch driver reports as its trackpad.
func touchSurface() (guesttools.TouchSurface, bool) {
	pads, err := ptp.Touchpads()
	if err != nil || len(pads) == 0 || pads[0].MaxContacts < 3 || pads[0].WidthMM <= 0 || pads[0].HeightMM <= 0 {
		return guesttools.TouchSurface{}, false
	}
	return guesttools.TouchSurface{WidthMM: pads[0].WidthMM, HeightMM: pads[0].HeightMM, MaxContacts: pads[0].MaxContacts}, true
}

// Poll independently of contact reports: Alt+Tab, lock and a lost
// stream must release Windows gestures even when no finger moves.
func (p *touchRelayPump) pump(r *ptp.Reader) {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		var frame *ptp.Frame
		select {
		case f, ok := <-r.Frames():
			if !ok {
				p.mu.Lock()
				if p.reader == r {
					p.releaseLocked()
					p.reader = nil
				}
				p.mu.Unlock()
				return
			}
			frame = &f
		case <-tick.C:
		}
		p.mu.Lock()
		if p.reader != r {
			p.mu.Unlock()
			return
		}
		p.updateLocked(host.ForegroundPID(), frame)
		p.mu.Unlock()
	}
}

func (p *touchRelayPump) updateLocked(pid uint32, frame *ptp.Frame) {
	key := p.focused(pid)
	if key != "" && !p.server.TouchRelayAttached(key) {
		key = ""
	}
	if key != p.last {
		p.releaseLocked()
		p.last = key
		if key != "" {
			if err := p.gestureGuard().Set(true); err != nil {
				log.Printf("touch relay: leaving Windows gestures enabled: %v", err)
				return
			}
			p.active = true
		}
	}
	if !p.active || frame == nil {
		return
	}
	// Pointer motion and parallel two-finger scrolling use the runtime.
	var tips int
	var pair [2]ptp.Contact
	for _, c := range frame.Contacts {
		if c.Tip {
			if tips < 2 {
				pair[tips] = c
			}
			tips++
		}
	}
	var contacts []guesttools.TouchContact
	wasPinch := p.pinch.active
	zoom := p.pinch.update(tips, pair, frame.Device, p.surface)
	if wasPinch && !zoom && tips >= 3 && tips <= 4 {
		if !p.server.RelayTouch(key, frame.At, nil) {
			p.releaseLocked()
			p.last = key
			return
		}
	}
	if zoom || tips >= 3 && tips <= 4 {
		contacts = touchContacts(frame.Contacts)
		p.contactsDown = true
	} else if p.contactsDown {
		p.contactsDown = false
	} else {
		return
	}
	p.at = frame.At
	if !p.server.RelayTouch(key, frame.At, contacts) {
		// Do not repeatedly toggle Explorer while the queue is saturated.
		p.releaseLocked()
		p.last = key
	}
}

func (p *touchRelayPump) releaseLocked() {
	p.pinch = pinchTracker{}
	p.contactsDown = false
	if p.active {
		p.server.RelayTouch(p.last, p.at, nil)
		p.active = false
		p.recoverGestures()
	}
	p.last = ""
}

func (p *touchRelayPump) gestureGuard() interface{ Set(bool) error } {
	if p.guard == nil {
		p.guard = &ptp.GestureGuard{}
	}
	return p.guard
}

func (p *touchRelayPump) recoverGestures() {
	if err := p.gestureGuard().Set(false); err != nil {
		log.Printf("touch relay: restore Windows gestures: %v", err)
	}
}

// Caller holds p.mu.
func (p *touchRelayPump) focused(pid uint32) string {
	if pid != 0 {
		for key, owner := range p.targets {
			if owner == pid {
				return key
			}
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
	p.releaseLocked()
	if p.server != nil {
		for key := range p.targets {
			p.server.SetTouchRelay(key, false, guesttools.TouchSurface{})
		}
	}
	p.targets = nil
	p.server = nil
	if p.reader != nil {
		p.reader.Close()
		p.reader = nil
	}
}

func (p *touchRelayPump) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.closeLocked()
}
