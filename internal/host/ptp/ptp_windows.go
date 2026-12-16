//go:build windows

package ptp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                     = windows.NewLazySystemDLL("user32.dll")
	hidDLL                     = windows.NewLazySystemDLL("hid.dll")
	procRegisterClassExW       = user32.NewProc("RegisterClassExW")
	procCreateWindowExW        = user32.NewProc("CreateWindowExW")
	procDestroyWindow          = user32.NewProc("DestroyWindow")
	procDefWindowProcW         = user32.NewProc("DefWindowProcW")
	procGetMessageW            = user32.NewProc("GetMessageW")
	procDispatchMessageW       = user32.NewProc("DispatchMessageW")
	procPostThreadMessageW     = user32.NewProc("PostThreadMessageW")
	procRegisterRawInput       = user32.NewProc("RegisterRawInputDevices")
	procGetRawInputData        = user32.NewProc("GetRawInputData")
	procGetRawInputDeviceInfoW = user32.NewProc("GetRawInputDeviceInfoW")
	procGetRawInputDeviceList  = user32.NewProc("GetRawInputDeviceList")
	procHidPGetCaps            = hidDLL.NewProc("HidP_GetCaps")
	procHidPGetValueCaps       = hidDLL.NewProc("HidP_GetValueCaps")
	procHidPGetUsageValue      = hidDLL.NewProc("HidP_GetUsageValue")
	procHidPGetUsages          = hidDLL.NewProc("HidP_GetUsages")

	// One reader at a time: the window procedure finds it here.
	active     atomic.Pointer[Reader]
	wndProc    = sync.OnceValue(func() uintptr { return syscall.NewCallback(windowProc) })
	classOnce  sync.Once
	classErr   error
	className  = windows.StringToUTF16Ptr("ReimsGoPrecisionTouchpad")
	errRunning = errors.New("a touchpad reader is already open")
)

const (
	wmInput          = 0x00FF
	wmQuit           = 0x0012
	ridInput         = 0x10000003
	ridiPreparsed    = 0x20000005
	ridiDeviceName   = 0x20000007
	ridevInputSink   = 0x00000100
	ridevRemove      = 0x00000001
	rimTypeHID       = 2
	rawHeaderSize    = 24 // RAWINPUTHEADER on 64-bit Windows
	hidpInput        = 0
	hidpSuccess      = 0x00110000
	valueCapsSize    = 72 // HIDP_VALUE_CAPS
	pageGeneric      = 0x01
	pageDigitizer    = 0x0D
	usageTouchpad    = 0x05
	usageX           = 0x30
	usageY           = 0x31
	usageTipSwitch   = 0x42
	usageContactID   = 0x51
	usageContactCnt  = 0x54
	hwndMessage      = ^uintptr(2) // HWND_MESSAGE, (HWND)-3
	frameQueueLength = 64
)

type rawInputDevice struct {
	UsagePage, Usage uint16
	Flags            uint32
	Target           uintptr
}

// registrations are the HID (page, usage) pairs the reader asks Raw Input
// for: precision touchpads. Tests add the mouse to check the message path.
var registrations = [][2]uint16{{pageDigitizer, usageTouchpad}}

type hidpCaps struct {
	Usage, UsagePage                                           uint16
	InputReportByteLength, OutputReportLen, FeatureReportLen   uint16
	Reserved                                                   [17]uint16
	NumberLinkCollectionNodes                                  uint16
	NumberInputButtonCaps, NumberInputValueCaps, InputIndices  uint16
	NumberOutputButtonCaps, NumberOutputValueCaps, OutIndices  uint16
	NumberFeatureButtonCaps, NumberFeatureValueCaps, FeatIndex uint16
}

type valueCap struct {
	page, usage, link uint16
	min, max          int32
	physMax           int32
	units, unitsExp   uint32
}

type finger struct {
	link       uint16
	x, y       valueCap
	hasContact bool
}

type device struct {
	name     string
	pre      []byte
	fingers  []finger
	count    *valueCap
	caps     Caps
	assemble assembler
}

