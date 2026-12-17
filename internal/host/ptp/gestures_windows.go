package ptp

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const padKey = `Software\Microsoft\Windows\CurrentVersion\PrecisionTouchPad`
const backupPrefix = "ReimsGestureBackupV1_"

type explorerStore struct {
	k     registry.Key
	cache *settingsCache
}

func (s explorerStore) current(i int) (uint32, error) {
	v, t, e := s.k.GetIntegerValue(gestures[i])
	if e != nil {
		return 0, e
	}
	if t != registry.DWORD {
		return 0, ErrUnsupported
	}
	return uint32(v), nil
}
func (s explorerStore) save(i int, v uint32) error {
	return s.k.SetDWordValue(backupPrefix+gestures[i], v)
}
func (s explorerStore) saved(i int) (uint32, bool, error) {
	v, t, e := s.k.GetIntegerValue(backupPrefix + gestures[i])
	if errors.Is(e, registry.ErrNotExist) {
		return 0, false, nil
	}
	if e != nil {
		return 0, false, e
	}
	if t != registry.DWORD || v == 0 {
		return 0, false, ErrUnsupported
	}
	return uint32(v), true, nil
}
func (s explorerStore) forget(i int) error           { return s.k.DeleteValue(backupPrefix + gestures[i]) }
func (s explorerStore) write(i int, v uint32) error  { return s.k.SetDWordValue(gestures[i], v) }
func (s explorerStore) cached(i int) (uint32, error) { return s.cache.read(uintptr(15 + i)) }
func (s explorerStore) refresh(i int) error {
	if s.cache == nil {
		return ErrUnsupported
	}
	return s.cache.notify(uintptr(15 + i))
}

// GestureGuard owns a session-wide lease while Explorer gestures are muted.
// The kernel drops it on process death, allowing next-start recovery.
type GestureGuard struct{ lease windows.Handle }

func (g *GestureGuard) Set(active bool) error {
	if g.lease != 0 && active {
		return nil
	}
	if g.lease == 0 {
		name, _ := windows.UTF16PtrFromString("Local\\ReimsPrecisionTouchpadGesturesV1")
		h, err := windows.CreateMutex(nil, false, name)
		if err != nil {
			if h != 0 {
				windows.CloseHandle(h)
			}
			if !active && errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
				return nil
			}
			return err
		}
		g.lease = h
	}
	err := changeGestures(active)
	if err != nil || !active {
		windows.CloseHandle(g.lease)
		g.lease = 0
	}
	return err
}

func changeGestures(active bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, padKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if !active && errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	s := explorerStore{k: k}
	pending := false
	for i := range gestures {
		_, exists, e := s.saved(i)
		if e != nil {
			return e
		}
		pending = pending || exists
	}
	if !pending && !active {
		return nil
	}
	err = withCache(func(c *settingsCache) error {
		s.cache = c
		if pending {
			if e := restoreGestures(s); e != nil {
				return e
			}
		}
		if active {
			return suppressGestures(s)
		}
		return nil
	})
	// Even if Explorer is down, restore the registry now. Keep the journal
	// until a later recovery confirms the cache was refreshed.
	if err != nil && s.cache == nil && pending {
		return errors.Join(fmt.Errorf("Explorer unavailable: %w", err), restoreGestures(s))
	}
	return err
}
