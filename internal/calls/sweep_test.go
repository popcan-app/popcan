package calls

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/voice"
)

func (e *env) kept(t *testing.T, id string) bool {
	t.Helper()
	_, err := os.Stat(e.svc.mediaPath(id))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

func (e *env) file(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.svc.dir, name), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func otherLine(t *testing.T, e *env) SipTrunk {
	t.Helper()
	return e.trunk(t, SipTrunkInput{Name: "Work SIP", Host: "sip.example.org", Username: "bob", Password: "pw", Number: "+1 555 0102"})
}

func TestALineTakesItsAudioAndNoOther(t *testing.T) {
	w := transcripts(t)
	ctx := t.Context()
	first := w.line
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	w.recorded(t, "tc_b", "recording", talk(2*second, 0.3), talk(2*second, 0.3))
	w.line = otherLine(t, w.env).Line
	w.recorded(t, "tc_c", "voicemail", talk(2*second, 0.3))
	trunks, err := w.svc.Trunks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range trunks {
		if tr.Line == first {
			err = w.svc.DeleteTrunk(ctx, tr.ID)
		}
	}
	if err != nil || w.kept(t, "tc_a") || w.kept(t, "tc_b") || !w.kept(t, "tc_c") {
		t.Fatal(err, w.kept(t, "tc_a"), w.kept(t, "tc_b"), w.kept(t, "tc_c"))
	}
	w.drain(t)
	w.want(t, "tc_c", StateDone, "")
}

func TestALineDeletedDuringARecording(t *testing.T) {
	for _, mode := range []string{TranscribeOff, TranscribeLocal} {
		w := transcripts(t)
		w.set.set(KeyTranscribe, mode)
		ctx := t.Context()
		w.svc.logCall(ctx, "tc_a", w.line, "+15550142", "in", "ringing", "", "")
		c := w.svc.newCall(w.line, "+15550142", "in", "ringing")
		c.id = "tc_a"
		w.svc.add(c)
		r := w.svc.newRecorder(c.id, "voicemail", MaxVoicemail, false)
		r.add(0, talk(second, 0.3))
		trunks, _ := w.svc.Trunks(ctx)
		if err := w.svc.DeleteTrunk(ctx, trunks[0].ID); err != nil {
			t.Fatal(err)
		}
		if !w.kept(t, c.id) {
			t.Fatal("the file went while it was written")
		}
		r.add(0, talk(second, 0.3))
		w.svc.saveMedia(ctx, c.id, r)
		w.svc.remove(c)
		if w.kept(t, c.id) || w.leftovers(t) != 0 {
			t.Fatal("a recording outlived its line, transcribing", mode)
		}
	}
}

func TestALineDeletedWhileItsCallIsWrittenDown(t *testing.T) {
	w := transcripts(t)
	ctx := t.Context()
	w.recorded(t, "tc_a", "voicemail", append(append(talk(40*second, 0.3), quiet(2*second)...), talk(40*second, 0.3)...))
	trunks, _ := w.svc.Trunks(ctx)
	w.ear.say = func(int, ai.AudioCall) (string, error) {
		if err := w.svc.DeleteTrunk(ctx, trunks[0].ID); err != nil {
			t.Error(err)
		}
		return "Too late", nil
	}
	w.drain(t)
	if w.ear.times() != 1 || w.kept(t, "tc_a") || w.leftovers(t) != 0 || len(w.told) != 0 {
		t.Fatal(w.ear.times(), w.kept(t, "tc_a"), w.leftovers(t), w.told)
	}
}

func TestAFailedRemovalIsSweptLater(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root removes files from a read-only directory")
	}
	w := transcripts(t)
	ctx := t.Context()
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	w.recorded(t, "tc_b", "voicemail", talk(2*second, 0.3))
	w.recorded(t, "tc_old", "voicemail", talk(2*second, 0.3))
	if err := w.svc.Delete(ctx, "tc_b"); err != nil || w.kept(t, "tc_b") {
		t.Fatal(err)
	}
	if err := os.Chmod(w.svc.dir, 0o500); err != nil { //nolint:gosec // a directory needs the execute bit
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(w.svc.dir, 0o700) }) //nolint:gosec // as above
	w.clock.Add(100 * 86400)
	w.svc.Prune(ctx)
	trunks, _ := w.svc.Trunks(ctx)
	if err := w.svc.DeleteTrunk(ctx, trunks[0].ID); err != nil {
		t.Fatal(err)
	}
	if !w.kept(t, "tc_a") || !w.kept(t, "tc_old") {
		t.Fatal("the directory was not read-only")
	}
	if err := os.Chmod(w.svc.dir, 0o700); err != nil { //nolint:gosec // as above
		t.Fatal(err)
	}
	w.svc.Sweep(ctx)
	if w.kept(t, "tc_a") || w.kept(t, "tc_old") {
		t.Fatal("a file that could not be removed once is lost")
	}
}

func TestTheSweepKeepsWhatItDoesNotKnow(t *testing.T) {
	w := transcripts(t)
	ctx := t.Context()
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	w.svc.logCall(ctx, "tc_cut", w.line, "+15550142", "in", "failed", "", "")
	for _, name := range []string{"tc_cut.wav", "tc_gone.wav", "notes.wav", "tc_gone.wav.bak", "tc_a b.wav"} {
		w.file(t, name)
	}
	if err := os.Mkdir(w.svc.mediaPath("tc_dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	w.svc.Sweep(stopped)
	if !w.kept(t, "tc_gone") {
		t.Fatal("a file went though the log could not be read")
	}
	w.svc.Sweep(ctx)
	left, err := os.ReadDir(w.svc.dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range left {
		names = append(names, f.Name())
	}
	if len(names) != 5 || w.kept(t, "tc_cut") || w.kept(t, "tc_gone") || !w.kept(t, "tc_a") {
		t.Fatal(names)
	}
	f, _, err := w.svc.Audio(ctx, "tc_a")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if pcm, err := audio.ReadWAV(f, 1<<20); err != nil || len(pcm) != 2*voice.SampleRate {
		t.Fatal(len(pcm), err)
	}
}

func TestARecorderRemovesOnlyItsOwnFile(t *testing.T) {
	w := transcripts(t)
	ctx := t.Context()
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	outside := filepath.Join(filepath.Dir(w.svc.dir), "notes.wav")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"tc_a", "../notes", "tc_/../../notes"} {
		r := w.svc.newRecorder(id, "voicemail", MaxVoicemail, false)
		r.add(0, talk(second, 0.3))
		w.svc.saveMedia(ctx, id, r)
		w.svc.newRecorder(id, "voicemail", MaxVoicemail, false).discard()
		w.svc.removeMedia("../notes")
	}
	if _, err := os.Stat(outside); err != nil || !w.kept(t, "tc_a") {
		t.Fatal("a recording that never started took a file of somebody else", err, w.kept(t, "tc_a"))
	}
}
