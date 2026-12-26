package service

import (
	"bytes"
	"fmt"
	"math"
	"os/exec"
)

const (
	WaveformBars       = 64
	WaveformSampleRate = 8000
)

// AudioWaveform decodes any audio ffmpeg understands and returns the 64-bar
// waveform WhatsApp draws for voice notes (each bar 0-100) and the duration
// in whole seconds.
func AudioWaveform(in []byte) (waveform []byte, seconds uint32, err error) {
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-i", "pipe:0",
		"-f", "s16le", "-ac", "1", "-ar", fmt.Sprint(WaveformSampleRate), "pipe:1")
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, 0, fmt.Errorf("ffmpeg: %v: %s", err, stderr.String())
	}
	raw := stdout.Bytes()
	samples := make([]int16, len(raw)/2)
	for i := range samples {
		samples[i] = int16(uint16(raw[2*i]) | uint16(raw[2*i+1])<<8)
	}
	waveform = WaveformFromPCM(samples)
	seconds = uint32(math.Ceil(float64(len(samples)) / WaveformSampleRate))
	return waveform, seconds, nil
}

// WaveformFromPCM reduces samples to WaveformBars RMS bars scaled so the loudest is 100.
func WaveformFromPCM(samples []int16) []byte {
	if len(samples) == 0 {
		return nil
	}
	bars := make([]float64, WaveformBars)
	var peak float64
	for i := range bars {
		from := i * len(samples) / WaveformBars
		to := (i + 1) * len(samples) / WaveformBars
		if to <= from {
			to = from + 1
		}
		if to > len(samples) {
			to = len(samples)
		}
		var sum float64
		for _, v := range samples[from:to] {
			f := float64(v)
			sum += f * f
		}
		bars[i] = math.Sqrt(sum / float64(to-from))
		if bars[i] > peak {
			peak = bars[i]
		}
	}
	out := make([]byte, WaveformBars)
	if peak == 0 {
		return out
	}
	for i, b := range bars {
		out[i] = byte(math.Round(math.Sqrt(b/peak) * 100))
	}
	return out
}
