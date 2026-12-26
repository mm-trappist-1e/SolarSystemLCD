package main

import "math"

const (
	displaySize   = 480
	center        = float64(displaySize) / 2
	supersampling = 4
	hi            = displaySize * supersampling
	orbitSpacing  = 27
	orbitWidth    = 2
	trailBins     = 16384
)

type trail struct {
	degrees  int
	strength float64
}

var defaultTrail = trail{360, .6}

func brightness(delta, length, strength float64) uint8 {
	if length <= 0 || delta >= length || strength <= 0 {
		return 0
	}
	t := delta / length
	remaining := (length - delta) / length
	// Increasing strength brightens the head and reduces the fade.
	fade := remaining / (remaining + (1-strength)*t)
	return uint8(math.Round(255 * strength * fade * fade))
}

func phaseBin(angle float64) int {
	return int(math.Round(angle/tau*trailBins)) & (trailBins - 1)
}

func fillFade(fade *[trailBins]uint8, s trail) {
	for i := range fade {
		fade[i] = brightness(360*float64(i)/trailBins, float64(s.degrees), s.strength)
	}
}

func diameter(km float64, ellipse bool) float64 {
	low, high := 13., 26.
	if ellipse {
		low, high = 9, 16
	}
	return low + (high-low)*math.Log(km/4879)/math.Log(139820./4879)
}

type orbit struct{ a, e, peri float64 }

func geometry(i int, ellipse bool, shape orbitShape) orbit {
	if !ellipse {
		return orbit{a: orbitSpacing * float64(i+1)}
	}
	// Extra clearance lets the outer ellipses precess without planet contact.
	radii := [...]float64{27, 54, 81, 108, 135, 162, 194, 222}
	return orbit{a: radii[i], e: shape.e, peri: shape.peri}
}

func (o orbit) radius(theta float64) float64 {
	return o.a * (1 - o.e*o.e) / (1 + o.e*math.Cos(theta-o.peri))
}

func (o orbit) point(theta float64) (x, y float64) {
	s, c := math.Sincos(theta)
	r := o.radius(theta)
	return r * c, -r * s
}

type orbitSample struct{ index, phase int }
type trailOrbit struct {
	shape   orbit
	samples []orbitSample
}

type renderer struct {
	sun, layer           []uint8
	frame                []uint32
	orbits               [lcdPlanets]trailOrbit
	ellipse, initialized bool
	trail                trail
	fade                 [trailBins]uint8
}

func newRenderer() *renderer {
	return &renderer{sun: make([]uint8, hi*hi), layer: make([]uint8, hi*hi), frame: make([]uint32, displaySize*displaySize)}
}

func disk(layer []uint8, cx, cy, rr float64) {
	x0, x1 := max(0, int(math.Floor((cx-rr)*supersampling))), min(hi, int(math.Ceil((cx+rr)*supersampling)))
	y0, y1 := max(0, int(math.Floor((cy-rr)*supersampling))), min(hi, int(math.Ceil((cy+rr)*supersampling)))
	for y := y0; y < y1; y++ {
		dy := (float64(y)+.5)/supersampling - cy
		for x := x0; x < x1; x++ {
			dx := (float64(x)+.5)/supersampling - cx
			if dx*dx+dy*dy <= rr*rr {
				layer[y*hi+x] = 255
			}
		}
	}
}

// Trace each scanline only between the inner and outer scaled ellipses.
// The orbit stroke of radius w lies within that band because the ellipse
// norm of a displacement of length w is at most w divided by the minor axis.
func rasterOrbit(samples []orbitSample, o orbit) []orbitSample {
	const halfWidth = orbitWidth / 2
	sinP, cosP := math.Sincos(o.peri)
	b := o.a * math.Sqrt(1-o.e*o.e)
	invA2, invB2 := 1/(o.a*o.a), 1/(b*b)
	xx := cosP*cosP*invA2 + sinP*sinP*invB2
	xy := sinP * cosP * (invA2 - invB2)
	yy := invA2 * invB2 / xx
	focusOffset := o.a * o.e
	offsetX, offsetY := focusOffset*cosP, focusOffset*sinP
	inner, outer := 1-halfWidth/b, 1+halfWidth/b
	inner2, outer2 := inner*inner, outer*outer
	// The radial projection onto the ellipse moves a point by at most
	// a*abs(norm-1), so samples well inside the stroke need no nearest-point
	// search. Leave a small margin around the exact stroke boundaries.
	const safeWidth = halfWidth - 1e-7
	safeInner, safeOuter := 1-safeWidth/o.a, 1+safeWidth/o.a
	safeInner2, safeOuter2 := safeInner*safeInner, safeOuter*safeOuter
	edge := int(math.Ceil((o.a*(1+o.e) + halfWidth) * supersampling))
	lo, hiBound := max(0, hi/2-edge), min(hi, hi/2+edge)

	for y := lo; y < hiBound; y++ {
		dy := center - (float64(y)+.5)/supersampling
		relativeY := dy + offsetY
		rowCenter := -offsetX - xy/xx*relativeY
		intercept := yy * relativeY * relativeY
		if intercept > outer2 {
			continue
		}
		toSample := func(dx float64) float64 {
			return (center+rowCenter+dx)*supersampling - .5
		}
		extent := math.Sqrt((outer2 - intercept) / xx)
		left := max(lo, int(math.Floor(toSample(-extent))))
		right := min(hiBound, int(math.Ceil(toSample(extent)))+1)

		addSamples := func(start, end int) {
			for x := start; x < end; x++ {
				dx := (float64(x)+.5)/supersampling - center
				ex, ey := cosP*dx+sinP*dy+focusOffset, -sinP*dx+cosP*dy
				norm2 := ex*ex*invA2 + ey*ey*invB2
				inside := norm2 >= safeInner2 && norm2 <= safeOuter2
				if !inside && !withinOrbitStroke(ex, ey, o.a, b) {
					continue
				}
				phase := phaseBin(math.Atan2(dy, dx))
				samples = append(samples, orbitSample{y*hi + x, phase})
			}
		}
		if intercept < inner2 {
			hole := math.Sqrt((inner2 - intercept) / xx)
			holeLeft := int(math.Floor(toSample(-hole))) + 1
			holeRight := int(math.Ceil(toSample(hole)))
			addSamples(left, min(right, holeLeft))
			addSamples(max(left, holeRight), right)
		} else {
			addSamples(left, right)
		}
	}
	return samples
}

