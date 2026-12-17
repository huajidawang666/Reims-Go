package appwindow

import (
	"context"
	"fmt"
	"testing"
)

func TestIndependentWheelRemainders(t *testing.T) {
	var w wheelState
	if w.steps(80, true) != 0 || w.steps(-70, false) != 0 || w.steps(45, true) != 1 ||
		w.steps(-50, false) != -1 || w.steps(115, true) != 1 || w.steps(-20, true) != 0 ||
		w.steps(130, true) != 0 {
		t.Fatal(w)
	}
}

func TestWheelPointsCarryFractions(t *testing.T) {
	var w wheelState
	// 120 units is one detent = pointsPerDetent; small touchpad deltas add up.
	total := 0
	for range 12 {
		total += w.points(10, false)
	}
	if total != pointsPerDetent || w.points(-120, true) != -pointsPerDetent {
		t.Fatal(total, w)
	}
}

type scrollConsole struct {
	Console
	log *[]string
}

func (c scrollConsole) MouseMove(_ context.Context, _ string, x, y, _, _ int) error {
	*c.log = append(*c.log, fmt.Sprintf("move %d,%d", x, y))
	return nil
}

func (c scrollConsole) MouseScroll(_ context.Context, _ string, steps int, horizontal bool) error {
	*c.log = append(*c.log, fmt.Sprintf("wheel %d %t", steps, horizontal))
	return nil
}

func TestScrollRoutesThroughGuestRelay(t *testing.T) {
	var log []string
	accept := true
	s := &session{SessionOptions: SessionOptions{
		Console: scrollConsole{log: &log},
		GuestScroll: func(dx, dy int) bool {
			if accept {
				log = append(log, fmt.Sprintf("relay %d,%d", dx, dy))
			}
			return accept
		},
	}}
	var w wheelState
	send := func(kind ViewerEventKind, delta, x int) {
		t.Helper()
		if err := s.scroll(context.Background(), &w, ViewerEvent{Kind: kind, Delta: delta}, x, 5, 100, 100); err != nil {
			t.Fatal(err)
		}
	}
	// Windows: +vertical = up, +horizontal = right. macOS: +dy = up, +dx = left.
	send(ViewerMouseWheel, 120, 1)
	send(ViewerMouseWheel, -60, 1)
	send(ViewerMouseHWheel, 120, 2)
	// Without a grant the event falls back to a QMP detent (down = +steps).
	accept = false
	send(ViewerMouseWheel, -120, 2)
	want := []string{
		"move 1,5", fmt.Sprintf("relay 0,%d", pointsPerDetent), fmt.Sprintf("relay 0,%d", -pointsPerDetent/2),
		"move 2,5", fmt.Sprintf("relay %d,0", -pointsPerDetent),
		"move 2,5", "wheel 1 false",
	}
	if fmt.Sprint(log) != fmt.Sprint(want) {
		t.Fatalf("got %v\nwant %v", log, want)
	}
}
