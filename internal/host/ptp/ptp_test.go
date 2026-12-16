package ptp

import (
	"math"
	"testing"
)

func TestAssemblerParallelAndHybrid(t *testing.T) {
	var a assembler
	two := []Contact{{ID: 1, Tip: true}, {ID: 2, Tip: true}, {ID: 9}}
	f, ok := a.add(2, two)
	if !ok || len(f.Contacts) != 2 || f.Contacts[1].ID != 2 {
		t.Fatal("parallel report", f, ok)
	}
	// Hybrid: three contacts, two slots a report.
	if _, ok := a.add(3, two[:2]); ok {
		t.Fatal("frame emitted early")
	}
	f, ok = a.add(0, []Contact{{ID: 3, Tip: true}, {ID: 7}})
	if !ok || len(f.Contacts) != 3 || f.Contacts[2].ID != 3 {
		t.Fatal("hybrid report", f, ok)
	}
	// A continuation with no scan in progress is dropped.
	if _, ok := a.add(0, two); ok {
		t.Fatal("orphan continuation emitted")
	}
}

func TestPhysicalMM(t *testing.T) {
	// 1050 in cm×10^-2 is 10.5 cm; 400 in inches×10^-2 is 4 in.
	if got := physicalMM(1050, 0x11, 0xE); math.Abs(got-105) > 1e-9 {
		t.Fatal(got)
	}
	if got := physicalMM(400, 0x13, 0xE); math.Abs(got-101.6) > 1e-9 {
		t.Fatal(got)
	}
	if physicalMM(100, 0, 0) != 0 || physicalMM(0, 0x11, 0) != 0 {
		t.Fatal("non-length units must give 0")
	}
}
