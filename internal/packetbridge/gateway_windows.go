package packetbridge

import (
	"encoding/binary"
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

// MIB_IPNET_ROW2 from netioapi.h. Read only, never force a neighbor probe.
type gatewayNeighborRow struct {
	address       windows.RawSockaddrInet
	index         uint32
	luid          uint64
	mac           [32]byte
	length, state uint32
	flags         byte
	_             [3]byte
	lastReachable uint32
}

var getGatewayNeighbor = iphlpapiDLL.NewProc("GetIpNetEntry2")

func gatewayNeighbor(index int, target [4]byte) net.HardwareAddr {
	var table *windows.MibIpForwardTable2
	if index <= 0 || windows.GetIpForwardTable2(windows.AF_INET, &table) != nil || table == nil {
		return nil
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	for _, route := range table.Rows() {
		if route.InterfaceIndex != uint32(index) || route.DestinationPrefix.PrefixLength != 0 ||
			route.NextHop.Family != windows.AF_INET || route.NextHop.Data[0] != binary.LittleEndian.Uint32(target[:]) ||
			route.ValidLifetime == 0 || route.Loopback != 0 {
			continue
		}
		row := gatewayNeighborRow{address: route.NextHop, index: route.InterfaceIndex, luid: route.InterfaceLuid}
		status, _, _ := getGatewayNeighbor.Call(uintptr(unsafe.Pointer(&row)))
		const reachable, permanent = 5, 6
		if status == 0 && row.length == 6 && row.flags&2 == 0 && (row.state == reachable || row.state == permanent) {
			return net.HardwareAddr(row.mac[:6])
		}
	}
	return nil
}
