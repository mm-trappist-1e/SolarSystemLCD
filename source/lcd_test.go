package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/jpeg"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestPacketBoundaries(t *testing.T) {
	for _, n := range []int{1, 1015, 1016, 1017, 2032, 65536} {
		data := make([]byte, n)
		for i := range data {
			data[i] = byte(i * 37)
		}
		var result []byte
		index := 0
		err := sendJPEG(data, func(p []byte) error {
			if len(p) != 1024 || p[0] != 2 || p[1] != 5 || p[2] != 0x40 || int(binary.LittleEndian.Uint16(p[4:6])) != index {
				t.Fatal("header")
			}
			size := int(binary.LittleEndian.Uint16(p[6:8]))
			if size < 1 || size > 1016 {
				t.Fatal("size")
			}
			result = append(result, p[8:8+size]...)
			if (p[3] == 1) != (len(result) == len(data)) {
				t.Fatal("end")
			}
			for _, b := range p[8+size:] {
				if b != 0 {
					t.Fatal("padding")
				}
			}
			index++
			return nil
		})
		if err != nil || !bytes.Equal(result, data) {
			t.Fatal("reassembly", err)
		}
	}
	if sendJPEG(nil, func([]byte) error { return nil }) == nil {
		t.Fatal("empty frame")
	}
	calls := 0
	sentinel := errors.New("disconnected")
	if err := sendJPEG(make([]byte, 3000), func([]byte) error { calls++; return sentinel }); !errors.Is(err, sentinel) || calls != 1 {
		t.Fatal("write failure", err, calls)
	}
}
func TestJPEGFrame(t *testing.T) {
	r := newRenderer()
	frame := r.render(standard.positions(-100), true, defaultTrail)
	var encoder frameEncoder
	b, e := encoder.encode(frame)
	if e != nil {
		t.Fatal(e)
	}
	im, e := jpeg.Decode(bytes.NewReader(b))
	if e != nil || im.Bounds().Dx() != 480 || im.Bounds().Dy() != 480 {
		t.Fatal("jpeg", e)
	}
	red, green, blue, _ := im.At(240, 240).RGBA()
	if red>>8 < 245 || green>>8 < 245 || blue>>8 < 245 {
		t.Fatal("white sun")
	}
	t.Logf("JPEG %d bytes, %d reports", len(b), (len(b)+1015)/1016)
}
func TestMailboxLatest(t *testing.T) {
	var m frameMailbox
	dst := make([]uint32, 2)
	p := []uint32{1, 2}
	m.publish(p)
	p[0] = 3
	m.publish(p)
	p[0] = 4
	m.publish(p)
	m.publish(p)
	p[0] = 9
	g, ok := m.latest(dst, 0)
	if !ok || g != 3 || !slices.Equal(dst, []uint32{4, 2}) {
		t.Fatal(g, dst)
	}
	if _, ok = m.latest(dst, g); ok {
		t.Fatal("duplicate")
	}
}

type mockLCD struct {
	mu        sync.Mutex
	frames    [][]byte
	current   []byte
	connected bool
	fail      bool
}

func (d *mockLCD) present() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.connected }
func (d *mockLCD) close()        {}
func (d *mockLCD) write(p []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fail {
		return errors.New("mock disconnect")
	}
	n := binary.LittleEndian.Uint16(p[6:8])
	if binary.LittleEndian.Uint16(p[4:6]) == 0 {
		d.current = nil
	}
	d.current = append(d.current, p[8:8+int(n)]...)
	if p[3] == 1 {
		d.frames = append(d.frames, d.current)
		d.current = nil
	}
	return nil
}
func (d *mockLCD) count() int { d.mu.Lock(); defer d.mu.Unlock(); return len(d.frames) }
func waitUntil(t *testing.T, fn func() bool) {
	t.Helper()
	until := time.Now().Add(4 * time.Second)
	for !fn() {
		if time.Now().After(until) {
			t.Fatal("timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func TestWorkerReconnectAndDedup(t *testing.T) {
	d := &mockLCD{connected: true}
	d2 := &mockLCD{connected: true}
	attempts := 0
	w := newLCDWorker()
	go w.run(func() (lcdDevice, error) {
		attempts++
		if attempts == 1 {
			return d, nil
		}
		return d2, nil
	}, func(string, ...any) {})
	defer func() { close(w.stop); <-w.done }()
	frame := make([]uint32, 480*480)
	frame[0] = 0xff0000
	w.mailbox.publish(frame)
	waitUntil(t, func() bool { return d.count() == 1 })
	w.mailbox.publish(frame)
	time.Sleep(100 * time.Millisecond)
	if d.count() != 1 {
		t.Fatal("duplicate")
	}
	d.mu.Lock()
	d.fail = true
	d.connected = false
	d.mu.Unlock()
	frame[0] = 0x00ff00
	w.mailbox.publish(frame)
	waitUntil(t, func() bool { return w.getStatus() == "LCD: 待機中" })
	frame[0] = 0x0000ff
	w.mailbox.publish(frame)
	waitUntil(t, func() bool { return d2.count() == 1 && w.getStatus() == "LCD: 同期中" })
	if w.getStatus() != "LCD: 同期中" {
		t.Fatal("status")
	}
	d2.mu.Lock()
	actual := append([]byte(nil), d2.frames[0]...)
	d2.mu.Unlock()
	var encoder frameEncoder
	expected, _ := encoder.encode(frame)
	if !bytes.Equal(actual, expected) {
		t.Fatal("latest frame on reconnect")
	}
}
func BenchmarkRender(b *testing.B) {
	r := newRenderer()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.render(standard.positions(-100+float64(i%30)/30), true, defaultTrail)
	}
}
func BenchmarkEncode(b *testing.B) {
	r := newRenderer()
	p := r.render(standard.positions(-100), true, defaultTrail)
	var encoder frameEncoder
	encoder.encode(p)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		encoder.encode(p)
	}
}
