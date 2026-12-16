package appwindow

import "context"

type fineScroller interface {
	ScrollCapabilities(context.Context, string) (bool, bool)
	FineScroll(context.Context, string, int, int, int, int, int, bool) error
}

type wheelState struct {
	vertical, horizontal int
	probed, fine         bool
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

func (s *session) scroll(ctx context.Context, w *wheelState, event ViewerEvent, x, y, width, height int) error {
	horizontal := event.Kind == ViewerMouseHWheel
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
	return s.Console.MouseScroll(ctx, s.VMDir, steps, horizontal)
}
