// Package hear finds the phrases in sound and has them written down one after another: the listening of the panel's
// voice, of captions and of calls. It decides where a phrase ends and never what it means.
package hear

import (
	"math"
)

const (
	// Rate is the only sample rate the panel sends: 16 kHz, mono, signed 16-bit little-endian.
	Rate         = 16000
	FrameSamples = Rate / 50
	frameMs      = 20

	// MaxMessage is the most one binary message may carry: a second of sound.
	MaxMessage = Rate * 2
	// MaxPhrase is the longest phrase sent to the model; a longer one is cut there and sent.
	MaxPhrase = 30 * Rate

	preRollMs = 300
	startMs   = 60
	shortest  = 200
	quietest  = 300
	overNoise = 3.0
	noiseRise = 0.02
	noiseFall = 0.2
	// noiseCreep lets a room that got louder for good end a phrase after some seconds, slowly enough that a voice
	// does not count as the room.
	noiseCreep = 0.001
)

// Endpointer finds where a phrase starts and ends from the loudness of 20 ms frames: louder than the room for a
// moment, then quiet for EndMs. It is an energy detector, not a recogniser: a cough starts a phrase, and a quiet voice
// in a loud room may never start one.
type Endpointer struct {
	EndMs int
	// MaxMs cuts a phrase that goes on longer; 0 is MaxPhrase.
	MaxMs int

	part     []int16
	pre      []int16
	phrase   []int16
	noise    float64
	voiced   int
	quietMs  int
	speaking bool
	spoken   int
}

// Result is what one Push found: a phrase that started, and the samples of each that ended.
type Result struct {
	Started bool
	Ended   [][]int16
}

func level(frame []int16) float64 {
	var sum float64
	for _, v := range frame {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(frame)))
}

func (e *Endpointer) limit() float64 { return math.Max(quietest, e.noise*overNoise) }

// Push takes samples in any slices and answers with what they completed.
func (e *Endpointer) Push(samples []int16) Result {
	var r Result
	e.part = append(e.part, samples...)
	for len(e.part) >= FrameSamples {
		frame := e.part[:FrameSamples]
		e.frame(frame, &r)
		e.part = e.part[FrameSamples:]
	}
	e.part = append([]int16(nil), e.part...)
	return r
}

// Speaking is the phrase so far, nil while nobody speaks. The next Push changes it.
func (e *Endpointer) Speaking() []int16 {
	if !e.speaking {
		return nil
	}
	return e.phrase
}

func (e *Endpointer) learn(l float64) {
	switch {
	case e.noise == 0:
		e.noise = l
	case l < e.noise:
		e.noise += (l - e.noise) * noiseFall
	default:
		e.noise += (l - e.noise) * noiseRise
	}
}

func (e *Endpointer) frame(frame []int16, r *Result) {
	l := level(frame)
	loud := l > e.limit()
	if !loud {
		e.learn(l)
	} else {
		e.noise += (l - e.noise) * noiseCreep
	}
	if !e.speaking {
		e.pre = append(e.pre, frame...)
		if over := len(e.pre) - preRollMs*Rate/1000; over > 0 {
			e.pre = e.pre[over:]
		}
		if !loud {
			e.voiced = 0
			return
		}
		if e.voiced++; e.voiced*frameMs < startMs {
			return
		}
		e.speaking, e.quietMs, e.spoken = true, 0, e.voiced*frameMs
		e.phrase = append(e.phrase[:0], e.pre...)
		e.pre = e.pre[:0]
		r.Started = true
		return
	}
	e.phrase = append(e.phrase, frame...)
	if loud {
		e.quietMs = 0
		e.spoken += frameMs
	} else {
		e.quietMs += frameMs
	}
	end, longest := max(e.EndMs, 100), MaxPhrase
	if e.MaxMs > 0 {
		longest = min(e.MaxMs*Rate/1000, MaxPhrase)
	}
	if e.quietMs >= end || len(e.phrase) >= longest {
		if e.spoken >= shortest {
			r.Ended = append(r.Ended, append([]int16(nil), e.phrase...))
		}
		e.speaking, e.voiced, e.phrase = false, 0, e.phrase[:0]
	}
}

// Reset forgets the phrase in progress and keeps what it learnt of the room.
func (e *Endpointer) Reset() {
	e.part, e.pre, e.phrase = e.part[:0], e.pre[:0], e.phrase[:0]
	e.voiced, e.quietMs, e.spoken, e.speaking = 0, 0, 0, false
}

// Heard says whether a recording holds enough loud frames to be worth sending: push to talk needs no endpoint, but a
// press without a word should not cost a call.
func Heard(samples []int16) bool {
	e := Endpointer{}
	loud := 0
	for i := 0; i+FrameSamples <= len(samples); i += FrameSamples {
		l := level(samples[i : i+FrameSamples])
		if l > e.limit() {
			loud++
		} else {
			e.learn(l)
		}
	}
	return loud*frameMs >= shortest
}
