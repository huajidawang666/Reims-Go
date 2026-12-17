package app

import (
	"slices"
	"testing"

	"github.com/Nwflower/reims-go/internal/guesttools"
	"github.com/Nwflower/reims-go/internal/host/ptp"
)

func TestTouchPinchRouting(t *testing.T) {
	f := &gestureFixture{attached: true}
	p := &touchRelayPump{guard: f, server: f, targets: map[string]uint32{"vm": 1}, surface: guesttools.TouchSurface{WidthMM: 100, HeightMM: 50}}
	send := func(a, b float64) {
		p.updateLocked(1, &ptp.Frame{Contacts: []ptp.Contact{{ID: 2, Tip: true, X: b}, {ID: 5}, {ID: 1, Tip: true, X: a}}})
	}
	send(.3, .7)
	send(.35, .75)
	send(.37, .88)
	if len(f.frames) != 0 {
		t.Fatal("scroll leaked", f.frames)
	}
	p.updateLocked(1, &ptp.Frame{})
	send(.3, .7)
	send(.3, .69)
	send(.3, .65)
	send(.3, .7)
	p.updateLocked(1, &ptp.Frame{})
	if !slices.Equal(f.frames, []string{"vm", "vm", "vm:lift"}) {
		t.Fatal(f.frames)
	}
	send(.3, .7)
	send(.25, .75)
	p.updateLocked(0, nil)
	send(.3, .7)
	if len(f.frames) != 5 || f.frames[4] != "vm:lift" {
		t.Fatal(f.frames)
	}
}

func TestTouchPinchIDsAndTail(t *testing.T) {
	var p pinchTracker
	pad := guesttools.TouchSurface{WidthMM: 100, HeightMM: 50}
	pair := [2]ptp.Contact{{ID: 1, Y: .3}, {ID: 2, Y: .6}}
	update := func(n int) bool { return p.update(n, pair, "pad", pad) }
	if update(2) {
		t.Fatal()
	}
	pair[1].Y = .7
	pair[1], pair[0] = pair[0], pair[1]
	if !update(2) {
		t.Fatal("reordered pinch")
	}
	pair[0].ID = 4
	if update(2) || update(4) || update(2) {
		t.Fatal()
	}
	pair[0].Y = .95
	if update(2) {
		t.Fatal("four-finger tail")
	}
}
