package main

import (
	"math"
	"testing"
)

func TestResolutionScale(t *testing.T) {
	for _, v := range []struct {
		w, h int
		want float64
	}{{3840, 2160, 1.5}, {2560, 1440, 1}, {1920, 1080, .75}, {7680, 4320, 3}, {3440, 1440, 1}, {2160, 3840, .84375}} {
		got := resolutionScale(v.w, v.h, v.w, v.h-40, 16, 40)
		if math.Abs(got-v.want) > 1e-10 {
			t.Fatalf("%dx%d: %v want %v", v.w, v.h, got, v.want)
		}
	}
	if got := resolutionScale(3840, 2160, 3840, 800, 16, 40); got*clientHeight+40+12 > 800.001 {
		t.Fatal(got)
	}
}
