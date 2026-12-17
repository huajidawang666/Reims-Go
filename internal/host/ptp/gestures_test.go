package ptp

import (
	"errors"
	"testing"
)

type fakeGestures struct {
	values, cache, backup [4]uint32
	fail                  int
	writes                int
}

func (f *fakeGestures) current(i int) (uint32, error)     { return f.values[i], nil }
func (f *fakeGestures) cached(i int) (uint32, error)      { return f.cache[i], nil }
func (f *fakeGestures) save(i int, v uint32) error        { f.backup[i] = v; return nil }
func (f *fakeGestures) saved(i int) (uint32, bool, error) { return f.backup[i], f.backup[i] != 0, nil }
func (f *fakeGestures) forget(i int) error                { f.backup[i] = 0; return nil }
func (f *fakeGestures) write(i int, v uint32) error       { f.writes++; f.values[i] = v; return nil }
func (f *fakeGestures) refresh(i int) error {
	if i == f.fail {
		return errors.New("Explorer unavailable")
	}
	f.cache[i] = f.values[i]
	return nil
}

func TestGestureRecovery(t *testing.T) {
	before := [4]uint32{2, 0, 1, 2}
	s := &fakeGestures{values: before, cache: before, fail: -1}
	if err := suppressGestures(s); err != nil || s.cache != [4]uint32{} || s.backup != before || s.writes != 3 {
		t.Fatal(err, s)
	}
	// A new process has only the registry journal. Preserve user edits.
	s.values[3] = 5
	before[3] = 5
	if err := restoreGestures(s); err != nil || s.values != before || s.cache != before || s.backup != [4]uint32{} {
		t.Fatal(err, s)
	}
	if err := restoreGestures(s); err != nil || s.writes != 5 {
		t.Fatal(err, s)
	}
}

func TestGestureRollback(t *testing.T) {
	before := [4]uint32{2, 2, 1, 2}
	s := &fakeGestures{values: before, cache: before, fail: 2}
	s.cache[3] = 1
	if suppressGestures(s) == nil || s.writes != 0 {
		t.Fatal("cache mismatch must prevent all writes")
	}
	s.cache = before
	if suppressGestures(s) == nil || s.values != before || s.backup != [4]uint32{0, 0, 1, 0} {
		t.Fatal(s)
	}
	s.fail = -1
	if err := restoreGestures(s); err != nil || s.backup != [4]uint32{} || s.cache != before {
		t.Fatal(err, s)
	}
}
