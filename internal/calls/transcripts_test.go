package calls

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const second = audio.SampleRate

// talk is a tone that rises and falls like syllables; loud tells speakers apart.
func talk(samples int, loud float64) []int16 {
	out := audio.Tone(220, samples, loud, 0)
	for i := range out {
		out[i] = int16(int(out[i]) * []int{1, 4, 8, 10, 9, 6, 3, 2, 5, 9, 7, 2}[(i/160)%12] / 10)
	}
	return out
}

func quiet(samples int) []int16 { return make([]int16, samples) }

type ear struct {
	mu    sync.Mutex
	heard [][]byte
	local bool
	say   func(n int, r ai.AudioCall) (string, error)
}

func (e *ear) Transcribe(ctx context.Context, c ai.Caller, r ai.AudioCall) (string, int64, error) {
	if err := r.Check(); err != nil {
		return "", 0, err
	}
	if c.Skill != "" || c.Popcan != "calls" || c.Consent == nil {
		return "", 0, errors.New("not Popcan's own call")
	}
	if !c.Consent(ctx, e.local) {
		return "", 0, ai.ErrConsent
	}
	e.mu.Lock()
	e.heard = append(e.heard, r.Audio)
	n, say := len(e.heard), e.say
	e.mu.Unlock()
	if say == nil {
		return fmt.Sprintf("Part %d", n), 1, nil
	}
	out, err := say(n, r)
	return out, 1, err
}

func (e *ear) times() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.heard)
}

func loudness(wav []byte) int32 {
	var top int32
	for i := 44; i+320 <= len(wav); i += 320 {
		pcm := make([]int16, 160)
		for j := range pcm {
			pcm[j] = int16(binary.LittleEndian.Uint16(wav[i+2*j:]))
		}
		top = max(top, audio.Level(pcm))
	}
	return top
}

type written struct {
	*env
	line string
	ear  *ear
	told []Written
}

func transcripts(t *testing.T) *written {
	t.Helper()
	w := &written{env: setup(t), ear: &ear{local: true}}
	w.adopt(t)
	w.line = w.trunk(t, SipTrunkInput{}).Line
	w.set.set(KeyTranscribe, TranscribeLocal)
	return w
}

func (w *written) adopt(t *testing.T) {
	t.Helper()
	w.svc.written = func(_ context.Context, x Written) { w.told = append(w.told, x) }
	w.svc.SetListener(w.ear)
}

// recorded keeps a finished call through the recorder, as the line does.
func (w *written) recorded(t *testing.T, id, kind string, sides ...[]int16) {
	t.Helper()
	w.svc.logCall(t.Context(), id, w.line, "+15550142", "in", "completed", "panel", "")
	r := w.svc.newRecorder(id, kind, MaxRecording, len(sides) == 2 && kind == "recording")
	for i := 0; i < len(sides[0]); i += 160 {
		for side, pcm := range sides {
			r.add(side, pcm[i:min(i+160, len(pcm))])
		}
	}
	w.svc.saveMedia(t.Context(), id, r)
}

func (w *written) drain(t *testing.T) {
	t.Helper()
	for range 50 {
		if !w.svc.nextTranscript(t.Context()) {
			return
		}
	}
	t.Fatal("the queue never ends")
}

