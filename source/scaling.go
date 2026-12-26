package main

import "math"

const (
	clientWidth  = 520
	clientHeight = 651
)

// 4K (3840×2160) の現行版を基準とし、縦横のうち小さい倍率を使う。
func resolutionScale(width, height, workWidth, workHeight, frameWidth, frameHeight int) float64 {
	if width <= 0 || height <= 0 {
		return 1.5
	}
	scale := 1.5 * math.Min(float64(width)/3840, float64(height)/2160)
	if workWidth > frameWidth+12 && workHeight > frameHeight+12 {
		scale = math.Min(scale, math.Min(float64(workWidth-frameWidth-12)/clientWidth, float64(workHeight-frameHeight-12)/clientHeight))
	}
	return scale
}
