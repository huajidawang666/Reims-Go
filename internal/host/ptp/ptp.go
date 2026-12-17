// Package ptp reads Windows Precision Touchpad contacts through Raw Input
// (HID usage page 0x0D, usage 0x05), so the client can forward whole touch
// frames to a guest instead of the wheel and gesture events Windows makes of
// them.
package ptp

import (
	"errors"
	"time"
)

// Contact is one finger in a frame. X and Y run from 0 to 1 across the
// touch surface, origin top left. Tip is false on the frame a finger lifts.
type Contact struct {
	ID  uint32  `json:"id"`
	X   float64 `json:"x"`
	Y   float64 `json:"y"`
	Tip bool    `json:"tip"`
}

// Frame is every contact a touchpad reported at one scan.
type Frame struct {
	Device   string        `json:"-"`
	At       time.Duration `json:"-"` // since the reader opened
	Contacts []Contact     `json:"contacts"`
}

// Caps describes a touchpad's report layout. WidthMM and HeightMM are 0
// where its descriptor gives no physical size.
type Caps struct {
	Device      string  `json:"device"`
	MaxContacts int     `json:"max_contacts"`
	WidthMM     float64 `json:"width_mm"`
	HeightMM    float64 `json:"height_mm"`
}

var ErrUnsupported = errors.New("precision touchpad input is Windows-only")

// assembler joins a touchpad's reports into frames. In parallel mode one
// report carries every contact; in hybrid mode the first report of a scan
// carries the scan's contact count and later reports carry count 0 and the
// rest of the contacts (Microsoft's PTP spec). Slots past the scan's count
// hold stale data and are dropped.
type assembler struct {
	want int
	got  []Contact
}

func (a *assembler) add(count int, slots []Contact) (Frame, bool) {
	if count > 0 {
		a.want = count
		a.got = a.got[:0]
	} else if a.want == 0 {
		return Frame{}, false
	}
	for _, c := range slots {
		if len(a.got) >= a.want {
			break
		}
		a.got = append(a.got, c)
	}
	if len(a.got) < a.want {
		return Frame{}, false
	}
	f := Frame{Contacts: append([]Contact(nil), a.got...)}
	a.want = 0
	a.got = a.got[:0]
	return f, true
}

// physicalMM turns a HID physical extent into millimetres, or 0 where the
// unit is not a length. Units is the HID unit word; exp its 4-bit exponent.
func physicalMM(extent int32, units, exp uint32) float64 {
	if extent <= 0 {
		return 0
	}
	e := int(exp & 0xF)
	if e > 7 {
		e -= 16
	}
	v := float64(extent)
	for ; e > 0; e-- {
		v *= 10
	}
	for ; e < 0; e++ {
		v /= 10
	}
	switch units {
	case 0x11: // SI linear: centimetres
		return v * 10
	case 0x13: // English linear: inches
		return v * 25.4
	}
	return 0
}