func (w *written) transcript(t *testing.T, id string) CallTranscript {
	t.Helper()
	c, err := w.svc.Transcript(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (w *written) want(t *testing.T, id, state, problem string) CallTranscript {
	t.Helper()
	c := w.transcript(t, id)
	if c.State != state || c.Problem != problem {
		t.Fatalf("%s is %s %q, want %s %q", id, c.State, c.Problem, state, problem)
	}
	return c
}

func TestBothSidesAreToldApart(t *testing.T) {
	w := transcripts(t)
	w.ear.say = func(_ int, r ai.AudioCall) (string, error) {
		if loudness(r.Audio) > 6000 {
			return "  Hello,\nthis is Mira ", nil
		}
		return "Who is there?", nil
	}
	them := slices.Concat(quiet(second), talk(2*second, 0.6), quiet(5*second), talk(second, 0.6), quiet(second))
	you := slices.Concat(quiet(5*second), talk(second, 0.1), quiet(4*second))
	w.recorded(t, "tc_a", "recording", them, you)
	w.drain(t)
	c := w.want(t, "tc_a", StateDone, "")
	var got []string
	for _, p := range c.Parts {
		got = append(got, fmt.Sprintf("%s@%d %s", p.Side, p.From, p.Text))
	}
	if strings.Join(got, "|") != "them@1 Hello, this is Mira|you@5 Who is there?|them@8 Hello, this is Mira" {
		t.Fatal(got)
	}
	if len(w.told) != 1 || w.told[0] != (Written{Call: "tc_a", Line: w.line, Kind: "recording"}) {
		t.Fatalf("%+v", w.told)
	}
	w.recorded(t, "tc_v", "voicemail", talk(2*second, 0.3))
	w.set.set(KeyTranscribe, TranscribeOff)
	w.recorded(t, "tc_m", "recording", them, you)
	w.set.set(KeyTranscribe, TranscribeLocal)
	if err := w.svc.Ask(t.Context(), "tc_m"); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
	if c := w.want(t, "tc_v", StateDone, ""); len(c.Parts) != 1 || c.Parts[0].Side != "them" {
		t.Fatal("a voicemail has one side", c.Parts)
	}
}

func TestOneChannelSaysBoth(t *testing.T) {
	w := transcripts(t)
	w.svc.logCall(t.Context(), "tc_old", w.line, "+15550142", "in", "completed", "panel", "")
	r := w.svc.newRecorder("tc_old", "recording", MaxRecording, false)
	for i := 0; i < 2*second; i += 160 {
		r.add(0, talk(2*second, 0.3)[i:i+160])
		r.add(1, quiet(160))
	}
	w.svc.saveMedia(t.Context(), "tc_old", r)
	w.drain(t)
	if c := w.want(t, "tc_old", StateDone, ""); c.Parts[0].Side != "both" {
		t.Fatal(c.Parts)
	}
}

func TestNothingIsSentUnlessTheOwnerTurnedItOn(t *testing.T) {
	w := transcripts(t)
	w.set.set(KeyTranscribe, "")
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	w.drain(t)
	if _, err := w.svc.Transcript(t.Context(), "tc_a"); !errors.Is(err, ErrNotFound) || w.ear.times() != 0 {
		t.Fatal("written down while off", err)
	}
	if err := w.svc.Ask(t.Context(), "tc_a"); !errors.Is(err, ErrOff) {
		t.Fatal(err)
	}
	w.set.set(KeyTranscribe, TranscribeLocal)
	w.ear.local = false
	if err := w.svc.Ask(t.Context(), "tc_a"); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
	w.want(t, "tc_a", StateWaiting, "consent")
	if w.ear.times() != 0 {
		t.Fatal("a recording left the network with consent for a model at home only")
	}
	w.set.set(KeyTranscribe, TranscribeAny)
	w.svc.TranscriptsChanged(t.Context())
	w.drain(t)
	w.want(t, "tc_a", StateDone, "")

	w.ear.say = func(n int, _ ai.AudioCall) (string, error) {
		w.set.set(KeyTranscribe, TranscribeOff)
		return fmt.Sprint("Words ", n), nil
	}
	long := slices.Concat(talk(40*second, 0.3), quiet(2*second), talk(40*second, 0.3))
	w.recorded(t, "tc_b", "voicemail", long)
	before := w.ear.times()
	w.drain(t)
	w.drain(t)
	if c := w.want(t, "tc_b", StateFailed, "off"); len(c.Parts) != 1 || w.ear.times() != before+1 {
		t.Fatal("more was sent after the switch went off", w.ear.times()-before)
	}
	w.set.set(KeyTranscribe, TranscribeAny)
	if err := w.svc.Ask(t.Context(), "tc_b"); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
	w.set.set(KeyTranscribe, TranscribeAny)
	if c := w.want(t, "tc_b", StateDone, ""); len(c.Parts) != 2 || w.ear.times() != before+2 {
		t.Fatal("it did not go on where it stopped", len(c.Parts), w.ear.times()-before)
	}
}

func TestARestartGoesOnAndPaysOnce(t *testing.T) {
	w := transcripts(t)
	w.recorded(t, "tc_a", "voicemail", slices.Concat(talk(40*second, 0.3), quiet(2*second), talk(40*second, 0.3), quiet(2*second), talk(40*second, 0.3)))
	ctx, stop := context.WithCancel(t.Context())
	w.ear.say = func(n int, _ ai.AudioCall) (string, error) {
		if n == 2 {
			stop()
		}
		return fmt.Sprint("Words ", n), nil
	}
	if w.svc.nextTranscript(ctx) {
		t.Fatal("went on after the stop")
	}
	w.want(t, "tc_a", StateWaiting, "")
	dir := w.svc.dir
	w.svc = New(Options{Store: w.st, Secrets: w.sec, Phone: w.phone, Settings: w.set, Dir: dir, Now: w.svc.now})
	w.adopt(t)
	w.drain(t)
	c := w.want(t, "tc_a", StateDone, "")
	if len(c.Parts) != 3 || w.ear.times() != 3 {
		t.Fatalf("%d parts, %d requests", len(c.Parts), w.ear.times())
	}
	w.drain(t)
	if w.ear.times() != 3 || len(w.told) != 1 {
		t.Fatal("written down twice", w.ear.times(), w.told)
	}
}

func TestAnUntoldTranscriptIsToldAfterARestart(t *testing.T) {
	w := transcripts(t)
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	w.drain(t)
	if _, err := w.st.DB.ExecContext(t.Context(), "UPDATE call_transcripts SET told = 0"); err != nil {
		t.Fatal(err)
	}
	w.told = nil
	w.drain(t)
	if len(w.told) != 1 {
		t.Fatal(w.told)
	}
}

func TestNobodySpoke(t *testing.T) {
	w := transcripts(t)
	beep := audio.Tone(1000, second/2, 0.4, 0)
	w.recorded(t, "tc_a", "voicemail", slices.Concat(quiet(2*second), beep, quiet(second), beep, quiet(2*second)))
	w.drain(t)
	if c := w.want(t, "tc_a", StateSilent, ""); len(c.Parts) != 0 || w.ear.times() != 0 {
		t.Fatal("a call without speech was sent", w.ear.times())
	}
	for i, invented := range []string{"", " \n", "...", "[BLANK_AUDIO]", "(silence) [music]", "Thanks for watching!", "Субтитры сделал DimaTorzok", "♪"} {
		id := fmt.Sprintf("tc_n%d", i)
		w.ear.say = func(int, ai.AudioCall) (string, error) { return invented, nil }
		w.recorded(t, id, "voicemail", talk(2*second, 0.3))
		w.drain(t)
		if c := w.want(t, id, StateSilent, ""); len(c.Parts) != 0 {
			t.Errorf("%q was kept: %v", invented, c.Parts)
		}
	}
	w.ear.say = func(int, ai.AudioCall) (string, error) { return strings.Repeat("and so on ", 500), nil }
	w.recorded(t, "tc_loop", "voicemail", talk(2*second, 0.3))
	w.drain(t)
	w.want(t, "tc_loop", StateFailed, "refused")
	if len(w.told) != 0 {
		t.Fatal("told about nothing", w.told)
	}
}

func TestProblems(t *testing.T) {
	for name, c := range map[string]struct {
		err            error
		state, problem string
		sent           int
		after          time.Duration
	}{
		"unset":    {ai.ErrUnset, StateWaiting, "unset", 1, recheck},
		"key":      {ai.ErrKey, StateWaiting, "key", 1, recheck},
		"budget":   {ai.ErrBudget, StateWaiting, "budget", 1, recheck},
		"busy":     {ai.ErrBusy, StateWaiting, "busy", 1, time.Minute},
		"failed":   {ai.ErrFailed, StateWaiting, "provider", 1, time.Minute},
		"timeout":  {ai.ErrTimeout, StateWaiting, "provider", 1, time.Minute},
		"auth":     {ai.ErrAuth, StateFailed, "key", 1, 0},
		"rejected": {ai.ErrRejected, StateFailed, "rejected", 1, 0},
		"refused":  {ai.ErrRefused, StateFailed, "refused", 1, 0},
		"secret":   {ai.ErrSecret, StateFailed, "refused", 1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			w := transcripts(t)
			bad := true
			w.ear.say = func(int, ai.AudioCall) (string, error) {
				if bad {
					return "", c.err
				}
				return "Better now", nil
			}
			w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
			w.drain(t)
			w.want(t, "tc_a", c.state, c.problem)
			if w.ear.times() != c.sent {
				t.Fatal(w.ear.times())
			}
			bad = false
			if c.after > 0 {
				w.clock.Add(int64(c.after/time.Second) - 1)
				w.drain(t)
				w.want(t, "tc_a", c.state, c.problem)
				w.clock.Add(1)
			} else if err := w.svc.Ask(t.Context(), "tc_a"); err != nil {
				t.Fatal(err)
			}
			w.drain(t)
			w.want(t, "tc_a", StateDone, "")
		})
	}
}

func TestRetriesEnd(t *testing.T) {
	w := transcripts(t)
	w.ear.say = func(int, ai.AudioCall) (string, error) { return "", ai.ErrFailed }
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	for range 20 {
		w.drain(t)
		w.clock.Add(3 * 3600)
	}
	w.want(t, "tc_a", StateFailed, "provider")
	if w.ear.times() != len(retries)+1 {
		t.Fatal(w.ear.times())
	}
	w.ear.say = func(int, ai.AudioCall) (string, error) { return "", ai.ErrBudget }
	w.recorded(t, "tc_b", "voicemail", talk(2*second, 0.3))
	w.drain(t)
	w.clock.Add(8 * 86400)
	w.drain(t)
	w.want(t, "tc_b", StateFailed, "budget")
}

func TestNothingIsSentThatCannotBeKept(t *testing.T) {
	w := transcripts(t)
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	if _, err := w.st.DB.ExecContext(t.Context(), "CREATE TRIGGER full BEFORE UPDATE ON call_transcripts BEGIN SELECT RAISE(FAIL, 'disk full'); END"); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
	if w.ear.times() != 0 {
		t.Fatal("sent without a place for the answer", w.ear.times())
	}
}

func TestAskAgain(t *testing.T) {
	w := transcripts(t)
	ctx := t.Context()
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	if err := w.svc.Ask(ctx, "tc_a"); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
	if w.ear.times() != 1 {
		t.Fatal("asking for a waiting one sent it twice")
	}
	if err := w.svc.Ask(ctx, "tc_a"); err != nil {
		t.Fatal(err)
	}
	if c := w.want(t, "tc_a", StateWaiting, ""); len(c.Parts) != 0 {
		t.Fatal("the old text stayed next to the new one")
	}
	w.drain(t)
	if c := w.want(t, "tc_a", StateDone, ""); len(c.Parts) != 1 || c.Parts[0].Text != "Part 2" || len(w.told) != 2 {
		t.Fatal(c.Parts, w.told)
	}
	for _, id := range []string{"tc_none", "", "tc_../x"} {
		if err := w.svc.Ask(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
	}
	w.svc.logCall(ctx, "tc_bare", w.line, "+15550142", "in", "missed", "", "")
	if err := w.svc.Ask(ctx, "tc_bare"); !errors.Is(err, ErrNotFound) {
		t.Fatal("a call without a recording", err)
	}
	if err := os.Remove(w.svc.mediaPath("tc_a")); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Ask(ctx, "tc_a"); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
	w.want(t, "tc_a", StateFailed, "gone")
}

func (w *written) leftovers(t *testing.T) int {
	t.Helper()
	var n int
	if err := w.st.DB.QueryRowContext(t.Context(), "SELECT (SELECT COUNT(*) FROM call_transcripts) + (SELECT COUNT(*) FROM call_transcript_parts)").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDeletedWithTheCall(t *testing.T) {
	w := transcripts(t)
	ctx := t.Context()
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	w.drain(t)
	if err := w.svc.Delete(ctx, "tc_a"); err != nil || w.leftovers(t) != 0 {
		t.Fatal(err, w.leftovers(t))
	}
	w.recorded(t, "tc_b", "voicemail", talk(2*second, 0.3))
	w.drain(t)
	w.clock.Add(100 * 86400)
	w.svc.Prune(ctx)
	if w.leftovers(t) != 0 {
		t.Fatal("the text outlived its recording")
	}
	long := slices.Concat(talk(40*second, 0.3), quiet(2*second), talk(40*second, 0.3))
	w.recorded(t, "tc_c", "voicemail", long)
	w.ear.say = func(int, ai.AudioCall) (string, error) {
		if err := w.svc.Delete(ctx, "tc_c"); err != nil {
			t.Error(err)
		}
		return "Too late", nil
	}
	before := w.ear.times()
	w.drain(t)
	if w.leftovers(t) != 0 || w.ear.times() != before+1 || len(w.told) != 2 {
		t.Fatal("a deleted call went on", w.ear.times()-before, w.told)
	}
	w.ear.say = nil
	w.recorded(t, "tc_d", "voicemail", talk(2*second, 0.3))
	w.drain(t)
	trunks, _ := w.svc.Trunks(ctx)
	if err := w.svc.DeleteTrunk(ctx, trunks[0].ID); err != nil || w.leftovers(t) != 0 {
		t.Fatal("the text outlived its line", err, w.leftovers(t))
	}
}

func TestDeletingStopsTheRequestOnItsWay(t *testing.T) {
	w := transcripts(t)
	started, ended := make(chan struct{}), make(chan struct{})
	w.svc.SetListener(listenerFunc(func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		close(ended)
		return "", ctx.Err()
	}))
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	done := make(chan struct{})
	go func() { defer close(done); w.svc.nextTranscript(context.Background()) }()
	<-started
	if c := w.transcript(t, "tc_a"); c.State != StateWriting {
		t.Fatal(c.State)
	}
	if err := w.svc.Delete(t.Context(), "tc_a"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the recording of a deleted call kept going out")
	}
	<-done
}

type listenerFunc func(ctx context.Context) (string, error)

func (f listenerFunc) Transcribe(ctx context.Context, _ ai.Caller, _ ai.AudioCall) (string, int64, error) {
	s, err := f(ctx)
	return s, 0, err
}

func TestSearch(t *testing.T) {
	w := transcripts(t)
	ctx := t.Context()
	text := ""
	w.ear.say = func(int, ai.AudioCall) (string, error) { return text, nil }
	for id, s := range map[string]string{"tc_a": "Ваша Посылка приехала, код от двери 100%", "tc_b": strings.Repeat("bla ", 60) + "the plumber comes on Friday"} {
		text = s
		w.recorded(t, id, "voicemail", talk(10*second, 0.3))
		w.drain(t)
	}
	w.svc.logCall(ctx, "tc_c", w.line, "+15550777", "in", "missed", "", "")
	for q, want := range map[string]string{
		"посылка": "tc_a", "PLUMBER": "tc_b", "100%": "tc_a", "%": "tc_a", "_": "", "' OR 1=1 --": "", "555 0777": "tc_c", "okafor": "tc_a tc_b", "xyz": "", " ": "tc_a tc_b tc_c",
	} {
		p, err := w.svc.List(ctx, ListInput{Query: q})
		if err != nil {
			t.Fatal(q, err)
		}
		var got []string
		for _, c := range p.Items {
			got = append(got, c.ID)
		}
		slices.Sort(got)
		if strings.Join(got, " ") != want {
			t.Errorf("%q found %v, want %s", q, got, want)
		}
	}
	p, _ := w.svc.List(ctx, ListInput{Query: "plumber"})
	if b := p.Items[0].Transcript; b == nil || !strings.HasPrefix(b.Excerpt, "…") || !strings.Contains(b.Excerpt, "plumber comes") || !b.More {
		t.Fatalf("%+v", b)
	}
	if _, err := w.svc.List(ctx, ListInput{Query: strings.Repeat("a", MaxQuery+1)}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := w.svc.List(ctx, ListInput{Query: "a\x00b"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestAgentsReadCallsOnlyWithTheOwnersWord(t *testing.T) {
	w := transcripts(t)
	ctx := t.Context()
	w.ear.say = func(n int, _ ai.AudioCall) (string, error) { return fmt.Sprint(n, strings.Repeat(" word", 300)), nil }
	long := []int16{}
	for range 60 {
		long = append(append(long, talk(50*second, 0.3)...), quiet(2*second)...)
	}
	w.recorded(t, "tc_a", "recording", long, quiet(len(long)))
	w.drain(t)
	if _, err := w.svc.AgentCalls(ctx, false, "", 0); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if _, err := w.svc.AgentTranscript(ctx, false, "tc_a", 0); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	w.svc.agentsMay = func(context.Context) bool { return true }
	l, err := w.svc.AgentCalls(ctx, false, "word", 0)
	if err != nil || len(l) != 1 || l[0].Transcript != StateDone || l[0].Recorded != "recording" || l[0].Excerpt == "" {
		t.Fatalf("%+v %v", l, err)
	}
	whole := w.transcript(t, "tc_a")
	var parts []TranscriptPart
	pages := 0
	for from := 0; ; pages++ {
		p, err := w.svc.AgentTranscript(ctx, false, "tc_a", from)
		if err != nil {
			t.Fatal(err)
		}
		parts = append(parts, p.Parts...)
		if from = p.Next; from == 0 {
			break
		}
	}
	if pages < 1 || !slices.Equal(parts, whole.Parts) {
		t.Fatal(pages, len(parts), len(whole.Parts))
	}
	for _, from := range []int{-1, 1 << 30} {
		if p, err := w.svc.AgentTranscript(ctx, true, "tc_a", from); from < 0 && !errors.Is(err, ErrInvalid) || from > 0 && (err != nil || len(p.Parts) != 0) {
			t.Error(from, p, err)
		}
	}
}

func TestTranscriptAPI(t *testing.T) {
	e := setupHTTP(t)
	w := &written{env: e, ear: &ear{local: true}}
	w.adopt(t)
	w.line = w.trunk(t, SipTrunkInput{}).Line
	if status, _ := e.a.Do(http.MethodPost, "/api/v1/calls/tc_a/transcript", ""); status != 409 {
		t.Fatal("asked while off", status)
	}
	w.set.set(KeyTranscribe, TranscribeLocal)
	them, you := slices.Concat(talk(second, 0.5), quiet(second)), slices.Concat(quiet(second), talk(second, 0.2))
	w.recorded(t, "tc_a", "recording", them, you)
	w.drain(t)
	if status, body := e.a.Do(http.MethodGet, "/api/v1/calls?q=part", ""); status != 200 || !strings.Contains(body, `"excerpt":"Part 1\nPart 2"`) {
		t.Fatal(status, body)
	}
	if status, body := e.a.Do(http.MethodGet, "/api/v1/calls/tc_a/transcript", ""); status != 200 || !strings.Contains(body, `"side":"you"`) {
		t.Fatal(status, body)
	}
	if status, _ := e.a.Do(http.MethodPost, "/api/v1/calls/tc_a/transcript", ""); status != 204 {
		t.Fatal(status)
	}
	w.drain(t)
	status, wav := e.a.Do(http.MethodGet, "/api/v1/calls/tc_a/audio", "")
	pcm, err := audio.ReadWAV(strings.NewReader(wav), 1<<20)
	if status != 200 || err != nil || !slices.Equal(pcm, audio.Mix(them, you)) {
		t.Fatal("the player does not get both sides in one channel", status, len(pcm), err)
	}
	_, tok, err := e.a.Auth.CreateAPIToken(t.Context(), "agent", []string{"numbers.read", "numbers.write"})
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := e.a.Auth.CreateAPIToken(t.Context(), "mail", []string{"mail.read"})
	if err != nil {
		t.Fatal(err)
	}
	owner := e.a.Token
	e.a.Token = tok
	if status, _ := e.a.Do(http.MethodGet, "/api/v1/calls/tc_a/transcript", ""); status != 403 {
		t.Fatal("a token read a call without the owner's word", status)
	}
	if status, _ := e.a.Do(http.MethodPost, "/api/v1/calls/tc_a/transcript", ""); status != 403 {
		t.Fatal("a token had a recording sent", status)
	}
	e.svc.agentsMay = func(context.Context) bool { return true }
	if status, _ := e.a.Do(http.MethodGet, "/api/v1/calls/tc_a/transcript", ""); status != 200 {
		t.Fatal(status)
	}
	e.a.Token = other
	if status, _ := e.a.Do(http.MethodGet, "/api/v1/calls/tc_a/transcript", ""); status != 403 {
		t.Fatal("a token without the scope", status)
	}
	e.a.Token = owner
}

func TestBackupHoldsTheText(t *testing.T) {
	w := transcripts(t)
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	w.drain(t)
	w.recorded(t, "tc_b", "voicemail", talk(2*second, 0.3))
	path := t.TempDir() + "/copy.db"
	if _, err := w.st.DB.ExecContext(t.Context(), "VACUUM INTO ?", path); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	before := w.ear.times()
	w.st = st
	w.svc = New(Options{Store: st, Settings: w.set, Dir: t.TempDir(), Now: w.svc.now})
	w.adopt(t)
	w.drain(t)
	if c := w.want(t, "tc_a", StateDone, ""); len(c.Parts) != 1 {
		t.Fatal(c)
	}
	w.want(t, "tc_b", StateFailed, "gone")
	if w.ear.times() != before {
		t.Fatal("sent something without a recording")
	}
}

func TestTooLong(t *testing.T) {
	w := transcripts(t)
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	f, err := os.OpenFile(w.svc.mediaPath("tc_a"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	size := int64(MaxRecording/time.Second)*second*2 + 10000
	var n [4]byte
	binary.LittleEndian.PutUint32(n[:], uint32(size))
	_, _ = f.WriteAt(n[:], 40)
	if err := errors.Join(f.Truncate(44+size), f.Close()); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
	w.want(t, "tc_a", StateFailed, "tooLong")
}

func TestCutTurnsIsBounded(t *testing.T) {
	frames := int(MaxRecording/time.Second) * framesPerSecond
	levels := [][]int32{make([]int32, frames), make([]int32, frames)}
	shape := []int32{300, 2000, 4000, 2500, 900, 3000, 1500, 400, 2000, 4000, 2500, 900, 3000, 1500, 400}
	for i := range frames {
		if at := i % 70; at < len(shape) {
			levels[(i/70)%2][i] = shape[at]
		}
	}
	turns := cutTurns(levels)
	if len(turns) == 0 || len(turns) > maxTurns {
		t.Fatal(len(turns))
	}
	for i, x := range turns {
		if x.to-x.from > maxTurn || x.from >= x.to || i > 0 && x.from < turns[i-1].from {
			t.Fatalf("%d %+v", i, x)
		}
	}
	one := make([]int32, 5*maxTurn)
	for i := range one {
		one[i] = shape[i%len(shape)]
	}
	var covered int
	for _, x := range cutTurns([][]int32{one}) {
		covered += x.to - x.from
	}
	if covered < len(one)-10 {
		t.Fatal("part of a long speech is lost", covered, len(one))
	}
}

func FuzzCutTurns(f *testing.F) {
	f.Add(bytes.Repeat([]byte{0, 40, 90, 200, 10}, 40), bytes.Repeat([]byte{0, 0, 90}, 50), uint8(30))
	f.Add([]byte{}, []byte{1}, uint8(1))
	f.Fuzz(func(t *testing.T, a, b []byte, stretch uint8) {
		levels := make([][]int32, 2)
		for ch, raw := range [][]byte{a, b} {
			for _, v := range raw {
				for range int(stretch)/8 + 1 {
					levels[ch] = append(levels[ch], int32(v)*128)
				}
			}
		}
		ends := [2]int{}
		for _, x := range cutTurns(levels) {
			if x.from < ends[x.channel] || x.to <= x.from || x.to > len(levels[x.channel]) || x.to-x.from > maxTurn {
				t.Fatalf("%+v after %d of %d", x, ends[x.channel], len(levels[x.channel]))
			}
			ends[x.channel] = x.to
		}
	})
}

func FuzzSpoken(f *testing.F) {
	for _, s := range []string{"Hello there", "[BLANK_AUDIO]", "(a) b", "♪♪", "]][[", "Thanks for watching!", "\x00\u202eevil", "\xff\xfe", strings.Repeat("a ", 300)} {
		f.Add(s, 50)
	}
	f.Fuzz(func(t *testing.T, s string, frames int) {
		frames = max(min(frames, maxTurn+20), 0)
		got, ok := spoken(s, frames)
		if !ok && got != "" || len([]rune(got)) > fastestSpeech*frames/framesPerSecond+fastestSpeech || strings.ContainsAny(got, "\x00\n\u202e") {
			t.Fatalf("%q %v", got, ok)
		}
	})
}

func TestPartsAreKeptInOrder(t *testing.T) {
	w := transcripts(t)
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	w.drain(t)
	n, err := w.st.Q.TranscriptPartSet(t.Context(), db.TranscriptPartSetParams{State: partSaid, Text: "another", CallID: "tc_a", Idx: 0})
	if err != nil || n != 0 {
		t.Fatal("a kept part was written over", n, err)
	}
}

func TestALongSilenceIsNeverSent(t *testing.T) {
	w := transcripts(t)
	var seconds float64
	w.ear.say = func(n int, r ai.AudioCall) (string, error) {
		seconds += float64(len(r.Audio)-44) / (2 * second)
		return fmt.Sprint("Words ", n), nil
	}
	w.recorded(t, "tc_a", "voicemail", slices.Concat(talk(second, 0.3), quiet(9*second), talk(second, 0.3), quiet(25*second), talk(second, 0.3)))
	w.drain(t)
	if c := w.want(t, "tc_a", StateDone, ""); len(c.Parts) != 3 || seconds > 5 {
		t.Fatalf("%d parts, %.1f seconds sent for 3 seconds of speech", len(c.Parts), seconds)
	}
}

func TestAskingWhileItIsWrittenLosesNothing(t *testing.T) {
	w := transcripts(t)
	w.ear.say = func(n int, _ ai.AudioCall) (string, error) {
		if n == 1 {
			return "", ai.ErrRefused
		}
		if err := w.svc.Ask(t.Context(), "tc_a"); err != nil {
			t.Error(err)
		}
		return "Words", nil
	}
	w.recorded(t, "tc_a", "voicemail", slices.Concat(talk(40*second, 0.3), quiet(2*second), talk(40*second, 0.3)))
	w.drain(t)
	if c := w.want(t, "tc_a", StateDone, ""); len(c.Parts) != 2 || !c.Parts[0].Missing {
		t.Fatalf("the part the model refused is not marked any more: %+v", c.Parts)
	}
}

func TestANewTextIsToldWhenAskedForDuringTheOldOne(t *testing.T) {
	w := transcripts(t)
	w.svc.written = func(_ context.Context, x Written) {
		w.told = append(w.told, x)
		if len(w.told) == 1 {
			if err := w.svc.Ask(t.Context(), x.Call); err != nil {
				t.Error(err)
			}
		}
	}
	w.recorded(t, "tc_a", "voicemail", talk(2*second, 0.3))
	w.drain(t)
	if c := w.want(t, "tc_a", StateDone, ""); c.Parts[0].Text != "Part 2" || len(w.told) != 2 {
		t.Fatal("nobody heard of the second text", c.Parts, w.told)
	}
}
