//go:build windows

package main

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var hidDLL = syscall.NewLazyDLL("hid.dll")
var setupDLL = syscall.NewLazyDLL("setupapi.dll")
var hidKernel = syscall.NewLazyDLL("kernel32.dll")

func hp(n string) *syscall.LazyProc { return hidDLL.NewProc(n) }
func sp(n string) *syscall.LazyProc { return setupDLL.NewProc(n) }
func kp(n string) *syscall.LazyProc { return hidKernel.NewProc(n) }

type hidInterface struct {
	size     uint32
	guid     syscall.GUID
	flags    uint32
	reserved uintptr
}
type hidAttributes struct {
	size                     uint32
	vendor, product, version uint16
	_                        uint16
}
type hidCaps struct {
	usage, usagePage, inputLength, outputLength, featureLength uint16
	reserved                                                   [17]uint16
	counts                                                     [10]uint16
}

// 既知のELITE LCD専用PIDのみ。複合機器ではMI_00に限定する。
func isLCDPath(path string) bool {
	p := strings.ToLower(path)
	if !strings.Contains(p, "vid_1b1c&pid_0c39") && !strings.Contains(p, "vid_1b1c&pid_0c33") {
		return false
	}
	if strings.Contains(p, "&mi_") && !strings.Contains(p, "&mi_00") {
		return false
	}
	return true
}
func enumerateLCDPaths() ([]string, error) {
	var guid syscall.GUID
	hp("HidD_GetHidGuid").Call(uintptr(unsafe.Pointer(&guid)))
	set, _, e := sp("SetupDiGetClassDevsW").Call(uintptr(unsafe.Pointer(&guid)), 0, 0, 0x12)
	if set == ^uintptr(0) {
		return nil, fmt.Errorf("SetupDiGetClassDevs: %v", e)
	}
	defer sp("SetupDiDestroyDeviceInfoList").Call(set)
	var paths []string
	for i := uintptr(0); ; i++ {
		in := hidInterface{size: uint32(unsafe.Sizeof(hidInterface{}))}
		ok, _, e := sp("SetupDiEnumDeviceInterfaces").Call(set, 0, uintptr(unsafe.Pointer(&guid)), i, uintptr(unsafe.Pointer(&in)))
		if ok == 0 {
			if e == syscall.Errno(259) {
				break
			}
			return nil, fmt.Errorf("enumerate HID: %v", e)
		}
		var needed uint32
		sp("SetupDiGetDeviceInterfaceDetailW").Call(set, uintptr(unsafe.Pointer(&in)), 0, 0, uintptr(unsafe.Pointer(&needed)), 0)
		if needed < 8 || needed > 65536 {
			continue
		}
		buf := make([]uint16, (needed+1)/2)
		*(*uint32)(unsafe.Pointer(&buf[0])) = 8 // Windows amd64: cbSize=8, DevicePath offset=4
		ok, _, _ = sp("SetupDiGetDeviceInterfaceDetailW").Call(set, uintptr(unsafe.Pointer(&in)), uintptr(unsafe.Pointer(&buf[0])), uintptr(needed), 0, 0)
		if ok == 0 {
			continue
		}
		path := syscall.UTF16ToString(buf[2:])
		if isLCDPath(path) {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

type windowsLCD struct {
	handle, event, writerGuard syscall.Handle
	path                       string
	reportLength               int
	shared                     bool
}

const sharingViolation = syscall.Errno(32)

func (d *windowsLCD) close() {
	syscall.CloseHandle(d.event)
	syscall.CloseHandle(d.handle)
	syscall.CloseHandle(d.writerGuard)
}

func claimLCDWriter() (syscall.Handle, error) {
	name := syscall.StringToUTF16Ptr(`Global\SolarSystemLCD.ImageOutput`)
	handle, _, err := kp("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		return 0, fmt.Errorf("claim LCD writer: %w", err)
	}
	if err == syscall.Errno(183) { // ERROR_ALREADY_EXISTS
		syscall.CloseHandle(syscall.Handle(handle))
		return 0, fmt.Errorf("%w: another Solar System LCD instance owns this output", errLCDBusy)
	}
	return syscall.Handle(handle), nil
}

func competingLCDProcess(exe string) bool {
	name := strings.ToLower(exe)
	switch name {
	case "icueupdateservice.exe", "corsaircpuidservice.exe":
		// The updater and CPUID sensor service can outlive the iCUE app.
		return false
	}
	for _, prefix := range []string{"icue", "corsair", "openrgb", "signalrgb", "solarsystemtraillcd", "h150i-lcd", "liquidctl"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func checkLCDControllerProcesses() error {
	snapshot, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return fmt.Errorf("enumerate LCD controllers: %w", err)
	}
	defer syscall.CloseHandle(snapshot)
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := syscall.Process32First(snapshot, &entry); err != nil {
		return fmt.Errorf("read LCD controller list: %w", err)
	}
	for {
		name := syscall.UTF16ToString(entry.ExeFile[:])
		if competingLCDProcess(name) {
			return fmt.Errorf("%w: %s is running", errLCDBusy, name)
		}
		err = syscall.Process32Next(snapshot, &entry)
		if err == syscall.ERROR_NO_MORE_FILES {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read LCD controller list: %w", err)
		}
	}
}

// The Elite Capellix LCD exposes a Consumer Control collection. Its parser
// advertises Output ID 01, while the published image path writes raw 02 05 40.
func eliteCapellixImageCollection(attr hidAttributes, caps hidCaps) bool {
	return attr.vendor == lcdVendorID && attr.product == 0x0c39 &&
		caps.usagePage == 0x000c && caps.usage == 1 &&
		caps.inputLength == 512 && caps.outputLength == 1024 && caps.featureLength == 32
}
func (d *windowsLCD) present() bool {
	paths, e := enumerateLCDPaths()
	return e == nil && len(paths) == 1 && strings.EqualFold(paths[0], d.path)
}
func openWindowsLCD() (lcdDevice, error) {
	paths, e := enumerateLCDPaths()
	if e != nil {
		return nil, e
	}
	if len(paths) != 1 {
		return nil, fmt.Errorf("expected one ELITE LCD HID interface, found %d", len(paths))
	}
	p, e := syscall.UTF16PtrFromString(paths[0])
	if e != nil {
		return nil, e
	}
	guard, e := claimLCDWriter()
	if e != nil {
		return nil, e
	}
	success := false
	defer func() {
		if !success {
			syscall.CloseHandle(guard)
		}
	}()
	if err := checkLCDControllerProcesses(); err != nil {
		return nil, err
	}
	shared := false
	h, e := syscall.CreateFile(p, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
	if e == sharingViolation && strings.Contains(strings.ToLower(paths[0]), "vid_1b1c&pid_0c39") {
		h, e = syscall.CreateFile(p, syscall.GENERIC_WRITE, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
		shared = e == nil
	}
	if e == sharingViolation {
		return nil, fmt.Errorf("%w: %w", errLCDBusy, e)
	}
	if e != nil {
		return nil, fmt.Errorf("open LCD: %w", e)
	}
	defer func() {
		if !success {
			syscall.CloseHandle(h)
		}
	}()
	attr := hidAttributes{size: uint32(unsafe.Sizeof(hidAttributes{}))}
	ok, _, _ := hp("HidD_GetAttributes").Call(uintptr(h), uintptr(unsafe.Pointer(&attr)))
	if ok == 0 || attr.vendor != lcdVendorID || (attr.product != 0x0c39 && attr.product != 0x0c33) {
		return nil, fmt.Errorf("unexpected HID attributes")
	}
	var prep uintptr
	ok, _, _ = hp("HidD_GetPreparsedData").Call(uintptr(h), uintptr(unsafe.Pointer(&prep)))
	if ok == 0 {
		return nil, fmt.Errorf("HID descriptor unavailable")
	}
	defer hp("HidD_FreePreparsedData").Call(prep)
	var caps hidCaps
	st, _, _ := hp("HidP_GetCaps").Call(prep, uintptr(unsafe.Pointer(&caps)))
	if uint32(st) != 0x00110000 || (caps.outputLength != 1024 && caps.outputLength != 1025) {
		return nil, fmt.Errorf("unsupported HID report length %d", caps.outputLength)
	}
	knownRawCollection := eliteCapellixImageCollection(attr, caps)
	if shared && !knownRawCollection {
		return nil, fmt.Errorf("%w: shared HID collection doesn't match ELITE LCD 0C39", errLCDBusy)
	}
	if knownRawCollection {
		buf := make([]byte, caps.outputLength)
		st, _, _ := hp("HidP_InitializeReportForID").Call(1, 1, prep, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if uint32(st) != 0x00110000 {
			return nil, fmt.Errorf("unexpected ELITE LCD 0C39 output descriptor: %08x", uint32(st))
		}
	} else {
		buf := make([]byte, caps.outputLength)
		st, _, _ := hp("HidP_InitializeReportForID").Call(1, 2, prep, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if uint32(st) != 0x00110000 {
			return nil, fmt.Errorf("LCD output report ID 02 not available: %08x", uint32(st))
		}
	}
	event, _, e2 := kp("CreateEventW").Call(0, 1, 0, 0)
	if event == 0 {
		return nil, fmt.Errorf("CreateEvent: %v", e2)
	}
	success = true
	return &windowsLCD{h, syscall.Handle(event), guard, paths[0], int(caps.outputLength), shared}, nil
}
func (d *windowsLCD) write(packet []byte) error {
	if len(packet) != lcdReportSize || packet[0] != 2 || packet[1] != 5 || packet[2] != 0x40 {
		return fmt.Errorf("invalid image report")
	}
	if d.shared && packet[4] == 0 && packet[5] == 0 {
		if err := checkLCDControllerProcesses(); err != nil {
			return err
		}
	}
	// Match the Windows report length while preserving the known image bytes.
	buf := make([]byte, d.reportLength)
	copy(buf, packet)
	ov := new(syscall.Overlapped)
	ov.HEvent = d.event
	// 非同期I/Oの完了までGoのメモリを固定する。
	var pin runtime.Pinner
	pin.Pin(ov)
	pin.Pin(&buf[0])
	defer pin.Unpin()
	kp("ResetEvent").Call(uintptr(d.event))
	var n uint32
	pin.Pin(&n)
	e := syscall.WriteFile(d.handle, buf, &n, ov)
	if e == syscall.ERROR_IO_PENDING {
		result, waitErr := syscall.WaitForSingleObject(d.event, 250)
		if waitErr != nil || result != 0 {
			syscall.CancelIoEx(d.handle, ov)
			// キャンセル完了まではメモリを解放しない。停止時はプロセス終了でOSが回収する。
			kp("GetOverlappedResult").Call(uintptr(d.handle), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&n)), 1)
			return fmt.Errorf("HID write timeout or wait error: %v", waitErr)
		}
		ok, _, err := kp("GetOverlappedResult").Call(uintptr(d.handle), uintptr(unsafe.Pointer(ov)), uintptr(unsafe.Pointer(&n)), 0)
		if ok == 0 {
			return fmt.Errorf("HID write completion: %v", err)
		}
	} else if e != nil {
		return e
	}
	if int(n) != len(buf) {
		return fmt.Errorf("short HID write: %d/%d", n, len(buf))
	}
	return nil
}
