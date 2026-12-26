package main

import (
	"encoding/json"
	"math"
	"os"
	"testing"
	"time"
)

func TestReferenceAngles(t *testing.T) {
	// Generated with reference/model.mjs using the adopted periods and Saturn duration.
	data, err := os.ReadFile("testdata/reference-angles.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows [][]json.RawMessage
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		var name string
		var i int
		var at, original, corrected float64
		for j, p := range []any{&name, &i, &at, &original, &corrected} {
			if err := json.Unmarshal(row[j], p); err != nil {
				t.Fatal(err)
			}
		}
		m := standard
		if name == "extended" {
			m = extended
		}
		// Compare the unchanged reference profile before testing the tuned
		// Mercury profile separately alongside it.
		m.mercuryMix = 0
		a := m.angles(i, at)
		if math.Abs(wrap(a.original-original)) > 1e-9 || math.Abs(wrap(a.corrected-corrected)) > 5e-8 {
			t.Errorf("%s %s at %.5fs: got %+v, want %.12f %.12f", name, bodies[i].name, at, a, original, corrected)
		}
	}
}

// Fourth-degree extrapolation from five samples on one side of a junction.
// The angle at the junction is only used to unwrap; it isn't a sample.
func limit(eval func(float64) float64, at, h float64) (result [3]float64) {
	ref := eval(at)
	coefficients := [3][5]float64{
		{5, -10, 10, -5, 1},
		{-77. / 12, 107. / 6, -39. / 2, 61. / 6, -25. / 12},
		{71. / 12, -59. / 3, 49. / 2, -41. / 3, 35. / 12},
	}
	for k := range 5 {
		d := eval(at+float64(k+1)*h) - ref
		for j := range result {
			result[j] += d * coefficients[j][k]
		}
	}
	result[1] /= h
	result[2] /= h * h
	return result
}

func TestCorrectionContinuity(t *testing.T) {
	var maxima [3][3]float64
	for _, m := range []*cycle{&standard, &extended} {
		for i, p := range bodies {
			D := m.corrections[i].duration
			junctions := []float64{-D, -.8 * D, -.2 * D, 0}
			if i == 0 {
				junctions = append(junctions, -m.mercuryWidth)
			}
			for _, at := range junctions {
				ref := m.angles(i, at).corrected
				for _, property := range []struct {
					name      string
					group     int
					eval      func(angles) float64
					tolerance [3]float64
				}{
					{"angle", 0, func(a angles) float64 { return wrap(a.corrected - ref) }, [3]float64{2e-8, 1.5e-5, .008}},
					{"eccentricity", 1, func(a angles) float64 { return a.correctedShape.e }, [3]float64{2e-10, 1e-7, .0001}},
					{"perihelion", 1, func(a angles) float64 { return a.correctedShape.peri }, [3]float64{2e-10, 1e-7, .0001}},
					{"screen X", 2, func(a angles) float64 { x, _ := geometry(i, true, a.correctedShape).point(a.corrected); return x }, [3]float64{1e-6, 1e-4, .04}},
					{"screen Y", 2, func(a angles) float64 { _, y := geometry(i, true, a.correctedShape).point(a.corrected); return y }, [3]float64{1e-6, 1e-4, .04}},
				} {
					eval := func(s float64) float64 { return property.eval(m.angles(i, s)) }
					left, right := limit(eval, at, -.001), limit(eval, at, .001)
					for order, tol := range property.tolerance {
						d := math.Abs(left[order] - right[order])
						maxima[property.group][order] = max(maxima[property.group][order], d)
						if d > tol {
							t.Errorf("%s %s %s at %.3fs C%d difference %.6g > %.6g", m.name, p.name, property.name, at, order, d, tol)
						}
					}
				}
			}
		}
	}
	t.Logf("largest C0/C1/C2 differences: angle %.3g; shape %.3g; screen axes %.3g", maxima[0], maxima[1], maxima[2])
}

type speedStats struct {
	minSpeed, deviation, ellipseDelta, circleDelta, maxAcceleration float64
}

func measure(m *cycle, i int) speedStats {
	result := speedStats{minSpeed: math.Inf(1)}
	const sample = .001
	const h = .00012
	circle := geometry(i, false, orbitShape{})
	D := m.corrections[i].duration
	for n := 0; n < int(math.Ceil(D/sample)); n++ {
		at := -D + (float64(n)+.5)*sample
		a := m.angles(i, at)
		prev, next := m.angles(i, at-h), m.angles(i, at+h)
		speed := wrap(next.corrected-prev.corrected) / (2 * h)
		base := bodies[i].motion(m.centuries(at)).speed
		acc := (wrap(next.corrected-a.corrected) - wrap(a.corrected-prev.corrected)) / (h * h)
		result.minSpeed = min(result.minSpeed, speed)
		result.deviation = max(result.deviation, math.Abs(speed/base-1))
		x0, y0 := geometry(i, true, prev.originalShape).point(prev.original)
		x1, y1 := geometry(i, true, next.originalShape).point(next.original)
		baseStep := math.Hypot(x1-x0, y1-y0)
		x0, y0 = geometry(i, true, prev.correctedShape).point(prev.corrected)
		x1, y1 = geometry(i, true, next.correctedShape).point(next.corrected)
		correctedStep := math.Hypot(x1-x0, y1-y0)
		result.ellipseDelta = max(result.ellipseDelta, math.Abs(correctedStep-baseStep)/(2*h*30))
		result.circleDelta = max(result.circleDelta, math.Abs(speed-base)*circle.a/30)
		result.maxAcceleration = max(result.maxAcceleration, math.Abs(acc))
	}
	// Include the one-sided speed difference exactly at the reset.
	start, end := bodies[i].motion(m.start), bodies[i].motion(m.end())
	result.deviation = max(result.deviation, math.Abs(start.speed/end.speed-1))
	result.ellipseDelta = max(result.ellipseDelta, math.Abs(ellipseEndpointSpeed(i, m.start, start)-ellipseEndpointSpeed(i, m.end(), end))/30)
	result.circleDelta = max(result.circleDelta, math.Abs(start.speed-end.speed)*circle.a/30)
	return result
}

