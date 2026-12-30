package engine_test

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/speech/local"
	"github.com/popcan-app/popcan/internal/speech/local/engine"
	"github.com/popcan-app/popcan/internal/speech/local/engine/enginetest"
)

const image = "ghcr.io/popcan-app/voice@sha256:one"

type installed struct {
	hears  []string
	voices map[string]string
}

func (i installed) Understood() []string      { return i.hears }
func (i installed) Voices() map[string]string { return i.voices }

func bench(t *testing.T, in installed) (*enginetest.Containers, *engine.Engine, *engine.Speech) {
	t.Helper()
	dir, err := os.MkdirTemp("", "sp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	used, trial := filepath.Join(dir, "run"), filepath.Join(dir, "trial")
	if err := errors.Join(os.Mkdir(used, 0o755), os.Mkdir(trial, 0o755)); err != nil {
		t.Fatal(err)
	}
	c := &enginetest.Containers{Images: map[string][]byte{image: nil}, Text: "good weather"}
	e := engine.New(engine.Options{Containers: c, Sockets: used, Trial: trial, Wait: 2 * time.Second})
	if err := e.Use(t.Context(), image, "/models"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Stop(context.Background(), "") })
	return c, e, e.Speech(in)
}

func wav(rate, samples int) ai.AudioCall {
	return ai.AudioCall{Audio: audio.EncodedAt(rate, make([]int16, samples))}
}

func TestItStartsWhenSomebodyComesAndAgainAfterARest(t *testing.T) {
	c, _, s := bench(t, installed{hears: []string{"en"}, voices: map[string]string{"en": "amy"}})
	if len(c.Starts()) != 0 {
		t.Fatal("it runs before anybody needs it")
	}
	for i := range 2 {
		if got, err := s.Transcribe(t.Context(), wav(16000, 16000)); err != nil || got != "good weather" {
			t.Fatal(got, err)
		}
		if _, err := s.Speak(t.Context(), ai.SpeechCall{Text: "hi"}); err != nil {
			t.Fatal(err)
		}
		if n := len(c.Starts()); n != i+1 {
			t.Fatal("starts", n)
		}
		c.Rest("")
	}
}

func TestTheLanguageIsNamedOrGuessedAmongTheInstalled(t *testing.T) {
	c, _, s := bench(t, installed{hears: []string{"de", "en"}})
	for _, x := range []struct {
		tag, want string
		rate      int
	}{{"en-US", "en", 8000}, {"fr", "", 48000}, {"", "", 16000}} {
		q := wav(x.rate, x.rate)
		q.Language = x.tag
		if _, err := s.Transcribe(t.Context(), q); err != nil {
			t.Fatal(err)
		}
		h := c.Heard()[len(c.Heard())-1]
		if h.Language != x.want || (x.want == "") != slices.Equal(h.Among, []string{"de", "en"}) || h.Rate != min(x.rate, 16000) || h.Samples != h.Rate {
			t.Fatalf("%+v %+v", x, h)
		}
	}
	if _, err := s.Transcribe(t.Context(), ai.AudioCall{Audio: []byte("ID3 not a wave")}); !errors.Is(err, ai.ErrRejected) {
		t.Fatal(err)
	}
}

func TestTheVoiceOfTheTextIsTaken(t *testing.T) {
	c, _, s := bench(t, installed{hears: []string{"lt"}, voices: map[string]string{"en": "amy", "lt": "ona"}})
	c.Set(func(c *enginetest.Containers) { c.Rate = 44100 })
	a, err := s.Speak(t.Context(), ai.SpeechCall{Text: "Labas", Voice: "alloy"})
	if err != nil {
		t.Fatal(err)
	}
	if pcm, rate, err := audio.DecodeWAV(a.Data, 1<<20); err != nil || rate != 44100 || len(pcm) != 44100 {
		t.Fatal(rate, len(pcm), err)
	}
	if q := c.Spoken()[0]; q.Voice != "" || !slices.Equal(q.Prefer, []string{"lt", "en"}) || q.Text != "Labas" {
		t.Fatalf("%+v", q)
	}
	if a.Language != "en" {
		t.Fatal(a.Language)
	}
	for i, after := range []string{a.Language, "xx"} {
		if _, err := s.Speak(t.Context(), ai.SpeechCall{Text: "OK", After: after}); err != nil {
			t.Fatal(err)
		}
		if q, want := c.Spoken()[i+1], [][]string{{"en", "lt"}, {"lt", "en"}}[i]; !slices.Equal(q.Prefer, want) {
			t.Fatalf("after %s: %+v", after, q)
		}
	}
}

