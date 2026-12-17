//go:build !windows

package ptp

type GestureGuard struct{}

func (*GestureGuard) Set(active bool) error {
	if active {
		return ErrUnsupported
	}
	return nil
}
