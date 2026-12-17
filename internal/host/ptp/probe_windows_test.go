package ptp

import (
	"os"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Optional read-only check for host HW and undocumented Explorer cache IDs.
func TestReadOnlyGestureProbe(t *testing.T) {
	if os.Getenv("REIMS_TEST_GESTURE_PROBE") != "1" {
		t.Skip("requires a Windows precision touchpad and Explorer")
	}
	pads, err := Touchpads()
	if err != nil || len(pads) == 0 {
		t.Fatalf("touchpads: %v, %v", len(pads), err)
	}
	p := pads[0]
	t.Logf("surface %.1f x %.1f mm, %d contacts", p.WidthMM, p.HeightMM, p.MaxContacts)
	if p.WidthMM <= 0 || p.HeightMM <= 0 || p.MaxContacts < 3 {
		t.Fatal("ineligible surface")
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, padKey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	err = withCache(func(c *settingsCache) error {
		s := explorerStore{k: k, cache: c}
		for i, name := range gestures {
			v, e := s.current(i)
			if e != nil {
				return e
			}
			got, e := s.cached(i)
			if e != nil {
				return e
			}
			t.Logf("%s registry=%d cache=%d", name, v, got)
			if got != v {
				t.Error("Explorer cache mismatch")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