// Reader delivers frames from every precision touchpad on the host, also
// while another window has focus (RIDEV_INPUTSINK).
type Reader struct {
	frames   chan Frame
	start    time.Time
	threadID uint32
	done     chan struct{}
	mu       sync.Mutex
	devices  map[uintptr]*device
	stats    struct{ messages, reports, frames atomic.Int64 }
}

// Stats counts WM_INPUT messages, HID reports and assembled frames so far,
// to tell a silent touchpad from reports that never decode.
func (r *Reader) Stats() (messages, reports, frames int64) {
	return r.stats.messages.Load(), r.stats.reports.Load(), r.stats.frames.Load()
}

// Touchpads lists the host's precision touchpads and their layouts without
// opening a reader.
func Touchpads() ([]Caps, error) {
	var n uint32
	if r, _, err := procGetRawInputDeviceList.Call(0, uintptr(unsafe.Pointer(&n)), 16); int32(r) == -1 {
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	list := make([]byte, 16*n)
	r, _, err := procGetRawInputDeviceList.Call(uintptr(unsafe.Pointer(&list[0])), uintptr(unsafe.Pointer(&n)), 16)
	if int32(r) == -1 {
		return nil, err
	}
	var out []Caps
	for i := 0; i < int(r); i++ {
		h := uintptr(binary.LittleEndian.Uint64(list[16*i:]))
		if binary.LittleEndian.Uint32(list[16*i+8:]) != rimTypeHID {
			continue
		}
		if d, err := openDevice(h); err == nil {
			out = append(out, d.caps)
		}
	}
	return out, nil
}

// Open starts reading touch frames. Close it when done.
func Open() (*Reader, error) {
	r := &Reader{
		frames:  make(chan Frame, frameQueueLength),
		start:   time.Now(),
		done:    make(chan struct{}),
		devices: make(map[uintptr]*device),
	}
	if !active.CompareAndSwap(nil, r) {
		return nil, errRunning
	}
	ready := make(chan error, 1)
	go r.run(ready)
	if err := <-ready; err != nil {
		<-r.done
		active.CompareAndSwap(r, nil)
		return nil, err
	}
	return r, nil
}

// Frames delivers frames; a full queue drops the newest.
func (r *Reader) Frames() <-chan Frame { return r.frames }

// Close stops the reader and closes Frames.
func (r *Reader) Close() {
	procPostThreadMessageW.Call(uintptr(r.threadID), wmQuit, 0, 0)
	<-r.done
}

func (r *Reader) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(r.done)
	defer close(r.frames)
	defer active.CompareAndSwap(r, nil)
	r.threadID = windows.GetCurrentThreadId()
	classOnce.Do(func() {
		type wndClassEx struct {
			Size, Style                        uint32
			WndProc                            uintptr
			ClsExtra, WndExtra                 int32
			Instance, Icon, Cursor, Background uintptr
			MenuName, ClassName                *uint16
			IconSm                             uintptr
		}
		wc := wndClassEx{WndProc: wndProc(), ClassName: className}
		wc.Size = uint32(unsafe.Sizeof(wc))
		if a, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); a == 0 {
			classErr = err
		}
	})
	if classErr != nil {
		ready <- classErr
		return
	}
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
	if hwnd == 0 {
		ready <- err
		return
	}
	defer procDestroyWindow.Call(hwnd)
	rids := make([]rawInputDevice, 0, len(registrations))
	for _, u := range registrations {
		rids = append(rids, rawInputDevice{UsagePage: u[0], Usage: u[1], Flags: ridevInputSink, Target: hwnd})
	}
	if ok, _, err := procRegisterRawInput.Call(uintptr(unsafe.Pointer(&rids[0])), uintptr(len(rids)), unsafe.Sizeof(rids[0])); ok == 0 {
		ready <- err
		return
	}
	defer func() {
		for i := range rids {
			rids[i].Flags, rids[i].Target = ridevRemove, 0
		}
		procRegisterRawInput.Call(uintptr(unsafe.Pointer(&rids[0])), uintptr(len(rids)), unsafe.Sizeof(rids[0]))
	}()
	ready <- nil
	var msg [48]byte // MSG
	for {
		if got, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0); int32(got) <= 0 {
			return
		}
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg[0])))
	}
}

func windowProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if msg == wmInput {
		if r := active.Load(); r != nil {
			r.input(lParam)
		}
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (r *Reader) input(handle uintptr) {
	r.stats.messages.Add(1)
	var size uint32
	procGetRawInputData.Call(handle, ridInput, 0, uintptr(unsafe.Pointer(&size)), rawHeaderSize)
	if size < rawHeaderSize+8 {
		return
	}
	buf := make([]byte, size)
	if got, _, _ := procGetRawInputData.Call(handle, ridInput, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), rawHeaderSize); int32(got) <= 0 {
		return
	}
	if binary.LittleEndian.Uint32(buf) != rimTypeHID {
		return
	}
	dev := uintptr(binary.LittleEndian.Uint64(buf[8:]))
	sizeHid := int(binary.LittleEndian.Uint32(buf[rawHeaderSize:]))
	count := int(binary.LittleEndian.Uint32(buf[rawHeaderSize+4:]))
	data := buf[rawHeaderSize+8:]
	if sizeHid == 0 || len(data) < sizeHid*count {
		return
	}
	r.mu.Lock()
	d := r.devices[dev]
	if d == nil {
		var err error
		if d, err = openDevice(dev); err != nil {
			r.mu.Unlock()
			return
		}
		r.devices[dev] = d
	}
	r.mu.Unlock()
	r.stats.reports.Add(int64(count))
	for i := 0; i < count; i++ {
		if f, ok := d.decode(data[i*sizeHid : (i+1)*sizeHid]); ok {
			f.Device, f.At = d.name, time.Since(r.start)
			r.stats.frames.Add(1)
			select {
			case r.frames <- f:
			default:
			}
		}
	}
}

func openDevice(h uintptr) (*device, error) {
	var n uint32
	procGetRawInputDeviceInfoW.Call(h, ridiPreparsed, 0, uintptr(unsafe.Pointer(&n)))
	if n == 0 {
		return nil, errors.New("no preparsed data")
	}
	d := &device{pre: make([]byte, n)}
	if got, _, _ := procGetRawInputDeviceInfoW.Call(h, ridiPreparsed, uintptr(unsafe.Pointer(&d.pre[0])), uintptr(unsafe.Pointer(&n))); int32(got) <= 0 {
		return nil, errors.New("read preparsed data")
	}
	var chars uint32
	procGetRawInputDeviceInfoW.Call(h, ridiDeviceName, 0, uintptr(unsafe.Pointer(&chars)))
	if chars > 0 {
		name := make([]uint16, chars)
		procGetRawInputDeviceInfoW.Call(h, ridiDeviceName, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&chars)))
		d.name = windows.UTF16ToString(name)
	}
	var caps hidpCaps
	if st, _, _ := procHidPGetCaps.Call(uintptr(unsafe.Pointer(&d.pre[0])), uintptr(unsafe.Pointer(&caps))); st != hidpSuccess {
		return nil, fmt.Errorf("HidP_GetCaps: %#x", st)
	}
	if caps.UsagePage != pageDigitizer || caps.Usage != usageTouchpad || caps.NumberInputValueCaps == 0 {
		return nil, errors.New("not a precision touchpad")
	}
	nv := caps.NumberInputValueCaps
	raw := make([]byte, valueCapsSize*int(nv))
	if st, _, _ := procHidPGetValueCaps.Call(hidpInput, uintptr(unsafe.Pointer(&raw[0])), uintptr(unsafe.Pointer(&nv)), uintptr(unsafe.Pointer(&d.pre[0]))); st != hidpSuccess {
		return nil, fmt.Errorf("HidP_GetValueCaps: %#x", st)
	}
	byLink := map[uint16]*finger{}
	var links []uint16
	for i := 0; i < int(nv); i++ {
		c := parseValueCap(raw[i*valueCapsSize : (i+1)*valueCapsSize])
		if c.page == pageDigitizer && c.usage == usageContactCnt {
			cc := c
			d.count = &cc
			continue
		}
		f := byLink[c.link]
		if f == nil {
			f = &finger{link: c.link}
			byLink[c.link] = f
			links = append(links, c.link)
		}
		switch {
		case c.page == pageGeneric && c.usage == usageX:
			f.x = c
		case c.page == pageGeneric && c.usage == usageY:
			f.y = c
		case c.page == pageDigitizer && c.usage == usageContactID:
			f.hasContact = true
		}
	}
	for _, l := range links {
		if f := byLink[l]; f.hasContact && f.x.max > f.x.min && f.y.max > f.y.min {
			d.fingers = append(d.fingers, *f)
		}
	}
	if len(d.fingers) == 0 {
		return nil, errors.New("no finger collections")
	}
	x, y := d.fingers[0].x, d.fingers[0].y
	d.caps = Caps{Device: d.name, MaxContacts: len(d.fingers),
		WidthMM: physicalMM(x.physMax, x.units, x.unitsExp), HeightMM: physicalMM(y.physMax, y.units, y.unitsExp)}
	return d, nil
}

