package main

import (
	"fmt"
	"time"
)

type playback struct {
	model   *cycle
	offset  float64
	playing bool
	last    time.Time
}

func (p *playback) advance(now time.Time) {
	dt := now.Sub(p.last).Seconds()
	p.last = now
	// Discard long interruptions, such as sleep or a suspended GUI.
	if p.playing && dt > 0 && dt <= 2 {
		p.offset = wrapRange(p.offset+dt, -p.model.period, 0)
	}
}

func (p *playback) current(now time.Time) {
	p.last = now
	unix := float64(now.Unix()) + float64(now.Nanosecond())/1e9
	p.offset = p.model.offset(calendarCenturies(unix))
}

func (p *playback) selectCycle(m *cycle) {
	if p.model == m {
		return
	}
	date := p.model.centuries(p.offset)
	p.model = m
	p.offset = m.offset(date)
}

func clockText(t time.Time) string {
	year := fmt.Sprintf("%04d", t.Year())
	if t.Year() <= 0 {
		year = fmt.Sprintf("BC %d", 1-t.Year())
	}
	return year + t.Format("-01-02  15:04:05")
}
