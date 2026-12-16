package packetbridge

import (
	"bytes"
	"net"
	"strings"
	"time"
)

// Use wall time because the monotonic clock can pause during suspend.
func (h *uplinkHub) linkChanged(checked *int64) bool {
	if !h.wireless {
		return false
	}
	now := time.Now().Unix()
	elapsed := now - *checked
	if elapsed >= 0 && elapsed < 3 {
		return false
	}
	resumed := *checked != 0 && (elapsed > 10 || elapsed < 0)
	*checked = now
	network, up := wirelessNetwork(h.guid, h.index)
	if !up || resumed || (h.network != "" && network != h.network) {
		return true
	}
	h.network = network
	return false
}

func pinnedAdapter(adapters []Adapter, guid string, wireless bool) (Adapter, bool) {
	for _, a := range adapters {
		if strings.EqualFold(a.GUID, guid) && a.Status == "Up" && a.Wireless == wireless {
			return a, true
		}
	}
	return Adapter{}, false
}

// Only the capture reader reopens handles. A failed reopen must not put the
// reader back to sleep on the old event. Keep the guest socket connected.
func (h *uplinkHub) recoverLink() bool {
	for delay := time.Second; ; delay = min(5*time.Second, 2*delay) {
		select {
		case <-h.ctx.Done():
			return false
		case <-time.After(delay):
		}
		adapters, err := ListAdapters(h.ctx)
		if err != nil {
			continue
		}
		a, ok := pinnedAdapter(adapters, h.guid, h.wireless)
		if !ok {
			continue
		}
		iface, _, err := resolveAdapter(a.GUID, a.Index, &a.Wireless)
		// The capture handle reopens its original NPF device, so the pinned
		// adapter must still resolve to it (physical or Hyper-V vEthernet).
		if err != nil || !strings.EqualFold(iface.captureGUID, h.captureGUID) {
			continue
		}
		var network string
		if h.wireless {
			network, ok = wirelessNetwork(a.GUID, a.Index)
			if !ok {
				continue
			}
		}
		if h.capture.reopen() == nil {
			h.updateLink(iface.Interface, a.Index, network)
			return true
		}
	}
}

func (h *uplinkHub) updateLink(iface *net.Interface, index int, network string) {
	h.linkMu.Lock()
	defer h.linkMu.Unlock()
	h.host = newHostLink(iface)
	h.index = index
	if !bytes.Equal(h.hostMAC, iface.HardwareAddr) || h.network != network {
		h.hostMAC = append(net.HardwareAddr(nil), iface.HardwareAddr...)
		for _, b := range h.snapshotBridges() {
			b.translator = newTranslator(b.translator.guest, h.hostMAC, h.wireless)
		}
	}
	h.network = network
}
