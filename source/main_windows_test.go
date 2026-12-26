package main

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestPreviewSurvivesBackgroundErase(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const size = 32
	const previewColor = uint32(0x00102030)
	const backgroundColor = uint32(0x00ffffff)

	dc, _, err := g("CreateCompatibleDC").Call(0)
	if dc == 0 {
		t.Fatal(err)
	}
	defer g("DeleteDC").Call(dc)

	info := bitmapInfo{size: 40, width: size, height: -size, planes: 1, bits: 32}
	var pixels *uint32
	bitmap, _, err := g("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bitmap == 0 || pixels == nil {
		t.Fatal(err)
	}
	defer g("DeleteObject").Call(bitmap)
	previous, _, err := g("SelectObject").Call(dc, bitmap)
	if previous == 0 {
		t.Fatal(err)
	}
	defer g("SelectObject").Call(dc, previous)
	bits := unsafe.Slice(pixels, size*size)

	savedRect, savedPixels, savedBrush := previewRect, previewPixels, backgroundBrush
	defer func() { previewRect, previewPixels, backgroundBrush = savedRect, savedPixels, savedBrush }()
	backgroundBrush, _, _ = getStockObject.Call(0)
	previewRect = rect{4, 5, 16, 17}
	previewPixels = make([]uint32, displaySize*displaySize)
	for i := range previewPixels {
		previewPixels[i] = previewColor
	}
	client := rect{0, 0, size, size}
	pixel := func(x, y int) uint32 {
		g("GdiFlush").Call()
		return bits[y*size+x] & 0xffffff
	}

	paintClient(dc, client)
	if pixel(5, 6) != previewColor || pixel(1, 1) != backgroundColor {
		t.Fatal("initial paint failed")
	}
	if wndProc(0, wmEraseBackground, dc, 0) != 1 || pixel(5, 6) != previewColor {
		t.Fatal("separate background erase cleared the preview")
	}

	previewRect = rect{18, 18, 30, 30}
	paintClient(dc, client)
	if pixel(5, 6) != backgroundColor || pixel(20, 20) != previewColor {
		t.Fatal("moving the preview did not repaint both its old and new areas")
	}
}