func ellipseEndpointSpeed(i int, T float64, motion motion) float64 {
	p := bodies[i]
	e := p.e + p.eRate*T
	orbit := geometry(i, true, orbitShape{e, (p.peri + p.periRate*T) * rad})
	s, c := math.Sincos(motion.angle - orbit.peri)
	den := 1 + e*c
	r := orbit.radius(motion.angle)
	aRate, eRate := p.periRate*rad*q, p.eRate*q
	rate := (r*e*s*(motion.speed-aRate) - (2*orbit.a*e+r*c)*eRate) / den
	return math.Hypot(rate, r*motion.speed)
}

func TestFullCorrectionMotion(t *testing.T) {
	for _, m := range []*cycle{&standard, &extended} {
		for i, p := range bodies {
			s := measure(m, i)
			t.Logf("%s %s min %.6f rad/s; Δ %.3f%%; ellipse/circle %.5f/%.5f px/frame; max |α| %.3f rad/s²", m.name, p.name, s.minSpeed, 100*s.deviation, s.ellipseDelta, s.circleDelta, s.maxAcceleration)
			if s.minSpeed <= 0 {
				t.Fatal(m.name, p.name, "nonpositive speed")
			}
			if i >= 4 && (s.deviation > .30 || s.ellipseDelta > .08 || s.circleDelta > .08) {
				t.Error(m.name, p.name, s)
			}
			if i == 0 {
				ref := *m
				ref.mercuryMix = 0
				b := measure(&ref, i)
				end := bodies[i].motion(m.end()).speed
				start := bodies[i].motion(m.start).speed
				t.Logf("%s Mercury reference Δ %.3f%% %.5f/%.5f px/frame, seam floor %.3f%%", m.name, b.deviation*100, b.ellipseDelta, b.circleDelta, 100*math.Abs(start/end-1))
				if s.deviation >= b.deviation || s.circleDelta >= b.circleDelta || s.ellipseDelta >= b.ellipseDelta || s.maxAcceleration > b.maxAcceleration {
					t.Error("Mercury profile regressed", s, b)
				}
			}
		}
	}
}

func TestExtendedSaturnOptions(t *testing.T) {
	for _, D := range []float64{50, 53, 54, 55, 60} {
		m := extended
		m.corrections[5].duration = D
		s := measure(&m, 5)
		t.Logf("%.0fs: %.3f%%, ellipse/circle %.5f/%.5f px/frame", D, 100*s.deviation, s.ellipseDelta, s.circleDelta)
		if D >= 53 && (s.deviation > .30 || s.ellipseDelta > .08 || s.circleDelta > .08 || s.minSpeed <= 0) {
			t.Error("candidate misses bounds", D, s)
		}
	}
}

func TestPlayback(t *testing.T) {
	for _, m := range []*cycle{&standard, &extended} {
		start := m.calendar(0)
		end := m.calendar(-1e-12)
		wantStart, wantEnd := "2000-01-01  12:00:00", "2499-03-31  19:17:43"
		if m == &extended {
			wantStart, wantEnd = "BC 3000-01-01  00:00:00", "2448-07-16  12:32:31"
		}
		if clockText(start) != wantStart || clockText(end) != wantEnd {
			t.Fatal(m.name, start, end)
		}
	}
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	p := playback{model: &standard, playing: true}
	p.current(now)
	if p.model.calendar(p.offset).Sub(now).Abs() > time.Millisecond {
		t.Fatal("startup date", p.model.calendar(p.offset))
	}
	p.selectCycle(&extended)
	if p.model.calendar(p.offset).Sub(now).Abs() > time.Millisecond {
		t.Fatal("cycle switch discarded date", p.model.calendar(p.offset))
	}
	p.offset = -.25
	p.advance(now.Add(500 * time.Millisecond))
	if math.Abs(p.offset-(-p.model.period+.25)) > 1e-9 {
		t.Fatal("reset", p.offset)
	}
	before := p.offset
	p.advance(now.Add(time.Hour))
	if p.offset != before {
		t.Fatal("advanced across sleep", p.offset)
	}
	p.playing = false
	p.advance(now.Add(time.Hour + time.Second))
	if p.offset != before {
		t.Fatal("advanced while paused", p.offset)
	}
	p.current(now)
	if p.playing || p.model.calendar(p.offset).Sub(now).Abs() > time.Millisecond {
		t.Fatal("seeking to the current date did not preserve pause", p.playing, p.model.calendar(p.offset))
	}
	before = p.offset
	p.advance(now.Add(time.Second))
	if p.offset != before {
		t.Fatal("advanced after seeking while paused", p.offset)
	}
	for _, year := range []int{-4000, 3001} {
		p.current(time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC))
		if p.offset < -p.model.period || p.offset >= 0 {
			t.Fatal("out-of-range fold", p.offset)
		}
	}
}
