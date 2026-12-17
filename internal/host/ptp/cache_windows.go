package ptp

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Undocumented Explorer cache, see nvaccess/nvda discussion 19841.
// Keep the pointers on the calling apartment for one transition only.
type settingsCache struct{ methods *[6]uintptr }

func (c *settingsCache) release() { syscall.SyscallN(c.methods[2], uintptr(unsafe.Pointer(c))) }

func withCache(fn func(*settingsCache) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := windows.NewLazySystemDLL("ole32.dll")
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2)
	if int32(hr) < 0 {
		return fmt.Errorf("CoInitializeEx: %#x", hr)
	}
	defer ole.NewProc("CoUninitialize").Call()
	shell := windows.GUID{Data1: 0xc2f03a33, Data2: 0x21f5, Data3: 0x47fa, Data4: [8]byte{0xb4, 0xbb, 0x15, 0x63, 0x62, 0xa2, 0xf2, 0x39}}
	provider := windows.GUID{Data1: 0x6d5140c1, Data2: 0x7436, Data3: 0x11ce, Data4: [8]byte{0x80, 0x34, 0, 0xaa, 0, 0x60, 9, 0xfa}}
	var sp, c *settingsCache
	hr, _, _ = ole.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&shell)), 0, 4, uintptr(unsafe.Pointer(&provider)), uintptr(unsafe.Pointer(&sp)))
	if hr != 0 || sp == nil {
		return fmt.Errorf("ImmersiveShell: %#x", hr)
	}
	defer sp.release()
	sid := windows.GUID{Data1: 0x53660488, Data2: 0x8855, Data3: 0x460b, Data4: [8]byte{0xa9, 0xab, 0x5c, 0xfc, 0x6b, 0x50, 0x12, 0xca}}
	iid := windows.GUID{Data1: 0x4214f6fa, Data2: 0xeb36, Data3: 0x4e2f, Data4: [8]byte{0x9c, 0xa2, 0x23, 0xfd, 0xc1, 0x83, 0x2d, 0xf7}}
	hr, _, _ = syscall.SyscallN(sp.methods[3], uintptr(unsafe.Pointer(sp)), uintptr(unsafe.Pointer(&sid)), uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&c)))
	if hr != 0 || c == nil {
		return fmt.Errorf("QueryService: %#x", hr)
	}
	defer c.release()
	return fn(c)
}

func (c *settingsCache) read(id uintptr) (uint32, error) {
	var v uint32
	hr, _, _ := syscall.SyscallN(c.methods[5], uintptr(unsafe.Pointer(c)), id, uintptr(unsafe.Pointer(&v)))
	if hr != 0 {
		return 0, fmt.Errorf("GetDWORD(%#x): %#x", id, hr)
	}
	return v, nil
}
func (c *settingsCache) notify(id uintptr) error {
	hr, _, _ := syscall.SyscallN(c.methods[3], uintptr(unsafe.Pointer(c)), id)
	if hr != 0 {
		return fmt.Errorf("OnSettingChanged(%#x): %#x", id, hr)
	}
	return nil
}
