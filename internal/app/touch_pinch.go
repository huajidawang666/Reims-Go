package app

import (
	"math"

	"github.com/Nwflower/reims-go/internal/guesttools"
	"github.com/Nwflower/reims-go/internal/host/ptp"
)

// Classify once per contact pair. Compare separation with translation in
// millimetres so the pad's aspect ratio does not bias diagonal gestures.
type pinchTracker struct {
	device                 string
	start                  [2]ptp.Contact
	ready, active, blocked bool
}

func (p *pinchTracker) update(n int, pair [2]ptp.Contact, device string, pad guesttools.TouchSurface) bool {
	if n != 2 {
		// Don't reinterpret a multi-finger gesture's tail as a new pinch.
		*p = pinchTracker{blocked: n > 2}
		return false
	}
	if p.blocked || pad.WidthMM <= 0 || pad.HeightMM <= 0 {
		return false
	}
	if pair[0].ID > pair[1].ID {
		pair[0], pair[1] = pair[1], pair[0]
	}
	if !p.ready || device != p.device || pair[0].ID != p.start[0].ID || pair[1].ID != p.start[1].ID {
		*p = pinchTracker{device: device, start: pair, ready: true}
		return false
	}
	if p.active {
		return true
	}
	span := func(c [2]ptp.Contact) float64 {
		return math.Hypot((c[0].X-c[1].X)*pad.WidthMM, (c[0].Y-c[1].Y)*pad.HeightMM)
	}
	delta := math.Abs(span(pair) - span(p.start))
	dx := (pair[0].X - p.start[0].X + pair[1].X - p.start[1].X) * pad.WidthMM
	dy := (pair[0].Y - p.start[0].Y + pair[1].Y - p.start[1].Y) * pad.HeightMM
	drift := math.Hypot(dx, dy) / 2
	// Allow a stationary thumb. Lock a scroll before finger drift can turn it into zoom.
	if delta >= 2 && delta > 1.4*drift {
		p.active = true
	} else if drift >= 3 {
		p.blocked = true
	}
	return p.active
}
