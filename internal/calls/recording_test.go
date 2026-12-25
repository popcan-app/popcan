package calls

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/calls/notice"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/voice"
)

func (e *env) untold(t *testing.T, scope string) {
	t.Helper()
	if _, err := e.svc.SetNotice(t.Context(), CallNoticeInput{Scope: scope, Version: NoticeVersion, Accepted: true}); err != nil {
		t.Fatal(err)
	}
}

func flat(v int16) []byte {
	pcm := make([]int16, voice.FrameSamples)
	for i := range pcm {
		pcm[i] = v
	}
	return audio.Encode(audio.PCMU, pcm, nil)
}

const (
	theirLevel  = 6000
	ourLevel    = 3000
	noticeLevel = 12000
)

func phraseOf(frames int) func(string, notice.Kind) []int16 {
	return func(string, notice.Kind) []int16 {
		pcm := make([]int16, frames*voice.FrameSamples)
		for i := range pcm {
			pcm[i] = noticeLevel
		}
		return pcm
	}
}

// talk lets both sides send n frames and answers what the other side heard.
func talkBoth(t *testing.T, far, near *pipeLeg, n int) (heard []int16) {
	t.Helper()
	for range n {
		_ = far.WriteFrame(flat(theirLevel))
		_ = near.WriteFrame(flat(ourLevel))
		if _, err := near.ReadFrame(t.Context()); err != nil {
			t.Fatal(err)
		}
		f, err := far.ReadFrame(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		heard = append(heard, audio.Decode(audio.PCMU, f, nil)[0])
	}
	return heard
}

func near(v, want int16) bool { return v > want-600 && v < want+600 }

func count(pcm []int16, want int16) int {
	n := 0
	for _, v := range pcm {
		if near(v, want) {
			n++
		}
	}
	return n
}

// tracks are both sides of a recording, once it is in the history.
func (e *env) tracks(t *testing.T, id string) (them, you []int16, row db.TelCall) {
	t.Helper()
	waitFor(t, "recording", func() bool {
		row, _ = e.st.Q.CallLogGet(context.Background(), id)
		return row.Media == "recording"
	})
	f, size, err := e.svc.Audio(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	sound, err := audio.Open(f, size)
	if err != nil || sound.Channels != 2 || row.MediaSides != 2 {
		t.Fatalf("%+v %v %d", sound, err, row.MediaSides)
	}
	them, _ = sound.Read(0, 0, sound.Frames)
	you, _ = sound.Read(1, 0, sound.Frames)
	return them, you, row
}

func TestNothingIsKeptBeforeThePhraseWasPlayed(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.set.set(KeyRecord, RecordEvery)
	e.svc.phrases = phraseOf(20)
	far, near, c := e.bridged(t, func(*Service) {})
	waitFor(t, "the notice", func() bool { l := e.svc.calls(); return len(l) == 1 && l[0].Recording == wire.RecordingWaiting })
	if l := e.svc.calls(); l[0].Notice != wire.NoticePlaying {
		t.Fatalf("%+v", l[0])
	}
	if entries, _ := os.ReadDir(e.svc.dir); len(entries) != 0 {
		t.Fatal("a file before the other side was told")
	}
	heard := talkBoth(t, far, near, 20+phraseTail)
	if count(heard, noticeLevel) != 20 || count(heard, ourLevel) != 0 {
		t.Fatalf("the other side heard %v", heard)
	}
	waitFor(t, "the recording", func() bool { return e.svc.calls()[0].Recording == wire.RecordingOn })
	if l := e.svc.calls(); l[0].Notice != wire.NoticePlayed {
		t.Fatalf("%+v", l[0])
	}
	talkBoth(t, far, near, 60)
	_ = far.Hangup(t.Context())
	them, you, row := e.tracks(t, c.id)
	if n := len(them) / voice.FrameSamples; n < 55 || n > 61 {
		t.Errorf("%d frames kept, want the 60 after the notice", n)
	}
	if count(you, noticeLevel) != 0 {
		t.Error("the notice is in a recording that waited for it")
	}
	if row.Notice != "played" || row.StartMissed != 1 {
		t.Errorf("%q %d", row.Notice, row.StartMissed)
	}
}

func TestARecordingAtOnceHasTheNoticeOnTheOwnersTrack(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.set.set(KeyRecord, RecordEvery)
	e.set.set(KeyRecordStart, StartOnce)
	e.svc.phrases = phraseOf(20)
	far, near, c := e.bridged(t, func(*Service) {})
	waitFor(t, "the recording", func() bool { l := e.svc.calls(); return len(l) == 1 && l[0].Recording == wire.RecordingOn })
	talkBoth(t, far, near, 60)
	_ = far.Hangup(t.Context())
	them, you, row := e.tracks(t, c.id)
	if n := count(you, noticeLevel) / voice.FrameSamples; n != 20 {
		t.Errorf("%d frames of the notice on the owner's track", n)
	}
	if n := count(them, theirLevel) / voice.FrameSamples; n < 55 {
		t.Errorf("only %d frames of the other side", n)
	}
	if count(them, noticeLevel) != 0 || row.Notice != "played" || row.StartMissed != 0 {
		t.Errorf("%q %d", row.Notice, row.StartMissed)
	}
}

func TestAPhraseThatCannotBePlayed(t *testing.T) {
	t.Parallel()
	for start, kept := range map[string]string{"after": "", StartOnce: "recording"} {
		t.Run(start, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			e.set.set(KeyRecord, RecordEvery)
			e.set.set(KeyRecordStart, start)
			e.svc.phrases = func(string, notice.Kind) []int16 { return nil }
			far, near, c := e.bridged(t, func(*Service) {})
			talkBoth(t, far, near, 60)
			_ = far.Hangup(t.Context())
			e.waitStatus(t, "completed")
			var row db.TelCall
			waitFor(t, "what is kept", func() bool {
				row, _ = e.st.Q.CallLogGet(context.Background(), c.id)
				return row.Media == kept
			})
			files, _ := os.ReadDir(e.svc.dir)
			if row.Notice != "failed" || (len(files) == 1) != (kept != "") {
				t.Fatalf("notice %q, %d files", row.Notice, len(files))
			}
		})
	}
}

func TestTheNoticePlaysOncePerCallAndCanBeCancelled(t *testing.T) {
	t.Parallel()
	e, d, id, far, browser := talking(t)
	d.send(wire.Record{Req: 2, Call: id, On: yes()})
	d.wants(wire.OK{Req: 2})
	c := d.sees("a recording that waits", func(s wire.State) bool { return s.Calls[0].Recording == wire.RecordingWaiting }).Calls[0]
	if c.Notice != wire.NoticePlaying {
		t.Fatalf("%+v", c)
	}
	off := false
	d.send(wire.Record{Req: 3, Call: id, On: &off})
	d.wants(wire.OK{Req: 3})
	pump := func(n int) (loud int) {
		for range n {
			_ = browser.WriteFrame(audio.Silence(audio.PCMU, voice.FrameSamples))
			f, err := far.ReadFrame(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if loudSamples(audio.Decode(audio.PCMA, f, nil)) > 0 {
				loud++
			}
		}
		return loud
	}
	if n := pump(30); n != 5 {
		t.Fatalf("%d frames of the notice", n)
	}
	if c := d.sees("a notice that was played", func(s wire.State) bool { return s.Calls[0].Notice == wire.NoticePlayed }).Calls[0]; c.Recording != wire.RecordingOff {
		t.Fatalf("recorded after it was cancelled: %+v", c)
	}
	d.send(wire.Record{Req: 4, Call: id, On: yes()})
	d.wants(wire.OK{Req: 4})
	d.sees("a recording", func(s wire.State) bool { return s.Calls[0].Recording == wire.RecordingOn })
	if n := pump(30); n != 0 {
		t.Fatal("the other side was told twice")
	}
	if e.svc.find(id).recorder() == nil {
		t.Fatal("no recording")
	}
}

func TestTheNoticeGoesOnWithoutTheOwnersSound(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.set.set(KeyRecord, RecordEvery)
	_, _, _ = e.bridged(t, func(*Service) {})
	waitFor(t, "the recording", func() bool { l := e.svc.calls(); return len(l) == 1 && l[0].Recording == wire.RecordingOn })
}

func TestOnlyTheCallsTheOwnerChoseAreRecorded(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		record, wait string
		want         bool
	}{
		{"", "", false},
		{"", "cw_1", false},
		{RecordManual, "cw_1", false},
		{RecordWaits, "", false},
		{RecordWaits, "cw_1", true},
		{RecordEvery, "", true},
		{RecordEvery, "cw_1", true},
	} {
		s := New(Options{Settings: &settingsFake{m: map[string]string{KeyRecord: c.record}}})
		if got := s.recordsBySelf(t.Context(), &liveCall{wait: c.wait}); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestTheNoticeIsOffOnlyWhereTheOwnerSaid(t *testing.T) {
	t.Parallel()
	e := setup(t)
	for scope, want := range map[string][2]bool{NoticeOn: {true, true}, NoticeNotWaits: {true, false}, NoticeOff: {false, false}} {
		e.untold(t, scope)
		if got := [2]bool{e.svc.tells(t.Context(), ""), e.svc.tells(t.Context(), "cw_1")}; got != want {
			t.Errorf("%s: %v", scope, got)
		}
	}
	if err := e.st.Q.CallNoticeChoose(t.Context(), db.CallNoticeChooseParams{Scope: NoticeOff, Version: NoticeVersion - 1, At: 1}); err != nil {
		t.Fatal(err)
	}
	if !e.svc.tells(t.Context(), "") {
		t.Fatal("an agreement to another text turned the notice off")
	}
	_ = e.st.Close()
	if !e.svc.tells(t.Context(), "") {
		t.Fatal("a broken database turned the notice off")
	}
}

func TestTurningTheNoticeOff(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	put := func(body string) int {
		status, _ := e.a.Do(http.MethodPut, "/api/v1/calls/notice", body)
		return status
	}
	for _, body := range []string{`{"scope":"off"}`, `{"scope":"off","version":1}`, `{"scope":"off","accepted":true}`, `{"scope":"waits","version":2,"accepted":true}`, `{"scope":"all","version":1,"accepted":true}`} {
		if s := put(body); s != 422 {
			t.Errorf("%s: %d", body, s)
		}
	}
	e.stale = errors.New("sign in again")
	if s := put(`{"scope":"off","version":1,"accepted":true}`); s < 400 {
		t.Error("turned off without a recent sign-in", s)
	}
	if e.svc.noticeScope(t.Context()) != NoticeOn {
		t.Fatal("a refused request turned the notice off")
	}
	e.stale = nil
	if s := put(`{"scope":"off","version":1,"accepted":true}`); s != 200 || e.svc.noticeScope(t.Context()) != NoticeOff {
		t.Fatal(s)
	}
	e.stale = errors.New("sign in again")
	if s := put(`{"scope":"on"}`); s != 200 || e.svc.noticeScope(t.Context()) != NoticeOn {
		t.Fatal("turning it on asks for more than the owner", s)
	}
	var kept int
	if err := e.st.DB.QueryRowContext(t.Context(), "SELECT count(*) FROM call_notice_choices").Scan(&kept); err != nil || kept != 2 {
		t.Fatalf("%d changes kept, %v", kept, err)
	}
}

func TestATokenHasNoSayInTheNotice(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	_, tok, err := e.a.Auth.CreateAPIToken(t.Context(), "agent", []string{"numbers.read", "numbers.write"})
	if err != nil {
		t.Fatal(err)
	}
	e.a.Token = tok
	sound, _ := json.Marshal(CallPhraseInput{Sound: audio.Encoded(voiceLike(2 * audio.SampleRate))})
	for _, r := range [][3]string{
		{http.MethodGet, "", ""},
		{http.MethodPut, "", `{"scope":"off","version":1,"accepted":true}`},
		{http.MethodPut, "", `{"scope":"on"}`},
		{http.MethodPut, "/phrase", string(sound)},
		{http.MethodDelete, "/phrase", ""},
		{http.MethodGet, "/sound", ""},
	} {
		if status, _ := e.a.Do(r[0], "/api/v1/calls/notice"+r[1], r[2]); status != 403 {
			t.Errorf("%s %s: %d", r[0], r[1], status)
		}
	}
}

func voiceLike(samples int) []int16 {
	pcm := audio.Tone(220, samples, 0.5, 0)
	for i := range pcm {
		pcm[i] = int16(int(pcm[i]) * []int{1, 4, 8, 10, 9, 6, 3, 2, 5, 9, 7, 2}[(i/voice.FrameSamples)%12] / 10)
	}
	return pcm
}

func TestTheOwnersOwnPhrase(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	second := audio.SampleRate
	for name, wav := range map[string][]byte{
		"nothing":   nil,
		"garbage":   []byte(strings.Repeat("RIFF", 100)),
		"too short": audio.Encoded(voiceLike(second / 2)),
		"too long":  audio.Encoded(voiceLike(7 * second)),
		"silence":   audio.Encoded(make([]int16, 2*second)),
		"a tone":    audio.Encoded(audio.Tone(440, 2*second, 0.5, 0)),
		"too big":   append(audio.Encoded(voiceLike(2*second)), make([]byte, maxPhraseFile)...),
	} {
		if err := e.svc.SetPhrase(t.Context(), wav); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(e.svc.phrase(t.Context())) != 5*voice.FrameSamples {
		t.Fatal("a refused phrase is used")
	}
	body, _ := json.Marshal(CallPhraseInput{Sound: audio.Encoded(voiceLike(2 * second))})
	if status, answer := e.a.Do(http.MethodPut, "/api/v1/calls/notice/phrase", string(body)); status != 204 {
		t.Fatal(status, answer)
	}
	if got := e.svc.phrase(t.Context()); len(got) != 2*second || !e.svc.Notice(t.Context()).Own {
		t.Fatal(len(got))
	}
	if status, sound := e.a.Do(http.MethodGet, "/api/v1/calls/notice/sound", ""); status != 200 || len(sound) != 44+4*second {
		t.Fatal(status, len(sound))
	}
	if status, _ := e.a.Do(http.MethodDelete, "/api/v1/calls/notice/phrase", ""); status != 204 || e.svc.Notice(t.Context()).Own {
		t.Fatal(status)
	}
}

func FuzzSetPhrase(f *testing.F) {
	f.Add(audio.Encoded(voiceLike(audio.SampleRate)))
	f.Add([]byte("RIFF\x00\x00\x00\x00WAVEfmt "))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > maxPhraseFile {
			return
		}
		pcm, err := phraseFrom(b)
		if err == nil && (len(pcm) < minPhrase || len(pcm) > maxPhrase) {
			t.Fatal(len(pcm))
		}
	})
}

func TestTheGreetingOfVoicemailHasTheNotice(t *testing.T) {
	t.Parallel()
	e := setup(t)
	var kinds []notice.Kind
	e.svc.phrases = func(l string, k notice.Kind) []int16 {
		kinds = append(kinds, k)
		return shortPhrases(l, k)
	}
	if _, told := e.svc.greeting(t.Context(), audio.PCMA); !told || !slices.Equal(kinds, []notice.Kind{notice.Recorded, notice.Voicemail}) {
		t.Fatal(told, kinds)
	}
	e.set.set(KeyTranscribe, TranscribeAny)
	kinds = nil
	if _, told := e.svc.greeting(t.Context(), audio.PCMA); !told || !slices.Equal(kinds, []notice.Kind{notice.Transcribed, notice.Voicemail}) {
		t.Fatal(told, kinds)
	}
	e.untold(t, NoticeOff)
	kinds = nil
	if _, told := e.svc.greeting(t.Context(), audio.PCMA); told || !slices.Equal(kinds, []notice.Kind{notice.Voicemail}) {
		t.Fatal(told, kinds)
	}
}

func TestAModelHearsNothingBeforeTheNotice(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.set.set(KeyCaptions, "true")
	e.set.set(KeyTranscribe, TranscribeAny)
	e.svc.phrases = func(string, notice.Kind) []int16 { return nil }
	asked := make(chan struct{}, 100)
	e.svc.SetListener(listenerFunc(func(context.Context) (string, error) {
		asked <- struct{}{}
		return "hello", nil
	}))
	far, near, _ := e.bridged(t, func(*Service) {})
	quiet := audio.Silence(audio.PCMU, voice.FrameSamples)
	for i := range 150 {
		f := quiet
		if i >= 20 && i < 80 {
			f = frame(voice.PCMU, i)
		}
		_ = far.WriteFrame(f)
		_ = near.WriteFrame(quiet)
		if _, err := near.ReadFrame(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-asked:
		t.Fatal("a model heard a call whose other side was not told")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestSoundOfCallsWithCodesGoesAfterADay(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	tr := e.trunk(t, SipTrunkInput{})
	e.set.set(KeyKeepDays, "90")
	add := func(id, wait string, hours int64) {
		if err := e.st.Q.CallLogInsert(ctx, db.CallLogInsertParams{ID: id, LineID: tr.Line, Peer: "+15550142", Direction: "in", Status: "completed", At: e.clock.Load() - hours*3600, Wait: wait}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.st.Q.CallLogSetMedia(ctx, db.CallLogSetMediaParams{Media: "recording", MediaSeconds: 1, MediaBytes: 100, MediaSides: 2, Peaks: "[]", ID: id}); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(os.WriteFile(e.svc.mediaPath(id), []byte("x"), 0o600), e.st.Q.TranscriptAsk(ctx, db.TranscriptAskParams{CallID: id, At: 1})); err != nil {
			t.Fatal(err)
		}
	}
	add("tc_code", "cw_1", 25)
	add("tc_fresh", "cw_1", 23)
	add("tc_talk", "", 25)
	e.svc.Prune(ctx)
	for id, kept := range map[string]bool{"tc_code": false, "tc_fresh": true, "tc_talk": true} {
		r, _ := e.st.Q.CallLogGet(ctx, id)
		_, noFile := os.Stat(e.svc.mediaPath(id))
		_, noText := e.st.Q.TranscriptGet(ctx, id)
		if (r.Media != "") != kept || (noFile == nil) != kept || (noText == nil) != kept {
			t.Errorf("%s: %q %v %v", id, r.Media, noFile, noText)
		}
	}
	e.svc.maxStorage = 150
	e.svc.Prune(ctx)
	if r, _ := e.st.Q.CallLogGet(ctx, "tc_talk"); r.Media != "" {
		t.Fatal("the oldest sound stays over the limit")
	}
	if r, _ := e.st.Q.CallLogGet(ctx, "tc_fresh"); r.Media == "" {
		t.Fatal("more went than had to")
	}
}

func TestEachSidePlaysAlone(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	tr := e.trunk(t, SipTrunkInput{})
	e.svc.logCall(t.Context(), "tc_two", tr.Line, "+15550142", "in", "completed", "panel", "")
	r := e.svc.newRecorder("tc_two", "recording", MaxRecording, true)
	for range 10 {
		r.add(0, audio.Decode(audio.PCMU, flat(theirLevel), nil))
		r.add(1, audio.Decode(audio.PCMU, flat(ourLevel), nil))
	}
	e.svc.saveMedia(t.Context(), "tc_two", r)
	for side, want := range map[string]int16{"them": theirLevel, "you": ourLevel, "": theirLevel + ourLevel} {
		status, body := e.a.Do(http.MethodGet, "/api/v1/calls/tc_two/audio?side="+side, "")
		pcm, err := audio.ReadWAV(io.NopCloser(strings.NewReader(body)), 1<<20)
		if status != 200 || err != nil || len(pcm) != 10*voice.FrameSamples || count(pcm, want) != len(pcm) {
			t.Errorf("%q: %d %v, %d samples", side, status, err, len(pcm))
		}
	}
}

func TestOnlyTheOtherSideOfACallWithACodeIsWrittenDown(t *testing.T) {
	t.Parallel()
	w := transcripts(t)
	them, you := slices.Concat(talk(2*second, 0.6), quiet(4*second)), slices.Concat(quiet(4*second), talk(second, 0.6), quiet(second))
	w.recorded(t, "tc_a", "recording", them, you)
	if _, err := w.st.DB.ExecContext(t.Context(), "UPDATE tel_calls SET wait = 'cw_1' WHERE id = 'tc_a'"); err != nil {
		t.Fatal(err)
	}
	w.drain(t)
	if c := w.want(t, "tc_a", StateDone, ""); len(c.Parts) != 1 || c.Parts[0].Side != "them" {
		t.Fatal(c.Parts)
	}
}

func TestARecordingStoppedAsTheNoticeEndsStaysOff(t *testing.T) {
	t.Parallel()
	e := setup(t)
	c := &liveCall{notice: wire.NoticePlaying, rec: &recorder{}}
	c.waiting.Store(true)
	c.legMu.Lock()
	told, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(told)
		e.svc.told(c, true)
	}()
	waitFor(t, "the end of the notice", func() bool { return !c.waiting.Load() })
	go func() {
		defer close(stopped)
		e.svc.stopRecording(c)
	}()
	select {
	case <-stopped:
	case <-time.After(50 * time.Millisecond):
	}
	c.legMu.Unlock()
	<-told
	<-stopped
	if c.recording.Load() {
		t.Fatal("recorded after the owner stopped it")
	}
}
