package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

const clockClassName = "SolarSystemLCDClock"

var (
	uxtheme             = syscall.NewLazyDLL("uxtheme.dll")
	bufferedPaintInit   = uxtheme.NewProc("BufferedPaintInit")
	bufferedPaintUninit = uxtheme.NewProc("BufferedPaintUnInit")
	beginBufferedPaint  = uxtheme.NewProc("BeginBufferedPaint")
	endBufferedPaint    = uxtheme.NewProc("EndBufferedPaint")
	drawText            = u("DrawTextW")
	getWindowText       = u("GetWindowTextW")
	getSysColor         = u("GetSysColor")
	getSysColorBrush    = u("GetSysColorBrush")
	selectObject        = g("SelectObject")
	setBkMode           = g("SetBkMode")
	setTextColor        = g("SetTextColor")
)

func registerClockClass(cursor uintptr) bool {
	name := str(clockClassName)
	wc := wndClass{
		size:      uint32(unsafe.Sizeof(wndClass{})),
		proc:      syscall.NewCallback(clockProc),
		instance:  instance,
		cursor:    cursor,
		className: uintptr(unsafe.Pointer(name)),
	}
	atom, _, _ := u("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(name)
	return atom != 0
}

func clockProc(h uintptr, m uint32, w, l uintptr) uintptr {
	switch m {
	case 0x000c: // WM_SETTEXT. Keep the window text available to accessibility tools.
		result, _, _ := defWindow.Call(h, uintptr(m), w, l)
		invalidate.Call(h, 0, 0)
		return result
	case 0x0030: // WM_SETFONT. The main window owns the clock font.
		if l != 0 {
			invalidate.Call(h, 0, 0)
		}
		return 0
	case wmEraseBackground:
		return 1
	case wmPaint:
		var ps paintStruct
		dc, _, _ := beginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		paintClock(h, dc)
		endPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0318: // WM_PRINTCLIENT
		paintClock(h, w)
		return 0
	}
	result, _, _ := defWindow.Call(h, uintptr(m), w, l)
	return result
}

func paintClock(h, target uintptr) {
	var bounds rect
	if target == 0 {
		return
	}
	getClientRect.Call(h, uintptr(unsafe.Pointer(&bounds)))
	if bounds.empty() {
		return
	}

	// Paint the background and complete timestamp into one bitmap before presenting it.
	var bufferDC uintptr
	const compatibleBitmap = 0
	buffer, _, _ := beginBufferedPaint.Call(target, uintptr(unsafe.Pointer(&bounds)), compatibleBitmap, 0, uintptr(unsafe.Pointer(&bufferDC)))
	dc := target
	if buffer != 0 {
		dc = bufferDC
		defer endBufferedPaint.Call(buffer, 1)
	}
	brush, _, _ := getSysColorBrush.Call(15) // COLOR_BTNFACE
	fillRect.Call(dc, uintptr(unsafe.Pointer(&bounds)), brush)

	var caption [64]uint16
	n, _, _ := getWindowText.Call(h, uintptr(unsafe.Pointer(&caption[0])), uintptr(len(caption)))
	if n > 0 {
		oldFont, _, _ := selectObject.Call(dc, clockFont)
		oldBk, _, _ := setBkMode.Call(dc, 1) // TRANSPARENT
		color, _, _ := getSysColor.Call(18)  // COLOR_BTNTEXT
		oldColor, _, _ := setTextColor.Call(dc, color)
		const centeredLine = 0x0001 | 0x0004 | 0x0020 | 0x0800 // CENTER | VCENTER | SINGLELINE | NOPREFIX
		drawText.Call(dc, uintptr(unsafe.Pointer(&caption[0])), n, uintptr(unsafe.Pointer(&bounds)), centeredLine)
		if oldFont != 0 && oldFont != ^uintptr(0) {
			selectObject.Call(dc, oldFont)
		}
		setBkMode.Call(dc, oldBk)
		setTextColor.Call(dc, oldColor)
	}
}
