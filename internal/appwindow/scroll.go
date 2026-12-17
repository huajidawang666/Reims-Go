package appwindow

import (
	"context"
	"image"
)

type fineScroller interface {
	ScrollCapabilities(context.Context, string) (bool, bool)
	FineScroll(context.Context, string, int, int, int, int, int, bool) error
}

// pointsPerDetent maps one Windows wheel detent (120 units) to macOS scroll
// points. Windows scrolls ~3 lines per detent; 48 points keeps a precision
// touchpad swipe close to the same distance on the guest (待验证: tune on
// real hardware).
const pointsPerDetent = 48

type wheelState struct {
	vertical, horizontal int
	probed, fine         bool
	// Sub-point remainders for the guest relay, in 1/120 detents × points.
	pointsX, pointsY int
	// Pointer position last sent with a relayed scroll.
	at    image.Point
	moved bool
}

func (w *wheelState) steps(delta int, horizontal bool) int {
	remainder := &w.vertical
	if horizontal {
		remainder = &w.horizontal
	}
	*remainder += delta
	steps := *remainder / 120
	*remainder %= 120
	return steps
}

// points converts a Windows wheel delta into whole macOS scroll points,
// carrying the fraction into the next event.
func (w *wheelState) points(delta int, horizontal bool) int {
	acc := &w.pointsY
	if horizontal {
		acc = &w.pointsX
	}
	*acc += delta * pointsPerDetent
	pts := *acc / 120
	*acc %= 120
	return pts
}

// scroll forwards one wheel message. Windows reports positive vertical deltas
// for "up" and positive horizontal deltas for "right"; both already include
// the user's Windows scroll-direction setting.
//
// Routes, best first: the Guest Tools relay (continuous, phased CGEvents),
// the runtime's reims-scroll-v1 command, then classic QMP wheel detents.
func (s *session) scroll(ctx context.Context, w *wheelState, event ViewerEvent, x, y, width, height int) error {
	horizontal := event.Kind == ViewerMouseHWheel
	if s.GuestScroll != nil {
		pts := w.points(event.Delta, horizontal)
		if pts == 0 {
			return nil
		}
		// macOS point deltas are positive for up and for left.
		dx, dy := 0, pts
		if horizontal {
			dx, dy = -pts, 0
		}
		at := image.Pt(x, y)
		if !w.moved || w.at != at {
			if err := s.Console.MouseMove(ctx, s.VMDir, x, y, width, height); err != nil {
				return err
			}
			w.at, w.moved = at, true
		}
		if s.GuestScroll(dx, dy) {
			return nil
		}
		// The relay is not ready (no Accessibility grant yet, or a full
		// queue). Drop the point remainders and send this event over QMP.
		w.pointsX, w.pointsY = 0, 0
	}
	delta := event.Delta
	if !horizontal {
		delta = -delta
	}
	if fine, ok := s.Console.(fineScroller); ok {
		if !w.probed {
			w.fine, _ = fine.ScrollCapabilities(ctx, s.VMDir)
			w.probed = true
		}
		if w.fine {
			err := fine.FineScroll(ctx, s.VMDir, x, y, width, height, delta, horizontal)
			if err != nil {
				// Delivery is ambiguous. Never repeat this event as a detent.
				w.fine = false
				return ctx.Err()
			}
			return nil
		}
	}
	steps := w.steps(delta, horizontal)
	if steps == 0 {
		return nil
	}
	if err := s.Console.MouseMove(ctx, s.VMDir, x, y, width, height); err != nil {
		return err
	}
	w.moved = false
	return s.Console.MouseScroll(ctx, s.VMDir, steps, horizontal)
}
