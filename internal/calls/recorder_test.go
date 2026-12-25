package calls

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/voice"
)

func TestAClosedRecordingTakesNoMoreSound(t *testing.T) {
	t.Parallel()
	e := setup(t)
	r := e.svc.newRecorder("tc_closed", "recording", MaxRecording, true)
	quiet, loud := make([]int16, voice.FrameSamples), make([]int16, voice.FrameSamples)
	for i := range loud {
		quiet[i], loud[i] = 100, 20000
	}
	r.add(0, quiet)
	r.add(1, quiet)
	if err := r.close(); err != nil {
		t.Fatal(err)
	}
	before, n := r.peaks.Values(), r.samples()
	r.add(0, loud)
	r.add(1, loud)
	if got := r.peaks.Values(); !slices.Equal(got, before) || r.samples() != n || r.err != nil {
		t.Fatalf("peaks %v, before %v; samples %d, before %d; err %v", got, before, r.samples(), n, r.err)
	}
}
