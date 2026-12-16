package console

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type USBClaim struct {
	Instance, Kind, Token, Owner string
	Available, Offline, Spare    bool
}

type usbReport struct {
	Capability string
	Devices    []USBClaim
}

func usbID(instance string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(instance)))
	return fmt.Sprintf("reims-usb-%x", sum[:12])
}

// Owner is "self" only for a managed device on this QMP endpoint. The
// runtime keeps it pending until DEVICE_DELETED and arbitrates across VMs.
func (d USBClaim) CanAttach(kind string) bool {
	if d.Instance == "" || d.Kind != kind || d.Token == "" || !d.Available || d.Owner != "" {
		return false
	}
	switch kind {
	case "storage":
		return d.Offline
	case "input":
		return d.Spare
	case "radio":
		return true
	}
	return false
}

func (m *Manager) USB(ctx context.Context, dir, action, instance, kind, token string) ([]USBClaim, error) {
	var report usbReport
	err := m.withCancelableConn(ctx, dir, func(conn qmpSession) error {
		raw, err := conn.Query("query-reims-usb", nil)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &report); err != nil {
			return err
		}
		if report.Capability != "usb-host-win32-v1" {
			return errors.New("usb-host-win32-v1 unavailable")
		}
		if action == "list" {
			return nil
		}
		for _, d := range report.Devices {
			if !strings.EqualFold(d.Instance, instance) || token == "" || token != d.Token {
				continue
			}
			id := usbID(d.Instance)
			if action == "release" && d.Owner == "self" {
				return conn.Execute("device_del", map[string]any{"id": id})
			}
			if action == "attach" && d.CanAttach(kind) {
				return conn.Execute("device_add", map[string]any{
					"id": id, "driver": "usb-host", "host-instance": d.Instance, "claim-token": d.Token,
				})
			}
		}
		return errors.New("USB device unavailable")
	})
	return report.Devices, err
}