func parseValueCap(b []byte) valueCap {
	le := binary.LittleEndian
	c := valueCap{
		page:     le.Uint16(b[0:]),
		link:     le.Uint16(b[6:]),
		units:    le.Uint32(b[36:]),
		unitsExp: le.Uint32(b[32:]),
		min:      int32(le.Uint32(b[40:])),
		max:      int32(le.Uint32(b[44:])),
		physMax:  int32(le.Uint32(b[52:])),
		usage:    le.Uint16(b[56:]), // NotRange.Usage, or Range.UsageMin
	}
	return c
}

func (d *device) value(page, link, usage uint16, report []byte) (uint32, bool) {
	var v uint32
	st, _, _ := procHidPGetUsageValue.Call(hidpInput, uintptr(page), uintptr(link), uintptr(usage),
		uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&d.pre[0])), uintptr(unsafe.Pointer(&report[0])), uintptr(len(report)))
	return v, st == hidpSuccess
}

func (d *device) tip(link uint16, report []byte) bool {
	var list [16]uint16
	n := uint32(len(list))
	st, _, _ := procHidPGetUsages.Call(hidpInput, pageDigitizer, uintptr(link), uintptr(unsafe.Pointer(&list[0])),
		uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&d.pre[0])), uintptr(unsafe.Pointer(&report[0])), uintptr(len(report)))
	if st != hidpSuccess {
		return false
	}
	for _, u := range list[:n] {
		if u == usageTipSwitch {
			return true
		}
	}
	return false
}

func (d *device) decode(report []byte) (Frame, bool) {
	if len(report) == 0 {
		return Frame{}, false
	}
	count := len(d.fingers)
	if d.count != nil {
		v, ok := d.value(d.count.page, d.count.link, d.count.usage, report)
		if !ok {
			return Frame{}, false
		}
		count = int(v)
	}
	slots := make([]Contact, 0, len(d.fingers))
	for _, f := range d.fingers {
		id, ok := d.value(pageDigitizer, f.link, usageContactID, report)
		if !ok {
			continue
		}
		x, okx := d.value(pageGeneric, f.link, usageX, report)
		y, oky := d.value(pageGeneric, f.link, usageY, report)
		if !okx || !oky {
			continue
		}
		slots = append(slots, Contact{ID: id, X: norm(x, f.x), Y: norm(y, f.y), Tip: d.tip(f.link, report)})
	}
	return d.assemble.add(count, slots)
}

func norm(v uint32, c valueCap) float64 {
	f := (float64(int32(v)) - float64(c.min)) / float64(c.max-c.min)
	return min(max(f, 0), 1)
}
