package packetbridge

import (
	"bytes"
	"net"
	"testing"
	"time"
)

func TestGatewayRetry(t *testing.T) {
	h, b := testHostHub(t, true)
	tr := b.translator
	mac := mustMAC(t, "02:00:00:00:00:01")
	ip := []byte{192, 0, 2, 1}
	src := []byte{192, 0, 2, 20}
	f := buildARPFrame(bytes.Repeat([]byte{255}, 6), tr.guest, tr.guest, src, nil, ip, 1)
	original := bytes.Clone(f)
	lookups := 0
	lookup := func(index int, target [4]byte) net.HardwareAddr {
		lookups++
		if index == 18 && target == [4]byte(ip) {
			return mac
		}
		return nil
	}
	now := time.Now()
	send := func(delay time.Duration) []byte { return tr.gatewayReply(f, 18, now.Add(delay), lookup) }
	if send(0) != nil || send(time.Millisecond) != nil || lookups != 0 {
		t.Fatal("premature response")
	}
	got := send(time.Second)
	want := buildARPFrame(tr.guest, mac, mac, ip, tr.guest, src, 2)
	if len(got) != 60 || !bytes.Equal(got[:42], want) || !bytes.Equal(f, original) {
		t.Fatal("bad gateway reply")
	}
	tr.learn(src)
	tr.inbound(buildARPFrame(h.hostMAC, mac, mac, ip, h.hostMAC, src, 2))
	if send(2*time.Second) != nil || send(10*time.Second) != nil || lookups != 1 {
		t.Fatal("did not reset after reply or expiry")
	}
	f[41] = 7
	if send(11*time.Second) != nil || send(12*time.Second) != nil || lookups != 2 {
		t.Fatal("other target")
	}
	f[41] = 1
	clear(f[28:32])
	if send(13*time.Second) != nil || send(14*time.Second) != nil || lookups != 2 {
		t.Fatal("ARP probe")
	}
	copy(f, original)
	tr.translateMAC = false
	if send(15*time.Second) != nil || send(16*time.Second) != nil || lookups != 2 {
		t.Fatal("wired")
	}
}
