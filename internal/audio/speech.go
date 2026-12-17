package audio

import (
	"math"
	"slices"
)

const (
	FrameSamples = SampleRate / 50

	quietest  = 180
	overNoise = 2.5
	pauseGap  = 10

	underLoudest = 4
	shortestOn   = 6
	steadyOver   = 3
	steady       = 0.1
)

// Span is a stretch of frames, To not included.
type Span struct{ From, To int }

// Level is the loudness (RMS) of samples.
func Level(samples []int16) int32 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, v := range samples {
		sum += float64(v) * float64(v)
	}
	return int32(math.Sqrt(sum / float64(len(samples))))
}

// Speech finds where somebody may be speaking: louder than the line's own noise, longer than a click, and not as even
// as a tone or a hiss. It errs towards speech, but a voice buried in noise is left out.
func Speech(levels []int32) []Span {
	if len(levels) == 0 {
		return nil
	}
	sorted := slices.Clone(levels)
	slices.Sort(sorted)
	// Somebody who never pauses leaves no noise to measure, so the limit also stays well under the loudest.
	noise, loudest := sorted[len(sorted)/10], sorted[len(sorted)*99/100]
	limit := max(quietest, min(int32(overNoise*float64(noise)), loudest/underLoudest))
	var runs []Span
	for i, v := range levels {
		switch {
		case v < limit:
		case len(runs) > 0 && i-runs[len(runs)-1].To <= pauseGap:
			runs[len(runs)-1].To = i + 1
		default:
			runs = append(runs, Span{From: i, To: i + 1})
		}
	}
	return slices.DeleteFunc(runs, func(r Span) bool { return r.To-r.From < shortestOn || even(levels[r.From:r.To]) })
}

// even says whether a run keeps one loudness, as beeps, ringing and noise do and a voice does not.
func even(levels []int32) bool {
	if len(levels) > 2 {
		levels = levels[1 : len(levels)-1]
	}
	// Two tones beat against each other within a frame; a longer run is judged over several, a short word would vanish in them.
	over := 1
	if len(levels) >= pauseGap*2 {
		over = steadyOver
	}
	var blocks []float64
	for i := 0; i < len(levels); i += over {
		part := levels[i:min(i+over, len(levels))]
		var sum float64
		for _, v := range part {
			sum += float64(v)
		}
		blocks = append(blocks, sum/float64(len(part)))
	}
	if len(blocks) < 2 {
		return false
	}
	var mean, dev float64
	for _, b := range blocks {
		mean += b
	}
	mean /= float64(len(blocks))
	for _, b := range blocks {
		dev += (b - mean) * (b - mean)
	}
	return math.Sqrt(dev/float64(len(blocks))) < steady*mean
}
