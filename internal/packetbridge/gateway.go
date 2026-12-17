package packetbridge

import (
	"bytes"
	"net"
	"time"
)

type gatewayProbe struct {
	source, target [4]byte
	at             time.Time
}

// Some Wi-Fi uplinks never return the gateway ARP reply for a second IP
// sharing the station MAC. Keep forwarding real requests, and answer only
// retries for a confirmed default gateway on this same interface.
func (t *translator) gatewayReply(f []byte, index int, now time.Time, lookup func(int, [4]byte) net.HardwareAddr) []byte {
	if !t.translateMAC || index <= 0 || !validARP(f) || f[21] != 1 ||
		!bytes.Equal(f[:6], []byte{255, 255, 255, 255, 255, 255}) ||
		!bytes.Equal(f[6:12], t.guest) || !bytes.Equal(f[22:28], t.guest) {
		return nil
	}
	src, dst := [4]byte(f[28:32]), [4]byte(f[38:42])
	if src == dst || !net.IP(src[:]).IsGlobalUnicast() || !net.IP(dst[:]).IsGlobalUnicast() {
		return nil
	}
	t.mu.Lock()
	prev := t.gatewayProbe
	elapsed := now.Sub(prev.at)
	same := prev.source == src && prev.target == dst
	if same && elapsed >= 0 && elapsed < 250*time.Millisecond {
		t.mu.Unlock()
		return nil
	}
	t.gatewayProbe = gatewayProbe{src, dst, now}
	t.mu.Unlock()
	if !same || elapsed < 0 || elapsed > 5*time.Second {
		return nil
	}
	mac := lookup(index, dst)
	if len(mac) != 6 || mac[0]&1 != 0 || bytes.Equal(mac, make([]byte, 6)) || bytes.Equal(mac, t.guest) || bytes.Equal(mac, t.host) {
		return nil
	}
	reply := make([]byte, 60)
	copy(reply[:6], t.guest)
	copy(reply[6:12], mac)
	copy(reply[12:21], f[12:21])
	reply[21] = 2
	copy(reply[22:28], mac)
	copy(reply[28:32], dst[:])
	copy(reply[32:38], t.guest)
	copy(reply[38:42], src[:])
	return reply
}
