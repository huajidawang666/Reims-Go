package host

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Host-side safety checks for USB passthrough. The runtime re-checks at claim
// time; these keep the client from offering an attach that would strand the
// host without input or yank a mounted volume.

var (
	usbParent        = usbCM.NewProc("CM_Get_Parent")
	usbChild         = usbCM.NewProc("CM_Get_Child")
	usbSibling       = usbCM.NewProc("CM_Get_Sibling")
	usbIfaceListSize = usbCM.NewProc("CM_Get_Device_Interface_List_SizeW")
	usbIfaceList     = usbCM.NewProc("CM_Get_Device_Interface_ListW")
)

const (
	classKeyboard = "{4D36E96B-E325-11CE-BFC1-08002BE10318}"
	classMouse    = "{4D36E96F-E325-11CE-BFC1-08002BE10318}"
	classDisk     = "{4D36E967-E325-11CE-BFC1-08002BE10318}"
	// CM_GETIDLIST_FILTER_CLASS | CM_GETIDLIST_FILTER_PRESENT
	filterClassPresent = 0x200 | 0x100
	// USB stacks are shallow; this bounds a corrupt parent chain.
	maxDevnodeDepth = 32
)

var guidDevinterfaceDisk = windows.GUID{Data1: 0x53F56307, Data2: 0xB6BF, Data3: 0x11D0,
	Data4: [8]byte{0x94, 0xF2, 0x00, 0xA0, 0xC9, 0x1E, 0xFB, 0x8B}}

func (node usbNode) parent() (usbNode, bool) {
	var p usbNode
	rc, _, _ := usbParent.Call(uintptr(unsafe.Pointer(&p)), uintptr(node), 0)
	return p, rc == 0
}

// children lists the direct child devnodes (interfaces of a composite device).
func (node usbNode) children() []usbNode {
	var out []usbNode
	var child usbNode
	rc, _, _ := usbChild.Call(uintptr(unsafe.Pointer(&child)), uintptr(node), 0)
	for rc == 0 && len(out) < 64 {
		out = append(out, child)
		var next usbNode
		rc, _, _ = usbSibling.Call(uintptr(unsafe.Pointer(&next)), uintptr(child), 0)
		child = next
	}
	return out
}

func (node usbNode) within(ancestor usbNode) bool {
	for range maxDevnodeDepth {
		if node == ancestor {
			return true
		}
		p, ok := node.parent()
		if !ok {
			return false
		}
		node = p
	}
	return false
}

// classDevices returns present devnodes of a setup class with their IDs.
func classDevices(class string) (map[string]usbNode, error) {
	ids, err := deviceIDs(class, filterClassPresent)
	if err != nil {
		return nil, err
	}
	out := make(map[string]usbNode, len(ids))
	for _, id := range ids {
		if node, ok := locateUSBNode(id); ok {
			out[id] = node
		}
	}
	return out, nil
}

// SpareInput reports whether the host keeps at least one keyboard and one
// pointing device if the USB device with this instance ID is passed through.
// A class the device does not contain is not considered.
func SpareInput(instance string) (bool, error) {
	target, ok := locateUSBNode(instance)
	if !ok {
		return false, errors.New("USB device is no longer present")
	}
	for _, class := range []string{classKeyboard, classMouse} {
		devices, err := classDevices(class)
		if err != nil {
			return false, err
		}
		inside, outside := 0, 0
		for _, node := range devices {
			if node.within(target) {
				inside++
			} else {
				outside++
			}
		}
		if inside > 0 && outside == 0 {
			return false, nil
		}
	}
	return true, nil
}

// USBStorageMounted reports whether any disk below the USB device still has a
// mounted Windows volume. Passing such a disk through risks corrupting it.
func USBStorageMounted(instance string) (bool, error) {
	target, ok := locateUSBNode(instance)
	if !ok {
		return false, errors.New("USB device is no longer present")
	}
	disks, err := classDevices(classDisk)
	if err != nil {
		return true, err
	}
	var numbers []uint32
	for id, node := range disks {
		if !node.within(target) {
			continue
		}
		n, err := diskNumber(id)
		if err != nil {
			// Fail closed: an unreadable disk might be mounted.
			return true, err
		}
		numbers = append(numbers, n)
	}
	if len(numbers) == 0 {
		return false, nil
	}
	extents, err := indexVolumesByExtent()
	if err != nil {
		return true, err
	}
	for _, n := range numbers {
		for _, ext := range extents[n] {
			if ext.hasMountPoints || ext.multiExtent {
				return true, nil
			}
		}
	}
	return false, nil
}

// diskNumber resolves a disk devnode to its PhysicalDriveN number through
// the disk device interface.
func diskNumber(deviceID string) (uint32, error) {
	id, err := windows.UTF16PtrFromString(deviceID)
	if err != nil {
		return 0, err
	}
	var size uint32
	rc, _, _ := usbIfaceListSize.Call(uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&guidDevinterfaceDisk)),
		uintptr(unsafe.Pointer(id)), 0)
	if rc != 0 || size <= 1 || size > 1<<16 {
		return 0, errors.New("disk interface unavailable")
	}
	buf := make([]uint16, size)
	rc, _, _ = usbIfaceList.Call(uintptr(unsafe.Pointer(&guidDevinterfaceDisk)), uintptr(unsafe.Pointer(id)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(size), 0)
	paths := deviceStrings(buf)
	if rc != 0 || len(paths) == 0 {
		return 0, errors.New("disk interface unavailable")
	}
	handle, err := openDeviceMeta(paths[0], 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(handle)
	const ioctlStorageGetDeviceNumber = 0x2D1080
	var number struct {
		DeviceType      uint32
		DeviceNumber    uint32
		PartitionNumber uint32
	}
	var returned uint32
	err = windows.DeviceIoControl(handle, ioctlStorageGetDeviceNumber, nil, 0,
		(*byte)(unsafe.Pointer(&number)), uint32(unsafe.Sizeof(number)), &returned, nil)
	if err != nil {
		return 0, err
	}
	return number.DeviceNumber, nil
}
