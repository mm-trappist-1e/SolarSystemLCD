package main

import (
	"math"
	"slices"
	"testing"
)

type xy struct{ x, y float64 }

func (a xy) length() float64 { return math.Hypot(a.x, a.y) }

// For nested convex ellipses, the least difference of their support
// functions is the radius of the largest disk that can expand the inner
// ellipse while it still fits within the outer ellipse.
func support(o orbit, axis, dir xy) float64 {
	u, v := axis.x*dir.x+axis.y*dir.y, axis.x*dir.y-axis.y*dir.x
	return o.a * (math.Sqrt(1-o.e*o.e*v*v) - o.e*u)
}

func TestOrbitClearance(t *testing.T) {
	const directionCount = 1024
	var directions [directionCount]xy
	for i := range directions {
		s, c := math.Sincos(tau * float64(i) / directionCount)
		directions[i] = xy{c, s}
	}

	for _, ellipse := range []bool{false, true} {
		for _, m := range []*cycle{&standard, &extended} {
			var maxE, width, outlineRadius [lcdPlanets]float64
			longest := 0.0
			for i, p := range bodies {
				D := m.corrections[i].duration
				longest = max(longest, D)
				shape := orbitShape{}
				if ellipse {
					// During the blend, the affine shape lies between the
					// original shape and the start-side shape shifted by t.
					shape.e = max(p.e+p.eRate*(m.start-D*q), p.e+p.eRate*m.end())
				}
				o := geometry(i, ellipse, shape)
				maxE[i], width[i] = o.e, o.a
				outlineRadius[i] = diameter(p.km, ellipse) / 2
				if o.a*(1-o.e)-outlineRadius[i]-diameter(1392700, ellipse)/2 <= 0 ||
					o.a*(1+o.e)+max(outlineRadius[i], orbitWidth/2) >= center {
					t.Fatalf("%s %s Sun contact or LCD clipping", m.name, p.name)
				}
			}

			type pair struct{ first, second int }
			var near []pair
			bound := math.Inf(1)
			for i := range bodies {
				for j := i + 1; j < len(bodies); j++ {
					radial := width[j]*(1-maxE[j]) - width[i]*(1+maxE[i])
					gap := radial - max(outlineRadius[i]+outlineRadius[j], orbitWidth)
					if gap > 4 {
						bound = min(bound, gap)
						continue
					}
					near = append(near, pair{i, j})
				}
			}

			checkInterval := func(lo, hi, maxStep float64) {
				count := int(math.Ceil((hi - lo) / maxStep))
				step := (hi - lo) / float64(count)
				for k := 0; k < count; k++ {
					at := lo + (float64(k)+.5)*step
					positions := m.positions(at)
					var shapes [lcdPlanets]orbit
					var axes [lcdPlanets]xy
					var angleSlopes, timeSlopes [lcdPlanets]float64
					for i, p := range bodies {
						o := geometry(i, ellipse, positions[i].correctedShape)
						shapes[i] = o
						sp, cp := math.Sincos(o.peri)
						axes[i] = xy{cp, sp}
						if !ellipse {
							continue
						}
						e := maxE[i]
						// Bounds on the directional derivative of the support
						// function and the velocity of any point on the ellipse.
						minorRatio := math.Sqrt(1 - e*e)
						angleSlopes[i] = o.a * (e + e*e/(2*minorRatio))
						rate := q
						D := m.corrections[i].duration
						if at+step/2 >= -D {
							rate *= max(1, math.Abs(1-1.25*m.period/D))
						}
						timeSlopes[i] = rate * o.a * (math.Abs(p.eRate)*(1+e/minorRatio) + math.Abs(p.periRate)*rad*(1+e))
					}
					for _, p := range near {
						i, j := p.first, p.second
						d := math.Inf(1)
						for _, dir := range directions {
							d = min(d, support(shapes[j], axes[j], dir)-support(shapes[i], axes[i], dir))
						}
						margin := (angleSlopes[i]+angleSlopes[j])*math.Pi/directionCount +
							(timeSlopes[i]+timeSlopes[j])*step/2
						gap := d - max(outlineRadius[i]+outlineRadius[j], orbitWidth) - margin
						if gap <= 0 {
							t.Fatalf("%s ellipse=%t %s–%s clearance bound %.6f px at %.3f s", m.name, ellipse, bodies[i].name, bodies[j].name, gap, at)
						}
						bound = min(bound, gap)
					}
				}
			}
			if ellipse {
				checkInterval(-m.period, -longest, 1)
				checkInterval(-longest, 0, .015)
			} else {
				checkInterval(-m.period, 0, m.period)
			}
			t.Logf("%s ellipse=%t, clearance lower bound %.5f px", m.name, ellipse, bound)
		}
	}
}

