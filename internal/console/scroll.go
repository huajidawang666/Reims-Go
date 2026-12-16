package console

import (
	"context"
	"encoding/json"

	"github.com/Nwflower/reims-go/internal/qmp"
)

func scrollCommands(raw json.RawMessage) (fine, contacts bool) {
	var commands []struct{ Name string }
	if json.Unmarshal(raw, &commands) != nil {
		return false, false
	}
	for _, cmd := range commands {
		switch cmd.Name {
		case "reims-scroll-v1":
			fine = true
		case "magic-trackpad-hid-v1":
			contacts = true
		}
	}
	return fine, contacts
}

// Probe once per viewer session. A contacts endpoint alone does not imply
// that the host has acquired a matching raw digitizer.
func (m *Manager) ScrollCapabilities(ctx context.Context, dir string) (fine, contacts bool) {
	err := m.withCancelableConn(ctx, dir, func(conn qmpSession) error {
		raw, err := conn.Query("query-commands", nil)
		if err == nil {
			fine, contacts = scrollCommands(raw)
		}
		return err
	})
	if err != nil {
		return false, false
	}
	return fine, contacts
}

// Units are signed 1/120 detents, positive right/down. Preserve Windows'
// inertial updates and let the receiver delimit phases by idle time.
func (m *Manager) FineScroll(ctx context.Context, dir string, x, y, width, height, delta int, horizontal bool) error {
	return m.withCancelableConn(ctx, dir, func(conn qmpSession) error {
		if err := qmp.MouseMove(conn, x, y, width, height); err != nil {
			return err
		}
		return conn.Execute("reims-scroll-v1", map[string]any{"delta": delta, "horizontal": horizontal})
	})
}
