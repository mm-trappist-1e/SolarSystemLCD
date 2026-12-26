package main

import (
	"math"
	"time"
)

const (
	tau            = 2 * math.Pi
	rad            = math.Pi / 180
	daysPerSecond  = 87.9691
	daysPerCentury = 36525
	calendarDay    = 86400
	q              = daysPerSecond / daysPerCentury
	j2000Unix      = 946728000
	lcdPlanets     = 8
)

type body struct {
	name                                               string
	km                                                 float64
	e, eRate, longitude, longitudeRate, peri, periRate float64
	b, c, s, f                                         float64
}

// JPL Tables 2a/2b in the orbital plane, with Earth-Moon barycenter.
var bodies = [...]body{
	{"水星", 4879, .20563661, .00002123, 252.25166724, 149472.67486623, 77.45771895, .15940013, 0, 0, 0, 0},
	{"金星", 12104, .00676399, -.00005107, 181.97970850, 58517.81560260, 131.76755713, .05679648, 0, 0, 0, 0},
	{"地球", 12742, .01673163, -.00003661, 100.46691572, 35999.37306329, 102.93005885, .31795260, 0, 0, 0, 0},
	{"火星", 6779, .09336511, .00009149, -4.56813164, 19140.29934243, -23.91744784, .45223625, 0, 0, 0, 0},
	{"木星", 139820, .04853590, .00018026, 34.33479152, 3034.90371757, 14.27495244, .18199196, -.00012452, .06064060, -.35635438, 38.35125},
	{"土星", 116460, .05550825, -.00032044, 50.07571329, 1222.11494724, 92.86136063, .54179478, .00025899, -.13434469, .87320147, 38.35125},
	{"天王星", 50724, .04685740, -.00001550, 314.20276625, 428.49512595, 172.43404441, .09266985, .00058331, -.97731848, .17689245, 7.67025},
	{"海王星", 49244, .00895439, .00000818, 304.22289287, 218.46515314, 46.68158724, .01009938, -.00041348, .68346318, -.10162547, 7.67025},
}

type elements struct{ m, e, peri float64 }
type motion struct{ angle, speed, acceleration float64 }

func (p body) elements(T float64) elements {
	fsin, fcos := math.Sincos(p.f * rad * T)
	return elements{
		(p.longitude + p.longitudeRate*T - p.peri - p.periRate*T + p.b*T*T + p.c*fcos + p.s*fsin) * rad,
		p.e + p.eRate*T,
		(p.peri + p.periRate*T) * rad,
	}
}

func (a elements) anomaly() (sinE, cosE float64) {
	m := wrap(a.m)
	E := m
	for range 10 {
		s, c := math.Sincos(E)
		step := (E - a.e*s - m) / (1 - a.e*c)
		E -= step
		if math.Abs(step) < 1e-14 {
			break
		}
	}
	return math.Sincos(E)
}

func (a elements) angle() float64 {
	s, c := a.anomaly()
	return a.peri + math.Atan2(math.Sqrt(1-a.e*a.e)*s, c-a.e)
}

func wrap(a float64) float64 { return math.Remainder(a, tau) }

func (p body) motion(T float64) motion {
	a := p.elements(T)
	s, c := a.anomaly()
	f := p.f * rad
	fs, fc := math.Sincos(f * T)
	md := (p.longitudeRate - p.periRate + 2*p.b*T - p.c*f*fs + p.s*f*fc) * rad * q
	mdd := (2*p.b - p.c*f*f*fc - p.s*f*f*fs) * rad * q * q
	ed := p.eRate * q
	// Differentiate Kepler's equation twice, then differentiate atan2(y,x).
	r := 1 - a.e*c
	E1 := (md + ed*s) / r
	E2 := (mdd + 2*ed*c*E1 - a.e*s*E1*E1) / r
	k := math.Sqrt(1 - a.e*a.e)
	k1, k2 := -a.e*ed/k, -ed*ed/(k*k*k)
	x, y := c-a.e, k*s
	x1, y1 := -s*E1-ed, k1*s+k*c*E1
	x2, y2 := -c*E1*E1-s*E2, k2*s+2*k1*c*E1+k*(c*E2-s*E1*E1)
	norm := x*x + y*y
	v := (x*y1 - y*x1) / norm
	return motion{a.peri + math.Atan2(y, x), p.periRate*rad*q + v, (x*y2 - y*x2 - 2*v*(x*x1+y*y1)) / norm}
}

type cycle struct {
	name                     string
	start, period            float64
	corrections              [len(bodies)]correction
	mercuryWidth, mercuryMix float64
}

type correction struct {
	duration float64
	// For inner planets M, e and peri are affine with identical rates at
	// both ends. Their aligned difference is constant over the overlap.
	deltaElements elements
	delta         motion
}

