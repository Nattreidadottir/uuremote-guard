package main

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
	"unsafe"
)

// Alarm plays a synthesized alert tone through waveOut (PCM 16-bit stereo).
// Volume is adjusted in software only: system / other apps' volume is never touched.
type Alarm struct {
	mu      sync.Mutex
	hwo     uintptr
	bufs    [][]byte
	hdrs    []waveHdr
	prep    []bool
	playing bool
	vol     int
	stopCh  chan struct{}
	doneCh  chan struct{}
}

func newAlarm() *Alarm { return &Alarm{} }

const alarmSampleRate = 44100

// synthAlarm builds one loop (1.2 s) of the alert tone scaled by volume (0..100).
func synthAlarm(volume int) []byte {
	if volume < 0 {
		volume = 0
	}
	if volume > 100 {
		volume = 100
	}
	gain := float64(volume) / 100.0
	const durMs = 1200
	n := alarmSampleRate * durMs / 1000
	buf := make([]byte, n*4)

	type beep struct {
		startMs, endMs float64
		freq           float64
	}
	beeps := []beep{
		{0, 95, 880}, {140, 235, 880}, {280, 375, 880},
		{480, 575, 1174.66}, {620, 715, 1174.66}, {760, 855, 1174.66},
	}
	for i := 0; i < n; i++ {
		tMs := float64(i) * 1000.0 / alarmSampleRate
		v := 0.0
		for _, b := range beeps {
			if tMs >= b.startMs && tMs < b.endMs {
				tt := (tMs - b.startMs) / 1000.0
				// envelope: 6ms attack, 35ms release
				env := 1.0
				if tMs-b.startMs < 6 {
					env = (tMs - b.startMs) / 6
				}
				if b.endMs-tMs < 35 {
					env = math.Min(env, (b.endMs-tMs)/35)
				}
				ph := 2 * math.Pi * b.freq * tt
				x := math.Sin(ph) + 0.28*math.Sin(2*ph) + 0.10*math.Sin(3*ph)
				v = x * env * 0.34
				break
			}
		}
		s := int16(math.Max(-1, math.Min(1, v*gain)) * 32767)
		off := i * 4
		binary.LittleEndian.PutUint16(buf[off:], uint16(s))
		binary.LittleEndian.PutUint16(buf[off+2:], uint16(s))
	}
	return buf
}

// Start begins looping the alarm at the given volume.
func (al *Alarm) Start(volume int) {
	al.mu.Lock()
	defer al.mu.Unlock()
	al.stopLocked()
	al.vol = volume
	wfx := waveFormatEx{
		FormatTag:      1,
		Channels:       2,
		SamplesPerSec:  alarmSampleRate,
		AvgBytesPerSec: alarmSampleRate * 4,
		BlockAlign:     4,
		BitsPerSample:  16,
	}
	var hwo uintptr
	r, _, _ := pwaveOutOpen.Call(uintptr(unsafe.Pointer(&hwo)), 0xFFFFFFFF, uintptr(unsafe.Pointer(&wfx)), 0, 0, 0)
	if r != 0 || hwo == 0 {
		logf("sound: waveOutOpen failed (code %d)", r)
		return
	}
	base := synthAlarm(volume)
	al.hwo = hwo
	al.playing = true
	al.bufs = al.bufs[:0]
	al.hdrs = al.hdrs[:0]
	al.prep = al.prep[:0]
	for i := 0; i < 3; i++ {
		b := make([]byte, len(base))
		copy(b, base)
		h := waveHdr{Data: uintptr(unsafe.Pointer(&b[0])), BufferLength: uint32(len(b))}
		al.bufs = append(al.bufs, b)
		al.hdrs = append(al.hdrs, h)
		al.prep = append(al.prep, false)
	}
	for i := range al.hdrs {
		if r, _, _ := pwaveOutPrepareHeader.Call(hwo, uintptr(unsafe.Pointer(&al.hdrs[i])), unsafe.Sizeof(waveHdr{})); r == 0 {
			al.prep[i] = true
			pwaveOutWrite.Call(hwo, uintptr(unsafe.Pointer(&al.hdrs[i])), unsafe.Sizeof(waveHdr{}))
		}
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	al.stopCh = stopCh
	al.doneCh = doneCh
	go func() {
		defer close(doneCh)
		t := time.NewTicker(25 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-t.C:
				for i := range al.hdrs {
					if al.prep[i] && al.hdrs[i].Flags&1 != 0 && al.hdrs[i].Flags&0x10 == 0 { // DONE and not INQUEUE
						al.hdrs[i].Flags &^= 1
						pwaveOutWrite.Call(al.hwo, uintptr(unsafe.Pointer(&al.hdrs[i])), unsafe.Sizeof(waveHdr{}))
					}
				}
			}
		}
	}()
}

func (al *Alarm) stopLocked() {
	if !al.playing || al.hwo == 0 {
		al.playing = false
		return
	}
	hwo := al.hwo
	if al.stopCh != nil {
		close(al.stopCh)
		al.stopCh = nil
	}
	if al.doneCh != nil {
		<-al.doneCh
		al.doneCh = nil
	}
	pwaveOutReset.Call(hwo)
	for i := range al.hdrs {
		if al.prep[i] {
			pwaveOutUnprepareHeader.Call(hwo, uintptr(unsafe.Pointer(&al.hdrs[i])), unsafe.Sizeof(waveHdr{}))
			al.prep[i] = false
		}
	}
	pwaveOutClose.Call(hwo)
	al.hwo = 0
	al.playing = false
	al.bufs = nil
	al.hdrs = nil
}

// Stop halts playback immediately.
func (al *Alarm) Stop() {
	al.mu.Lock()
	defer al.mu.Unlock()
	al.stopLocked()
}

// IsPlaying reports whether the alarm is currently looping.
func (al *Alarm) IsPlaying() bool {
	al.mu.Lock()
	defer al.mu.Unlock()
	return al.playing
}

// Preview plays one loop of the alarm at the given volume then stops.
func (al *Alarm) Preview(volume int) {
	al.Start(volume)
	time.AfterFunc(1250*time.Millisecond, func() {
		al.mu.Lock()
		defer al.mu.Unlock()
		al.stopLocked()
	})
}