func TestOneHangUpIsTriedAgainAndTwoAreNot(t *testing.T) {
	c, _, s := bench(t, installed{hears: []string{"en"}, voices: map[string]string{"en": "amy"}})
	c.Set(func(c *enginetest.Containers) { c.Drop = 1 })
	if _, err := s.Transcribe(t.Context(), wav(16000, 100)); err != nil {
		t.Fatal(err)
	}
	c.Set(func(c *enginetest.Containers) { c.Drop = 1 })
	if _, err := s.Speak(t.Context(), ai.SpeechCall{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	c.Set(func(c *enginetest.Containers) { c.Drop = 2 })
	if _, err := s.Transcribe(t.Context(), wav(16000, 100)); !errors.Is(err, ai.ErrFailed) {
		t.Fatal(err)
	}
}

func TestCodesOfTheProgram(t *testing.T) {
	c, e, s := bench(t, installed{hears: []string{"en"}, voices: map[string]string{"en": "amy"}})
	for code, want := range map[string]error{"busy": ai.ErrBusy, "limit": ai.ErrTooLarge, "input": ai.ErrRejected, "timeout": ai.ErrTimeout, "model": ai.ErrFailed, "something new": ai.ErrFailed} {
		c.Set(func(c *enginetest.Containers) { c.Refuse = code })
		if _, err := s.Transcribe(t.Context(), wav(16000, 100)); !errors.Is(err, want) {
			t.Error(code, err)
		}
	}
	c.Set(func(c *enginetest.Containers) { c.Refuse = "start" })
	if _, err := s.Transcribe(t.Context(), wav(16000, 100)); !errors.Is(err, ai.ErrFailed) {
		t.Fatal(err)
	}
	c.Set(func(c *enginetest.Containers) { c.Refuse = "" })
	if _, err := s.Transcribe(t.Context(), wav(16000, 100)); !errors.Is(err, ai.ErrFailed) {
		t.Fatal("a program that does not start is tried again at once", err)
	}
	if _, err := s.Speak(t.Context(), ai.SpeechCall{Text: "hi"}); err != nil {
		t.Fatal("the other half stopped too", err)
	}
	e.Changed()
	if _, err := s.Transcribe(t.Context(), wav(16000, 100)); err != nil {
		t.Fatal(err)
	}
}

func TestNothingInstalledIsUnset(t *testing.T) {
	c, e, s := bench(t, installed{})
	if s.Ready(t.Context(), ai.STT) || s.Ready(t.Context(), ai.TTS) || s.Ready(t.Context(), ai.Fast) {
		t.Fatal("ready")
	}
	if _, err := s.Transcribe(t.Context(), wav(16000, 100)); !errors.Is(err, ai.ErrUnset) {
		t.Fatal(err)
	}
	if err := e.Use(t.Context(), "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Speech(installed{voices: map[string]string{"en": "amy"}}).Speak(t.Context(), ai.SpeechCall{Text: "x"}); !errors.Is(err, ai.ErrUnset) || len(c.Starts()) != 0 {
		t.Fatal(err)
	}
}

func TestWordsWhileSomebodySpeaks(t *testing.T) {
	_, _, s := bench(t, installed{hears: []string{"en"}})
	var partial atomic.Value
	l, err := s.Listen(t.Context(), "", func(text string) { partial.Store(text) })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for range 5 {
		l.Audio(make([]int16, 1600))
	}
	if got, err := l.End(t.Context()); err != nil || got != "good weather" || partial.Load() == nil {
		t.Fatal(got, err, partial.Load())
	}
	l, err = s.Listen(t.Context(), "", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	l.Audio(make([]int16, 1600))
	l.Close()
	if _, err := l.End(t.Context()); err == nil {
		t.Fatal("a phrase that was dropped has words")
	}
}

func TestTheTrial(t *testing.T) {
	c, e, _ := bench(t, installed{})
	try := func() error {
		return e.Try(t.Context(), image, "/models", local.Trial{Hear: []string{"de", "en"}, Speak: map[string]string{"en": "amy", "lt": "ona"}})
	}
	if err := try(); err != nil {
		t.Fatal(err)
	}
	if got := c.Spoken(); len(got) != 2 || got[0].Voice != "amy" || got[1].Voice != "ona" || c.Heard()[0].Language != "en" {
		t.Fatalf("%+v %+v", got, c.Heard())
	}
	c.Set(func(c *enginetest.Containers) { c.Text = "something else" })
	if err := try(); !errors.Is(err, local.ErrTrial) {
		t.Fatal(err)
	}
	c.Set(func(c *enginetest.Containers) { c.Refuse = "start" })
	if err := try(); !errors.Is(err, local.ErrTrial) {
		t.Fatal(err)
	}
	if slices.Contains(c.Starts(), "") {
		t.Fatal("a trial started the one in use")
	}
}

// evil answers every connection with the same bytes.
func evil(t *testing.T, name string, answer []byte) *engine.Speech {
	t.Helper()
	dir, err := os.MkdirTemp("", "sp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = c.Write(answer)
				time.Sleep(50 * time.Millisecond)
				_ = c.Close()
			}()
		}
	}()
	e := engine.New(engine.Options{Containers: &enginetest.Containers{Images: map[string][]byte{image: nil}}, Sockets: dir, Trial: dir, Wait: 200 * time.Millisecond})
	if err := e.Use(t.Context(), image, "/models"); err != nil {
		t.Fatal(err)
	}
	return e.Speech(installed{hears: []string{"en"}, voices: map[string]string{"en": "amy"}})
}

func TestAProgramGoneWrongIsNotBelieved(t *testing.T) {
	frame := func(kind byte, n uint32, body string) []byte {
		return append(binary.LittleEndian.AppendUint32([]byte{kind}, n), body...)
	}
	for name, b := range map[string][]byte{"another kind": frame('X', 2, "{}"), "a huge answer": frame('J', 1<<31, ""), "no JSON": frame('J', 3, "abc"), "half": {'J', 1}, "nothing": nil} {
		if got, err := evil(t, "recognize.sock", b).Transcribe(t.Context(), wav(16000, 100)); err == nil || got != "" {
			t.Error(name, got, err)
		}
	}
	head := `{"language":"en","voice":"amy","rate":22050}` + "\n"
	for name, b := range map[string]string{"no line": strings.Repeat("x", 70<<10), "a rate of zero": `{"rate":0}` + "\n", "a huge piece": head + "\xff\xff\xff\x7f", "an odd piece": head + "\x03\x00\x00\x00abc", "cut": head + "\x04\x00\x00\x00ab", "no end": head + "\x00\x00\x00\x00"} {
		if got, err := evil(t, "speak.sock", []byte(b)).Speak(t.Context(), ai.SpeechCall{Text: "x"}); err == nil || got.Data != nil {
			t.Error(name, err)
		}
	}
}