var standard = prepareCycle("Standard", 0, 2072.844941911802, [lcdPlanets]float64{35, 35, 35, 35, 45, 35, 80, 85}, 1.35, .85)
var extended = prepareCycle("Extended", -49.988980150581796, 22617.86834913434, [lcdPlanets]float64{15, 15, 15, 15, 195, 54, 355, 175}, .65, .10)

func prepareCycle(name string, start, period float64, durations [lcdPlanets]float64, mercuryWidth, mercuryMix float64) cycle {
	m := cycle{name: name, start: start, period: period, mercuryWidth: mercuryWidth, mercuryMix: mercuryMix}
	for i, p := range bodies {
		end := m.end()
		a, b := p.motion(start), p.motion(end)
		z, v := p.elements(start), p.elements(end)
		m.corrections[i] = correction{
			duration:      durations[i],
			delta:         motion{wrap(a.angle - b.angle), a.speed - b.speed, a.acceleration - b.acceleration},
			deltaElements: elements{wrap(z.m - v.m), z.e - v.e, z.peri - v.peri},
		}
	}
	return m
}

func (m *cycle) end() float64 { return m.start + m.period*q }

// t is real seconds relative to the reset. Negative t belongs to the old
// cycle. Nonnegative t belongs to the new cycle in diagnostic playback.
func (m *cycle) centuries(t float64) float64 {
	if t < 0 {
		return m.end() + t*q
	}
	return m.start + t*q
}

func unitWeight(u float64) float64 {
	const ramp = .2
	H := func(x float64) float64 { return x * x * x * (1 - .5*x) }
	switch {
	case u < ramp:
		return ramp * H(u/ramp) / (1 - ramp)
	case u > 1-ramp:
		return 1 - ramp*H((1-u)/ramp)/(1-ramp)
	default:
		return (u - ramp/2) / (1 - ramp)
	}
}

func (c correction) endpointTerms(u, D float64) float64 {
	u3 := u * u * u
	h1 := u3 * (-4 + u*(7-3*u))
	h2 := .5 * u3 * (1 - u) * (1 - u)
	return D*c.delta.speed*h1 + D*D*c.delta.acceleration*h2
}

type orbitShape struct{ e, peri float64 }

type angles struct {
	original, corrected           float64
	originalShape, correctedShape orbitShape
}

func (m *cycle) angles(i int, t float64) angles {
	p, c := bodies[i], m.corrections[i]
	a := p.elements(m.centuries(t))
	base := a.angle()
	shape := orbitShape{a.e, a.peri}
	result := angles{original: base, corrected: base, originalShape: shape, correctedShape: shape}
	if t >= 0 || t < -c.duration {
		return result
	}
	u := (t + c.duration) / c.duration
	w := unitWeight(u)
	d := c.deltaElements
	// Keep the displayed ellipse and the planet on the same corrected orbit.
	// e and peri are affine in model time, so adding the endpoint difference
	// with this weight also matches their first two derivatives at reset.
	result.correctedShape = orbitShape{a.e + w*d.e, a.peri + w*d.peri}
	if i < 4 {
		blended := elements{a.m + w*d.m, result.correctedShape.e, result.correctedShape.peri}
		result.corrected = blended.angle()
		if i == 0 && m.mercuryMix > 0 {
			// Introduce most of the position correction in true longitude.
			// Reserve the velocity/acceleration terms for the final window.
			// Both solutions match the same position and derivatives at both ends.
			v := max(0, 1+t/m.mercuryWidth)
			direct := base + c.delta.angle*w + c.endpointTerms(v, m.mercuryWidth)
			result.corrected += m.mercuryMix * wrap(direct-result.corrected)
		}
		return result
	}
	result.corrected = base + c.delta.angle*w + c.endpointTerms(u, c.duration)
	return result
}

// Calendar labels use the handoff's UTC-like J2000 convention throughout.
// The calendar is a display approximation of model time, with no TT offset.
func calendarCenturies(unix float64) float64 {
	return (unix - j2000Unix) / calendarDay / daysPerCentury
}

func (m *cycle) calendar(t float64) time.Time {
	unix := j2000Unix + m.centuries(t)*daysPerCentury*calendarDay
	sec, frac := math.Modf(unix)
	return time.Unix(int64(sec), int64(math.Round(frac*1e9))).UTC()
}

func wrapRange(x, lo, hi float64) float64 {
	if x >= lo && x < hi {
		return x
	}
	r := math.Mod(x-lo, hi-lo)
	if r < 0 {
		r += hi - lo
	}
	if lo+r >= hi {
		return lo
	}
	return lo + r
}

func (m *cycle) offset(T float64) float64 {
	return wrapRange((T-m.end())/q, -m.period, 0)
}
