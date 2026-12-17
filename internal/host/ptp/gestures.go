package ptp

import (
	"errors"
	"fmt"
)

var gestures = [...]string{"ThreeFingerTapEnabled", "FourFingerTapEnabled", "ThreeFingerSlideEnabled", "FourFingerSlideEnabled"}

type gestureStore interface {
	current(int) (uint32, error)
	save(int, uint32) error
	saved(int) (uint32, bool, error)
	forget(int) error
	write(int, uint32) error
	cached(int) (uint32, error)
	refresh(int) error
}

func syncGesture(s gestureStore, i int, want uint32) error {
	if err := s.refresh(i); err != nil {
		return err
	}
	v, err := s.cached(i)
	if err != nil {
		return err
	}
	if v != want {
		return fmt.Errorf("unexpected Explorer value for %s", gestures[i])
	}
	return nil
}

// Journal each changed value before writing it. Never guess an ID by
// searching for its value: several settings usually have the same value.
func suppressGestures(s gestureStore) (err error) {
	var before [len(gestures)]uint32
	for i, name := range gestures {
		v, e := s.current(i)
		if e != nil {
			return e
		}
		cached, e := s.cached(i)
		if e != nil {
			return e
		}
		if v != cached {
			return fmt.Errorf("Explorer cache mismatch for %s", name)
		}
		before[i] = v
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, restoreGestures(s))
		}
	}()
	for i, v := range before {
		if v == 0 {
			continue
		}
		if err = s.save(i, v); err != nil {
			return err
		}
		now, e := s.current(i)
		if e != nil {
			return e
		}
		if now != v {
			// We never wrote this setting. In particular, a newly chosen
			// zero belongs to the user and must not be rolled back.
			return errors.Join(fmt.Errorf("%s changed during takeover", gestures[i]), s.forget(i))
		}
		if err = s.write(i, 0); err != nil {
			return err
		}
		if err = syncGesture(s, i, 0); err != nil {
			return err
		}
	}
	return nil
}

func restoreGestures(s gestureStore) error {
	var err error
	for i := range gestures {
		err = errors.Join(err, restoreGesture(s, i))
	}
	return err
}

func restoreGesture(s gestureStore, i int) error {
	v, ok, err := s.saved(i)
	if err != nil || !ok {
		return err
	}
	now, err := s.current(i)
	if err != nil {
		return err
	}
	// Keep a new selection made through Settings while the VM was active.
	if now == 0 {
		if err = s.write(i, v); err != nil {
			return err
		}
		now = v
	}
	if err = syncGesture(s, i, now); err != nil {
		return err
	}
	return s.forget(i)
}
