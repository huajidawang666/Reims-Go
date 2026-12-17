//go:build !windows

package packetbridge

import "net"

func gatewayNeighbor(int, [4]byte) net.HardwareAddr { return nil }
