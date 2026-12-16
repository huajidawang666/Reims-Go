package host

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	usbCM       = windows.NewLazySystemDLL("cfgmgr32.dll")
	usbListSize = usbCM.NewProc("CM_Get_Device_ID_List_SizeW")
	usbList     = usbCM.NewProc("CM_Get_Device_ID_ListW")
	usbLocate   = usbCM.NewProc("CM_Locate_DevNodeW")
	usbProperty = usbCM.NewProc("CM_Get_DevNode_Registry_PropertyW")
)

// USBDevices enumerates present devnodes only. Re-read on every action since
// disconnects can invalidate a node between listing and property lookup.
func USBDevices() ([]USBDevice, error) {
	ids, err := presentDeviceIDs("USB")
	if err != nil {
		return nil, err
	}
	var devices []USBDevice
	for _, id := range ids {
		node, ok := locateUSBNode(id)
		if !ok {
			continue
		}
		name := node.text(13) // CM_DRP_FRIENDLYNAME
		if name == "" {
			name = node.text(1)
		}
		port := node.text(36) // CM_DRP_LOCATION_PATHS
		if port == "" {
			port = node.text(14)
		}
		var caps, typ uint32
		size := uint32(4)
		rc, _, _ := usbProperty.Call(uintptr(node), 16, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&caps)), uintptr(unsafe.Pointer(&size)), 0)
		unique := rc == 0 && typ == windows.REG_DWORD && caps&0x10 != 0
		var ifaces []usbInterface
		for _, child := range node.children() {
			ifaces = append(ifaces, usbInterface{Class: child.text(8), Service: child.text(5)})
		}
		if d, ok := usbDevice(id, node.text(8), node.text(5), name, port, unique, ifaces); ok {
			devices = append(devices, d)
		}
	}
	return devices, nil
}

func presentDeviceIDs(bus string) ([]string, error) {
	return deviceIDs(bus, 0x101) // CM_GETIDLIST_FILTER_ENUMERATOR | PRESENT
}

func deviceIDs(filterText string, flags uintptr) ([]string, error) {
	filter, err := windows.UTF16PtrFromString(filterText)
	if err != nil {
		return nil, err
	}
	for range 3 {
		var size uint32
		rc, _, _ := usbListSize.Call(uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(filter)), flags)
		if rc != 0 || size == 0 || size > 1<<22 {
			break
		}
		buf := make([]uint16, size)
		rc, _, _ = usbList.Call(uintptr(unsafe.Pointer(filter)), uintptr(unsafe.Pointer(&buf[0])), uintptr(size), flags)
		if rc == 0x1a { // CR_BUFFER_SMALL
			continue
		}
		if rc == 0 {
			return deviceStrings(buf), nil
		}
		break
	}
	return nil, errors.New("CfgMgr32 device enumeration failed")
}

type usbNode uint32

func locateUSBNode(id string) (usbNode, bool) {
	p, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return 0, false
	}
	var node usbNode
	rc, _, _ := usbLocate.Call(uintptr(unsafe.Pointer(&node)), uintptr(unsafe.Pointer(p)), 0)
	return node, rc == 0
}

func deviceStrings(buf []uint16) []string {
	var result []string
	for len(buf) > 0 && buf[0] != 0 {
		i := 0
		for i < len(buf) && buf[i] != 0 {
			i++
		}
		if i == len(buf) {
			break
		}
		result = append(result, windows.UTF16ToString(buf[:i]))
		buf = buf[i+1:]
	}
	return result
}

func (node usbNode) strings(key uintptr) []string {
	buf := make([]uint16, 4096)
	size := uint32(2 * len(buf))
	var typ uint32
	rc, _, _ := usbProperty.Call(uintptr(node), key, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0)
	if rc != 0 || (typ != windows.REG_SZ && typ != windows.REG_MULTI_SZ) {
		return nil
	}
	return deviceStrings(buf)
}

func (node usbNode) text(key uintptr) string {
	if values := node.strings(key); len(values) > 0 {
		return values[0]
	}
	return ""
}
