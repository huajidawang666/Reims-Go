package packetbridge

import (
	"bytes"
	"net"
	"testing"
)

func TestReconnectPinsWirelessAdapter(t *testing.T) {
	adapters := []Adapter{
		{GUID: "other", Index: 2, Status: "Up", Wireless: true},
		{GUID: "wifi", Index: 5, Status: "Disconnected", Wireless: true},
	}
	if _, ok := pinnedAdapter(adapters, "wifi", true); ok {
		t.Fatal("selected another adapter")
	}
	adapters[1].Status = "Up"
	if a, ok := pinnedAdapter(adapters, "WIFI", true); !ok || a.Index != 5 {
		t.Fatal("did not follow GUID")
	}
	if _, ok := pinnedAdapter(adapters, "wifi", false); ok {
		t.Fatal("medium changed")
	}
}

func TestRoamingRefreshesTranslator(t *testing.T) {
	guest := net.HardwareAddr{2, 1, 2, 3, 4, 5}
	b := &Bridge{translator: newTranslator(guest, nil, true)}
	h := &uplinkHub{wireless: true, bridges: map[*Bridge]bool{b: true}}
	iface := &net.Interface{HardwareAddr: net.HardwareAddr{2, 6, 7, 8, 9, 10}}
	h.updateLink(iface, 7, "new")
	if h.index != 7 || !bytes.Equal(b.translator.host, iface.HardwareAddr) || !bytes.Equal(b.translator.guest, guest) {
		t.Fatal("wrong MAC after roam")
	}
	first := b.translator
	h.updateLink(iface, 8, "new")
	if b.translator != first {
		t.Fatal("same-network recovery discarded guest addresses")
	}
}
