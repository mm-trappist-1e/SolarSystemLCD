package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"slices"
	"sync"
	"time"
)

const (
	lcdVendorID   = 0x1b1c
	lcdReportSize = 1024
	lcdHeaderSize = 8
	lcdChunkSize  = lcdReportSize - lcdHeaderSize
	framePeriod   = time.Second / 30
	jpegQuality   = 95
)

var errLCDBusy = errors.New("LCD interface is busy")

// LCD専用の画像レポート。先頭の0x02は既知の画像データの一部。
func sendJPEG(data []byte, write func([]byte) error) error {
	if len(data) == 0 || len(data) > lcdChunkSize*65536 {
		return fmt.Errorf("invalid JPEG size: %d", len(data))
	}
	var packet [lcdReportSize]byte
	for i, off := 0, 0; off < len(data); i++ {
		n := min(lcdChunkSize, len(data)-off)
		clear(packet[:])
		packet[0] = 2
		packet[1] = 5
		packet[2] = 0x40
		if off+n == len(data) {
			packet[3] = 1
		}
		binary.LittleEndian.PutUint16(packet[4:6], uint16(i))
		binary.LittleEndian.PutUint16(packet[6:8], uint16(n))
		copy(packet[8:], data[off:off+n])
		if err := write(packet[:]); err != nil {
			return fmt.Errorf("report %d: %w", i, err)
		}
		off += n
	}
	return nil
}

type frameEncoder struct {
	image *image.RGBA
	jpeg  bytes.Buffer
}

// The returned bytes are valid until the next encode.
func (e *frameEncoder) encode(frame []uint32) ([]byte, error) {
	if len(frame) != displaySize*displaySize {
		return nil, fmt.Errorf("invalid frame size")
	}
	if e.image == nil {
		e.image = image.NewRGBA(image.Rect(0, 0, displaySize, displaySize))
	}
	pixels := e.image.Pix
	for i, c := range frame {
		j := i * 4
		pixels[j] = byte(c >> 16)
		pixels[j+1] = byte(c >> 8)
		pixels[j+2] = byte(c)
		pixels[j+3] = 255
	}
	e.jpeg.Reset()
	err := jpeg.Encode(&e.jpeg, e.image, &jpeg.Options{Quality: jpegQuality})
	return e.jpeg.Bytes(), err
}

// 最新画像だけを共有する。描画側はUSBの完了を待たない。
type frameMailbox struct {
	mu         sync.Mutex
	pixels     []uint32
	generation uint64
}

func (m *frameMailbox) publish(p []uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.Equal(m.pixels, p) {
		return
	}
	if len(m.pixels) != len(p) {
		m.pixels = make([]uint32, len(p))
	}
	copy(m.pixels, p)
	m.generation++
}
func (m *frameMailbox) latest(dst []uint32, after uint64) (uint64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.generation == 0 || m.generation == after || len(dst) != len(m.pixels) {
		return after, false
	}
	copy(dst, m.pixels)
	return m.generation, true
}

type lcdDevice interface {
	write([]byte) error
	present() bool
	close()
}
type lcdWorker struct {
	mailbox frameMailbox
	stop    chan struct{}
	done    chan struct{}
	mu      sync.Mutex
	status  string
}

func newLCDWorker() *lcdWorker {
	return &lcdWorker{stop: make(chan struct{}), done: make(chan struct{}), status: "LCD: 検出中"}
}
func (w *lcdWorker) getStatus() string  { w.mu.Lock(); defer w.mu.Unlock(); return w.status }
func (w *lcdWorker) setStatus(s string) { w.mu.Lock(); w.status = s; w.mu.Unlock() }
func (w *lcdWorker) run(open func() (lcdDevice, error), logf func(string, ...any)) {
	defer close(w.done)
	ticker := time.NewTicker(framePeriod)
	defer ticker.Stop()
	var dev lcdDevice
	defer func() {
		if dev != nil {
			dev.close()
		}
	}()
	var lastGeneration uint64
	var nextConnect, nextCheck time.Time
	var previousError string
	snapshot := make([]uint32, displaySize*displaySize)
	var encoder frameEncoder
	fail := func(err error) {
		if dev != nil {
			dev.close()
			dev = nil
		}
		nextConnect = time.Now().Add(2 * time.Second)
		if err.Error() != previousError {
			logf("LCD: %v", err)
			previousError = err.Error()
		}
		if errors.Is(err, errLCDBusy) {
			w.setStatus("LCD: 使用中")
		} else {
			w.setStatus("LCD: 待機中")
		}
	}
	for {
		select {
		case <-w.stop:
			return
		case <-ticker.C:
		}
		if dev == nil {
			if time.Now().Before(nextConnect) {
				continue
			}
			d, err := open()
			if err != nil {
				fail(err)
				continue
			}
			dev = d
			lastGeneration = 0
			nextCheck = time.Now().Add(2 * time.Second)
			w.setStatus("LCD: 接続中")
			logf("LCD interface opened")
			previousError = ""
		}
		if time.Now().After(nextCheck) {
			nextCheck = time.Now().Add(2 * time.Second)
			if !dev.present() {
				fail(fmt.Errorf("LCD disconnected or interface selection changed"))
				continue
			}
		}
		gen, ok := w.mailbox.latest(snapshot, lastGeneration)
		if !ok {
			continue
		}
		data, err := encoder.encode(snapshot)
		if err == nil {
			err = sendJPEG(data, func(p []byte) error {
				select {
				case <-w.stop:
					return fmt.Errorf("stopping")
				default:
					return dev.write(p)
				}
			})
		}
		if err != nil {
			fail(err)
			continue
		}
		lastGeneration = gen
		w.setStatus("LCD: 同期中")
	}
}
