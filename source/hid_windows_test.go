//go:build windows

package main

import (
	"testing"
	"unsafe"
)

// 実機不要のWindows向け構造体・デバイス選別テスト。
func TestHIDLayout(t *testing.T) {
	if unsafe.Sizeof(hidInterface{}) != 32 || unsafe.Sizeof(hidAttributes{}) != 12 || unsafe.Sizeof(hidCaps{}) != 64 || unsafe.Offsetof(hidCaps{}.outputLength) != 6 {
		t.Fatal("invalid Win64 HID ABI")
	}
	for _, p := range []string{`\\?\hid#vid_1b1c&pid_0c39#x`, `\\?\HID#VID_1B1C&PID_0C33&MI_00#x`} {
		if !isLCDPath(p) {
			t.Fatal(p)
		}
	}
	for _, p := range []string{`\\?\hid#vid_1b1c&pid_0c1c#x`, `\\?\hid#vid_1b1c&pid_0c39&mi_01#x`, `\\?\hid#vid_1234&pid_0c39#x`} {
		if isLCDPath(p) {
			t.Fatal(p)
		}
	}
}

func TestEliteCapellixSharedCollection(t *testing.T) {
	attr := hidAttributes{vendor: lcdVendorID, product: 0x0c39}
	caps := hidCaps{usage: 1, usagePage: 0x0c, inputLength: 512, outputLength: 1024, featureLength: 32}
	if !eliteCapellixImageCollection(attr, caps) {
		t.Fatal("recognized 0C39 collection was rejected")
	}
	wrongPID := attr
	wrongPID.product = 0x0c33
	if eliteCapellixImageCollection(wrongPID, caps) {
		t.Fatal("shared 0C39 mode accepted another PID")
	}
	for _, mismatch := range []hidCaps{
		{usage: 1, usagePage: 0xff00, inputLength: 512, outputLength: 1024, featureLength: 32},
		{usage: 2, usagePage: 0x0c, inputLength: 512, outputLength: 1024, featureLength: 32},
		{usage: 1, usagePage: 0x0c, inputLength: 512, outputLength: 1025, featureLength: 32},
	} {
		if eliteCapellixImageCollection(attr, mismatch) {
			t.Fatalf("unverified descriptor: %+v", mismatch)
		}
	}
	for _, exe := range []string{"iCUE.exe", "Corsair.Service.exe", "OpenRGB.exe", "SolarSystemTrailLCD.exe"} {
		if !competingLCDProcess(exe) {
			t.Fatal("missed competing process", exe)
		}
	}
	for _, exe := range []string{"SolarSystemLCD.exe", "iCUEUpdateService.exe", "CorsairCpuIdService.exe"} {
		if competingLCDProcess(exe) {
			t.Fatal("unrelated process blocked LCD output", exe)
		}
	}
}
