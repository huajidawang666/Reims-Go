package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Nwflower/reims-go/internal/guesttools"
	"github.com/Nwflower/reims-go/internal/host/ptp"
)

type gestureFixture struct {
	attached, fail, full bool
	switches             []bool
	frames               []string
}

func (f *gestureFixture) Set(active bool) error {
	f.switches = append(f.switches, active)
	if active && f.fail {
		return errors.New("different cache layout")
	}
	return nil
}
func (f *gestureFixture) TouchRelayAttached(string) bool { return f.attached }
func (f *gestureFixture) SetTouchRelay(_ string, on bool, _ guesttools.TouchSurface) bool {
	f.attached = on
	return true
}
func (f *gestureFixture) RelayTouch(key string, _ time.Duration, c []guesttools.TouchContact) bool {
	if len(c) == 0 {
		key += ":lift"
	}
	f.frames = append(f.frames, key)
	return !f.full
}
func TestTouchGestureFocus(t *testing.T) {
	f := &gestureFixture{}
	p := &touchRelayPump{guard: f, server: f, targets: map[string]uint32{"one": 1, "two": 2}}
	frame := &ptp.Frame{Contacts: []ptp.Contact{{Tip: true}, {ID: 1, Tip: true}, {ID: 2, Tip: true}}}
	p.updateLocked(1, frame)
	f.attached = true
	p.updateLocked(0, nil)
	if len(f.switches) != 0 || len(f.frames) != 0 {
		t.Fatal(f)
	}
	p.updateLocked(1, nil)
	p.updateLocked(1, frame)
	p.updateLocked(7, nil)
	p.updateLocked(2, nil)
	f.attached = false
	p.updateLocked(2, nil)
	f.attached = true
	p.updateLocked(2, nil)
	p.close()
	if !slices.Equal(f.switches, []bool{true, false, true, false, true, false}) || !slices.Equal(f.frames, []string{"one", "one:lift", "two:lift", "two:lift"}) || f.attached {
		t.Fatal(f)
	}
}
func TestTouchGestureFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		f := &gestureFixture{attached: true, fail: fail, full: true}
		p := &touchRelayPump{guard: f, server: f, targets: map[string]uint32{"one": 1}}
		for range 3 {
			p.updateLocked(1, &ptp.Frame{Contacts: []ptp.Contact{{Tip: true}, {ID: 1, Tip: true}, {ID: 2, Tip: true}}})
		}
		if p.active || fail && (len(f.frames) != 0 || len(f.switches) != 1) || !fail && !slices.Equal(f.switches, []bool{true, false}) {
			t.Fatal(f)
		}
	}
}

func TestTouchGestureFingerTransitions(t *testing.T) {
	f := &gestureFixture{attached: true}
	p := &touchRelayPump{guard: f, server: f, targets: map[string]uint32{"vm": 1}}
	for _, n := range []int{1, 2, 3, 4, 3, 2, 1, 0} {
		frame := ptp.Frame{}
		for i := range 4 {
			frame.Contacts = append(frame.Contacts, ptp.Contact{ID: uint32(i), Tip: i < n})
		}
		p.updateLocked(1, &frame)
	}
	if !slices.Equal(f.frames, []string{"vm", "vm", "vm", "vm:lift"}) {
		t.Fatal(f.frames)
	}
}
