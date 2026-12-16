//go:build !windows

package ptp

// Reader is Windows-only.
type Reader struct{}

// Touchpads is Windows-only.
func Touchpads() ([]Caps, error) { return nil, ErrUnsupported }

// Open is Windows-only.
func Open() (*Reader, error) { return nil, ErrUnsupported }

// Frames is never called off Windows.
func (r *Reader) Frames() <-chan Frame { return nil }

// Stats is never called off Windows.
func (r *Reader) Stats() (messages, reports, frames int64) { return 0, 0, 0 }

// Close is never called off Windows.
func (r *Reader) Close() {}