// Coordinates are relative to the ellipse center and along its axes.
// The scanline band bounds the query near the ellipse, so Newton's method
// starts close to its unique nearest point.
func withinOrbitStroke(x, y, a, b float64) bool {
	const halfWidth = orbitWidth / 2
	if a == b {
		distance2 := x*x + y*y
		inner, outer := a-halfWidth, a+halfWidth
		return distance2 >= inner*inner && distance2 <= outer*outer
	}
	u := math.Atan2(y/b, x/a)
	for range 2 {
		s, c := math.Sincos(u)
		dx, dy := a*c-x, b*s-y
		vx, vy := -a*s, b*c
		u -= (dx*vx + dy*vy) / (vx*vx + vy*vy - dx*a*c - dy*b*s)
	}
	s, c := math.Sincos(u)
	dx, dy := a*c-x, b*s-y
	return dx*dx+dy*dy <= halfWidth*halfWidth
}

func (r *renderer) render(positions [len(bodies)]angles, ellipse bool, s trail) []uint32 {
	if !r.initialized || r.ellipse != ellipse {
		clear(r.sun)
		disk(r.sun, center, center, diameter(1392700, ellipse)/2)
		r.ellipse, r.initialized = ellipse, true
	}
	if r.trail != s {
		fillFade(&r.fade, s)
		r.trail = s
	}
	copy(r.layer, r.sun)
	if s.degrees > 0 && s.strength > 0 {
		for i, p := range positions {
			o := geometry(i, ellipse, p.correctedShape)
			cached := &r.orbits[i]
			if cached.shape != o {
				cached.samples = rasterOrbit(cached.samples[:0], o)
				cached.shape = o
			}
			head := phaseBin(p.corrected)
			for _, point := range cached.samples {
				r.layer[point.index] = r.fade[(head-point.phase)&(trailBins-1)]
			}
		}
	}
	for i, p := range positions {
		x, y := geometry(i, ellipse, p.correctedShape).point(p.corrected)
		disk(r.layer, center+x, center+y, diameter(bodies[i].km, ellipse)/2)
	}
	for y := 0; y < displaySize; y++ {
		for x := 0; x < displaySize; x++ {
			var sum uint32
			for sy := 0; sy < supersampling; sy++ {
				i := (y*supersampling+sy)*hi + x*supersampling
				sum += uint32(r.layer[i]) + uint32(r.layer[i+1]) + uint32(r.layer[i+2]) + uint32(r.layer[i+3])
			}
			r.frame[y*displaySize+x] = ((sum + 8) / 16) * 0x010101
		}
	}
	return r.frame
}

// Non-diagnostic preview uses the LCD pixels directly. The overlay is
// drawn into a separate buffer so it never reaches the LCD mailbox.
type previewRenderer struct {
	frame []uint32
}

func newPreviewRenderer() *previewRenderer {
	return &previewRenderer{frame: make([]uint32, displaySize*displaySize)}
}

func (p *previewRenderer) render(lcd []uint32, a [len(bodies)]angles, ellipse, overlay bool) []uint32 {
	if !overlay {
		return lcd
	}
	copy(p.frame, lcd)
	for i, b := range bodies {
		x, y := geometry(i, ellipse, a[i].originalShape).point(a[i].original)
		r := diameter(b.km, ellipse)/2 + 2
		p.marker(x, y, r+.75, r-.75, 0x42c9e8)
	}
	return p.frame
}

func (p *previewRenderer) marker(x, y, outer, inner float64, color uint32) {
	cx, cy := x+center, y+center
	for iy := max(0, int(cy-outer)); iy < min(displaySize, int(math.Ceil(cy+outer))); iy++ {
		for ix := max(0, int(cx-outer)); ix < min(displaySize, int(math.Ceil(cx+outer))); ix++ {
			dx, dy := float64(ix)+.5-cx, float64(iy)+.5-cy
			dist := dx*dx + dy*dy
			if dist >= inner*inner && dist <= outer*outer {
				p.frame[iy*displaySize+ix] = color
			}
		}
	}
}

func (m *cycle) positions(t float64) (a [len(bodies)]angles) {
	for i := range a {
		a[i] = m.angles(i, t)
	}
	return a
}