func TestTrailAndPreviewIsolation(t *testing.T) {
	for _, tc := range []struct {
		delta, length, strength float64
		want                    uint8
	}{
		{0, 0, 1, 0}, {0, 90, 0, 0}, {45, 90, 0, 0},
		{180, 360, .2, 16}, {180, 360, .4, 40}, {180, 360, .6, 78},
		{180, 360, .8, 142}, {180, 360, 1, 255},
		{0, 90, .6, 153}, {89.99, 90, .8, 0},
		{0, 90, 1, 255}, {89.99, 90, 1, 255}, {90, 90, 1, 0},
		{359.99, 360, 1, 255}, {360, 360, 1, 0},
	} {
		if got := brightness(tc.delta, tc.length, tc.strength); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	if diameter(4879, false) != 13 || diameter(139820, false) != 26 || diameter(4879, true) != 9 || diameter(139820, true) != 16 || diameter(1392700, true) <= 16 {
		t.Fatal("diameter endpoints")
	}
	r, p := newRenderer(), newPreviewRenderer()
	a := standard.positions(-standard.period)
	for _, ell := range []bool{true, false, true} {
		f := r.render(a, ell, trail{0, 1})
		copyOfFrame := slices.Clone(f)
		if withZeroStrength := r.render(a, ell, trail{360, 0}); !slices.Equal(withZeroStrength, copyOfFrame) {
			t.Fatal("zero strength leaves a visible trail")
		}
		if len(f) != 480*480 || f[240*480+240] != 0xffffff || f[0] != 0 {
			t.Fatal("LCD dimensions or palette")
		}
		for _, px := range f {
			if px != uint32(uint8(px))*0x010101 {
				t.Fatal("non-grayscale LCD rendering")
			}
		}
		preview := p.render(f, a, ell, false)
		if !slices.Equal(preview, f) {
			t.Fatal("LCD/preview pixel mismatch")
		}
		p.render(f, a, ell, true)
		if !slices.Contains(p.frame, uint32(0x42c9e8)) || !slices.Equal(copyOfFrame, f) {
			t.Fatal("overlay missing or leaked to LCD")
		}
		r.render(a, ell, defaultTrail)
		if slices.Equal(copyOfFrame, f) {
			t.Fatal("trail setting did not change frame")
		}
	}

}

func TestVariableOrbitRasterTracksModelTime(t *testing.T) {
	r := newRenderer()
	positions := extended.positions(-extended.period)
	first := slices.Clone(r.render(positions, true, defaultTrail))
	later := extended.positions(-extended.period / 2)
	for i := range positions {
		// Keep the angles fixed so any pixel change comes from the moving ellipse.
		positions[i].correctedShape = later[i].correctedShape
	}
	second := slices.Clone(r.render(positions, true, defaultTrail))
	if slices.Equal(first, second) {
		t.Fatal("orbit change did not update the LCD frame")
	}
	cold := newRenderer().render(positions, true, defaultTrail)
	if !slices.Equal(second, cold) {
		t.Fatal("changing the shapes left old orbit samples in the renderer")
	}
}

func BenchmarkPreviewFrame(b *testing.B) {
	r, p := newRenderer(), newPreviewRenderer()
	a := standard.positions(-100)
	r.render(a, true, defaultTrail)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a = standard.positions(-100 + float64(i%30)/30)
		p.render(r.render(a, true, defaultTrail), a, true, true)
	}
}
