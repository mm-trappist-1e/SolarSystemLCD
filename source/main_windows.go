//go:build windows

package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"time"
	"unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var gdi32 = syscall.NewLazyDLL("gdi32.dll")
var kernel32 = syscall.NewLazyDLL("kernel32.dll")

func u(n string) *syscall.LazyProc { return user32.NewProc(n) }
func g(n string) *syscall.LazyProc { return gdi32.NewProc(n) }

var (
	defWindow         = u("DefWindowProcW")
	createWindow      = u("CreateWindowExW")
	sendMessage       = u("SendMessageW")
	setText           = u("SetWindowTextW")
	invalidate        = u("InvalidateRect")
	showWindow        = u("ShowWindow")
	isWindowVisible   = u("IsWindowVisible")
	enableWindow      = u("EnableWindow")
	getClientRect     = u("GetClientRect")
	moveWindow        = u("MoveWindow")
	beginPaint        = u("BeginPaint")
	endPaint          = u("EndPaint")
	stretchDIBits     = g("StretchDIBits")
	getStockObject    = g("GetStockObject")
	fillRect          = u("FillRect")
	setStretchBltMode = g("SetStretchBltMode")
	setBrushOrigin    = g("SetBrushOrgEx")
)

func str(s string) *uint16 { return syscall.StringToUTF16Ptr(s) }
func changeText(h uintptr, s string) {
	p := str(s)
	setText.Call(h, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
}

type point struct{ x, y int32 }
type monitorInfo struct {
	size          uint32
	monitor, work rect
	flags         uint32
}
type rect struct{ left, top, right, bottom int32 }

func (r rect) empty() bool {
	return r.right <= r.left || r.bottom <= r.top
}

func (r rect) intersect(s rect) rect {
	return rect{max(r.left, s.left), max(r.top, s.top), min(r.right, s.right), min(r.bottom, s.bottom)}
}

type msg struct {
	hwnd           uintptr
	message        uint32
	wparam, lparam uintptr
	time           uint32
	pt             point
	private        uint32
}
type paintStruct struct {
	hdc                uintptr
	erase              int32
	rc                 rect
	restore, incUpdate int32
	reserved           [32]byte
}
type wndClass struct {
	size, style                                                     uint32
	proc                                                            uintptr
	clsExtra, wndExtra                                              int32
	instance, icon, cursor, background, menuName, className, iconSm uintptr
}
type bitmapInfo struct {
	size                   uint32
	width, height          int32
	planes, bits           uint16
	compression, sizeImage uint32
	xppm, yppm             int32
	clrUsed, clrImportant  uint32
	colors                 uint32
}

var bmi = bitmapInfo{size: 40, width: displaySize, height: -displaySize, planes: 1, bits: 32}

const (
	wmDestroy          = 2
	wmClose            = 0x0010
	wmSize             = 5
	wmPaint            = 15
	wmEraseBackground  = 0x0014
	wmCommand          = 0x111
	wmTimer            = 0x113
	wmWindowPosChanged = 0x0047
	wmDisplayChange    = 0x007e
	wmEnterSizeMove    = 0x0231
	wmExitSizeMove     = 0x0232
	wmDpiChanged       = 0x02e0
	windowStyle        = 0x00CA0000 | 0x02000000 // WS_CLIPCHILDREN
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsTabstop          = 0x10000
	idPlay             = 101 + iota
	idNow
	idCycle
	idEllipse
	idLCDLength
	idLCDStrength
)

var (
	window, clockLabel, statusLabel                          uintptr
	playButton, nowButton, cycleBox, ellipseButton           uintptr
	lcdLengthLabel, lcdStrengthLabel, lcdLength, lcdStrength uintptr
	font, clockFont, smallFont                               uintptr
	instance                                                 uintptr
	renderEngine                                             *renderer
	previewPixels                                            []uint32
	play                                                     = playback{model: &standard, playing: true}
	lcdTrail                                                 = defaultTrail
	ellipse                                                  = true
	nextDraw                                                 time.Time
	lcdSync                                                  *lcdWorker
	lastClockText, lastStatusText                            string
	previewRect                                              rect
	clientSize                                               point
	backgroundBrush                                          uintptr
	movingWindow, forceResizePending                         bool
	activeMonitor                                            uintptr
	monitorState                                             monitorInfo
	resizing                                                 bool
	fontScale                                                float64
	backgroundMode                                           bool
	preferencesPath                                          string
	appLogger                                                *log.Logger
)

func makeControl(class, text string, style, id uintptr) uintptr {
	cp, tp := str(class), str(text)
	h, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(cp)), uintptr(unsafe.Pointer(tp)), wsChild|wsVisible|style, 0, 0, 0, 0, window, id, instance, 0)
	runtime.KeepAlive(cp)
	runtime.KeepAlive(tp)
	sendMessage.Call(h, 0x30, font, 1)
	return h
}
func place(h uintptr, x, y, w, ht int) {
	moveWindow.Call(h, uintptr(x), uintptr(y), uintptr(w), uintptr(ht), 1)
}
func getMonitorInfo(m uintptr) (monitorInfo, bool) {
	var info monitorInfo
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := u("GetMonitorInfoW").Call(m, uintptr(unsafe.Pointer(&info)))
	return info, ok != 0
}
func monitorAtCursor() uintptr {
	var pt point
	u("GetCursorPos").Call(uintptr(unsafe.Pointer(&pt)))
	packed := uintptr(uint64(uint32(pt.x)) | uint64(uint32(pt.y))<<32)
	m, _, _ := u("MonitorFromPoint").Call(packed, 2)
	return m
}
func outerSize(info monitorInfo, hwnd uintptr) (int, int) {
	var frame rect
	adjust := u("AdjustWindowRectExForDpi")
	dpi := uintptr(0)
	if hwnd != 0 {
		if p := u("GetDpiForWindow"); p.Find() == nil {
			dpi, _, _ = p.Call(hwnd)
		}
	}
	if dpi != 0 && adjust.Find() == nil {
		adjust.Call(uintptr(unsafe.Pointer(&frame)), windowStyle, 0, 0, dpi)
	} else {
		u("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&frame)), windowStyle, 0, 0)
	}
	fw, fh := int(frame.right-frame.left), int(frame.bottom-frame.top)
	scale := resolutionScale(int(info.monitor.right-info.monitor.left), int(info.monitor.bottom-info.monitor.top), int(info.work.right-info.work.left), int(info.work.bottom-info.work.top), fw, fh)
	return int(math.Floor(clientWidth*scale)) + fw, int(math.Floor(clientHeight*scale)) + fh
}
func resizeForMonitor(force bool) {
	if resizing || lcdStrength == 0 {
		return
	}
	if movingWindow {
		forceResizePending = forceResizePending || force
		return
	}
	m, _, _ := u("MonitorFromWindow").Call(window, 2)
	info, ok := getMonitorInfo(m)
	if !ok || (!force && m == activeMonitor && info == monitorState) {
		return
	}
	resizing = true
	defer func() { resizing = false }()
	activeMonitor, monitorState = m, info
	w, h := outerSize(info, window)
	x := int(info.work.left) + (int(info.work.right-info.work.left)-w)/2
	y := int(info.work.top) + (int(info.work.bottom-info.work.top)-h)/2
	moveWindow.Call(window, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
	layout()
}
func updateFonts(scale float64) {
	if scale <= 0 || math.Abs(scale-fontScale) < 0.0001 {
		return
	}
	oldFont, oldClock, oldSmall := font, clockFont, smallFont
	makeFont := func(size float64, weight uintptr) uintptr {
		name := str("Yu Gothic UI")
		h, _, _ := g("CreateFontW").Call(uintptr(math.Max(1, math.Round(size*scale))), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 0, 0, uintptr(unsafe.Pointer(name)))
		runtime.KeepAlive(name)
		return h
	}
	font, clockFont, smallFont = makeFont(22, 400), makeFont(26, 600), makeFont(20, 400)
	if font == 0 || clockFont == 0 || smallFont == 0 {
		for _, h := range []uintptr{font, clockFont, smallFont} {
			if h != 0 {
				g("DeleteObject").Call(h)
			}
		}
		font, clockFont, smallFont = oldFont, oldClock, oldSmall
		return
	}
	fontScale = scale
	sendMessage.Call(clockLabel, 0x30, clockFont, 1)
	for _, h := range []uintptr{statusLabel, lcdLengthLabel, lcdStrengthLabel, cycleBox, ellipseButton, lcdLength, lcdStrength} {
		sendMessage.Call(h, 0x30, smallFont, 1)
	}
	for _, h := range []uintptr{playButton, nowButton} {
		sendMessage.Call(h, 0x30, font, 1)
	}
	for _, h := range []uintptr{oldFont, oldClock, oldSmall} {
		if h != 0 {
			g("DeleteObject").Call(h)
		}
	}
}
func layout() {
	var rc rect
	getClientRect.Call(window, uintptr(unsafe.Pointer(&rc)))
	size := point{rc.right, rc.bottom}
	if size == clientSize || size.x <= 0 || size.y <= 0 {
		return
	}
	clientSize = size
	w, h := int(size.x), int(size.y)
	scale := math.Min(float64(w)/clientWidth, float64(h)/clientHeight)
	updateFonts(scale)
	px := func(v int) int { return int(math.Round(float64(v) * scale)) }
	left := (w - px(clientWidth)) / 2
	top := (h - px(clientHeight)) / 2
	put := func(handle uintptr, x, y, ww, hh int) {
		place(handle, left+px(x), top+px(y), px(ww), px(hh))
	}
	previewRect = rect{int32(left + px(20)), int32(top + px(16)), int32(left + px(500)), int32(top + px(496))}
	put(clockLabel, 12, 505, 496, 32)
	put(statusLabel, 12, 541, 496, 24)
	put(playButton, 12, 575, 88, 30)
	put(nowButton, 105, 575, 92, 30)
	put(cycleBox, 202, 576, 183, 250)
	put(ellipseButton, 390, 576, 118, 27)
	put(lcdLengthLabel, 12, 620, 125, 25)
	put(lcdLength, 141, 618, 105, 260)
	put(lcdStrengthLabel, 274, 620, 125, 25)
	put(lcdStrength, 403, 618, 105, 260)
	invalidate.Call(window, 0, 0)
}
func check(h uintptr, on bool) {
	v := uintptr(0)
	if on {
		v = 1
	}
	sendMessage.Call(h, 0xF1, v, 0)
}
func combo(id uintptr, values []string) uintptr {
	h := makeControl("COMBOBOX", "", wsTabstop|0x200003, id)
	for _, value := range values {
		p := str(value)
		sendMessage.Call(h, 0x143, 0, uintptr(unsafe.Pointer(p)))
		runtime.KeepAlive(p)
	}
	return h
}
func selection(h uintptr) int {
	idx, _, _ := sendMessage.Call(h, 0x147, 0, 0)
	return int(idx)
}
func selectItem(h uintptr, i int) {
	sendMessage.Call(h, 0x14E, uintptr(i), 0)
}
func syncControls() {
	label := "再生"
	if play.playing {
		label = "一時停止"
	}
	changeText(playButton, label)
	if play.model == &extended {
		selectItem(cycleBox, 1)
	} else {
		selectItem(cycleBox, 0)
	}
	check(ellipseButton, ellipse)
	selectItem(lcdLength, slices.Index(lcdTrailLengths[:], lcdTrail.degrees))
	selectItem(lcdStrength, slices.Index(lcdTrailStrengths[:], lcdTrail.strength))
	var strengthEnabled uintptr
	if lcdTrail.degrees > 0 {
		strengthEnabled = 1
	}
	enableWindow.Call(lcdStrengthLabel, strengthEnabled)
	enableWindow.Call(lcdStrength, strengthEnabled)
}
func updateClock() {
	if visible, _, _ := isWindowVisible.Call(window); visible == 0 {
		return
	}
	text := clockText(play.model.calendar(play.offset))
	if text != lastClockText {
		changeText(clockLabel, text)
		lastClockText = text
	}
	status := "LCD: プレビュー"
	if lcdSync != nil {
		status = lcdSync.getStatus()
	}
	status = "近似UTC  |  " + status
	if status != lastStatusText {
		changeText(statusLabel, status)
		lastStatusText = status
	}
}
func draw() {
	a := play.model.positions(play.offset)
	frame := renderEngine.render(a, ellipse, lcdTrail)
	if lcdSync != nil {
		lcdSync.mailbox.publish(frame)
	}
	previewPixels = frame
	updateClock()
	invalidate.Call(window, uintptr(unsafe.Pointer(&previewRect)), 0)
}
func currentPreferences() preferences {
	model := cycleJ2000
	if play.model == &extended {
		model = cycleBC3000
	}
	return preferences{model, ellipse, lcdTrail.degrees, lcdTrail.strength}
}

func command(id, notification int) {
	// CB_SETCURSEL sends no notification. Only react to a user's selection.
	switch id {
	case idCycle, idLCDLength, idLCDStrength:
		if notification != 1 {
			return
		}
	default:
		if notification != 0 {
			return
		}
	}
	before := currentPreferences()
	now := time.Now()
	play.advance(now)
	switch id {
	case idPlay:
		play.playing = !play.playing
	case idNow:
		play.current(now)
	case idCycle:
		if selection(cycleBox) == 1 {
			play.selectCycle(&extended)
		} else {
			play.selectCycle(&standard)
		}
	case idEllipse:
		ellipse = !ellipse
	case idLCDLength:
		if i := selection(lcdLength); i >= 0 && i < len(lcdTrailLengths) {
			lcdTrail.degrees = lcdTrailLengths[i]
		}
	case idLCDStrength:
		if i := selection(lcdStrength); i >= 0 && i < len(lcdTrailStrengths) {
			lcdTrail.strength = lcdTrailStrengths[i]
		}
	default:
		return
	}
	if after := currentPreferences(); preferencesPath != "" && after != before {
		if err := savePreferences(preferencesPath, after); err != nil {
			appLogger.Printf("Save settings: %v", err)
		}
	}
	syncControls()
	draw()
}
func paintClient(dc uintptr, dirty rect) {
	paintBackground := func(area rect) {
		if !area.empty() {
			fillRect.Call(dc, uintptr(unsafe.Pointer(&area)), backgroundBrush)
		}
	}
	covered := dirty.intersect(previewRect)
	if previewPixels == nil || covered.empty() {
		paintBackground(dirty)
		return
	}

	// Paint only exposed background around the preview in this paint pass.
	// Windows may request an erase before WM_PAINT during a window drag.
	paintBackground(rect{dirty.left, dirty.top, dirty.right, covered.top})
	paintBackground(rect{dirty.left, covered.bottom, dirty.right, dirty.bottom})
	paintBackground(rect{dirty.left, covered.top, covered.left, covered.bottom})
	paintBackground(rect{covered.right, covered.top, dirty.right, covered.bottom})
	setStretchBltMode.Call(dc, 4) // HALFTONE
	setBrushOrigin.Call(dc, 0, 0, 0)
	stretchDIBits.Call(dc, uintptr(previewRect.left), uintptr(previewRect.top), uintptr(previewRect.right-previewRect.left), uintptr(previewRect.bottom-previewRect.top),
		0, 0, displaySize, displaySize, uintptr(unsafe.Pointer(&previewPixels[0])), uintptr(unsafe.Pointer(&bmi)), 0, 0x00CC0020)
}

func wndProc(h uintptr, m uint32, w, l uintptr) uintptr {
	switch m {
	case wmWindowPosChanged:
		v, _, _ := defWindow.Call(h, uintptr(m), w, l)
		resizeForMonitor(false)
		return v
	case wmEnterSizeMove:
		movingWindow = true
		return 0
	case wmExitSizeMove:
		movingWindow = false
		force := forceResizePending
		forceResizePending = false
		resizeForMonitor(force)
		return 0
	case wmDisplayChange, wmDpiChanged:
		resizeForMonitor(true)
		return 0
	case wmSize:
		if lcdStrength != 0 && w != 1 { // SIZE_MINIMIZED
			layout()
		}
		return 0
	case wmCommand:
		if renderEngine != nil {
			command(int(w&0xffff), int((w>>16)&0xffff))
		}
		return 0
	case wmTimer:
		if renderEngine != nil {
			now := time.Now()
			play.advance(now)
			if play.playing && !now.Before(nextDraw) {
				// 固定周期を基準にし、描画遅延を次フレームに蓄積させない。
				missed := now.Sub(nextDraw) / framePeriod
				nextDraw = nextDraw.Add((missed + 1) * framePeriod)
				draw()
			} else {
				updateClock()
			}
		}
		return 0
	case wmEraseBackground:
		return 1 // WM_PAINT handles the client background.
	case wmPaint:
		var ps paintStruct
		dc, _, _ := beginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		paintClient(dc, ps.rc)
		endPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmClose:
		if backgroundMode {
			showWindow.Call(h, 0) // SW_HIDE
			return 0
		}
	case wmDestroy:
		u("KillTimer").Call(h, 1)
		u("PostQuitMessage").Call(0)
		return 0
	}
	v, _, _ := defWindow.Call(h, uintptr(m), w, l)
	return v
}

// A normal launch reveals the existing LCD controller in the current session.
func activateExistingWindow(class *uint16, hidden bool) {
	findWindow := u("FindWindowW")
	for attempt := 0; attempt < 40; attempt++ {
		h, _, _ := findWindow.Call(uintptr(unsafe.Pointer(class)), 0)
		runtime.KeepAlive(class)
		if h != 0 {
			if !hidden {
				show := uintptr(5) // SW_SHOW
				if minimized, _, _ := u("IsIconic").Call(h); minimized != 0 {
					show = 9 // SW_RESTORE
				}
				u("ShowWindowAsync").Call(h, show)
				u("SetForegroundWindow").Call(h)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func main() {
	runtime.LockOSThread()
	previewOnly := flag.Bool("preview", false, "desktop preview only")
	flag.BoolVar(&backgroundMode, "background", false, "start without showing the window")
	flag.Parse()

	class := str("SolarSystemLCD")
	if *previewOnly {
		class = str("SolarSystemLCDPreview")
		backgroundMode = false
	} else {
		name := str(`Local\SolarSystemLCD.Controller`)
		instanceLock, _, err := kp("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(name)))
		runtime.KeepAlive(name)
		if instanceLock == 0 {
			return
		}
		defer syscall.CloseHandle(syscall.Handle(instanceLock))
		if err == syscall.Errno(183) { // ERROR_ALREADY_EXISTS
			activateExistingWindow(class, backgroundMode)
			return
		}
	}
	// 物理ピクセルを使用し、WindowsのDPI仮想化による二重拡大を避ける。
	dpiAware := u("SetProcessDpiAwarenessContext")
	var aware uintptr
	if dpiAware.Find() == nil {
		aware, _, _ = dpiAware.Call(^uintptr(3))
	}
	if aware == 0 {
		u("SetProcessDPIAware").Call()
	}
	instance, _, _ = kernel32.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := u("LoadCursorW").Call(0, 32512)
	backgroundBrush, _, _ = getStockObject.Call(0)
	wc := wndClass{size: uint32(unsafe.Sizeof(wndClass{})), proc: syscall.NewCallback(wndProc), instance: instance, cursor: cursor, className: uintptr(unsafe.Pointer(class))}
	atom, _, _ := u("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 || !registerClockClass(cursor) {
		return
	}
	if result, _, _ := bufferedPaintInit.Call(); int32(result) >= 0 {
		defer bufferedPaintUninit.Call()
	}
	// 起動時はマウスのあるモニターの解像度を基準にする。
	activeMonitor = monitorAtCursor()
	info, ok := getMonitorInfo(activeMonitor)
	if !ok {
		info = monitorInfo{monitor: rect{0, 0, 3840, 2160}, work: rect{0, 0, 3840, 2120}}
	}
	monitorState = info
	width, height := outerSize(info, 0)
	x := int(info.work.left) + (int(info.work.right-info.work.left)-width)/2
	y := int(info.work.top) + (int(info.work.bottom-info.work.top)-height)/2
	title := str("Solar System LCD 1.0.1")
	window, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)), windowStyle, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0, 0, instance, 0)
	runtime.KeepAlive(title)
	if window == 0 {
		return
	}
	clockLabel = makeControl(clockClassName, "", 0, 0)
	statusLabel = makeControl("STATIC", "", 1, 0)
	playButton = makeControl("BUTTON", "", wsTabstop, idPlay)
	nowButton = makeControl("BUTTON", "現在日時", wsTabstop, idNow)
	cycleBox = combo(idCycle, []string{"J2000.0 起点", "紀元前3000年 起点"})
	ellipseButton = makeControl("BUTTON", "楕円軌道", wsTabstop|3, idEllipse)
	lcdLengthLabel = makeControl("STATIC", "残光の長さ", 0, 0)
	lcdStrengthLabel = makeControl("STATIC", "残光の強さ", 0, 0)
	lengths := make([]string, len(lcdTrailLengths))
	for i, degrees := range lcdTrailLengths {
		lengths[i] = fmt.Sprintf("%d°", degrees)
	}
	strengths := make([]string, len(lcdTrailStrengths))
	for i, strength := range lcdTrailStrengths {
		strengths[i] = fmt.Sprintf("%g", strength)
	}
	lcdLength, lcdStrength = combo(idLCDLength, lengths), combo(idLCDStrength, strengths)
	resizeForMonitor(true)
	layout()
	renderEngine = newRenderer()
	if !*previewOnly {
		appLogger = log.New(os.Stderr, "", log.LstdFlags)
		if base, err := os.UserCacheDir(); err == nil {
			dir := filepath.Join(base, "SolarSystemLCD")
			if f := openLCDLog(dir); f != nil {
				defer f.Close()
				appLogger.SetOutput(f)
			}
			preferencesPath = filepath.Join(dir, "settings.json")
			settings, err := loadPreferences(preferencesPath)
			if err != nil {
				appLogger.Printf("Load settings: %v", err)
			}
			if settings.Cycle == cycleBC3000 {
				play.model = &extended
			}
			ellipse = settings.Ellipse
			lcdTrail = trail{settings.TrailDegrees, settings.TrailStrength}
		}
		lcdSync = newLCDWorker()
		go lcdSync.run(openWindowsLCD, appLogger.Printf)
		defer func() {
			close(lcdSync.stop)
			select {
			case <-lcdSync.done:
			case <-time.After(time.Second):
			}
		}()
	}
	play.current(time.Now())
	syncControls()
	draw()
	nextDraw = time.Now().Add(framePeriod)
	if !backgroundMode {
		showWindow.Call(window, 5)
		updateClock()
		u("UpdateWindow").Call(window)
	}
	u("SetTimer").Call(window, 1, 10, 0)
	var m msg
	for {
		v, _, _ := u("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(v) <= 0 {
			break
		}
		if handled, _, _ := u("IsDialogMessageW").Call(window, uintptr(unsafe.Pointer(&m))); handled != 0 {
			continue
		}
		u("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		u("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
	runtime.KeepAlive(class)
}

func openLCDLog(dir string) *os.File {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil
	}
	path := filepath.Join(dir, "lcd.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 1024*1024 {
		os.Remove(path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil
	}
	return f
}
