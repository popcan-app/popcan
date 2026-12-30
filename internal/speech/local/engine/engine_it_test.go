//go:build it

package engine_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/speech/local"
	"github.com/popcan-app/popcan/internal/speech/local/engine"
)

// TestTheRealProgram needs an image of popcan-app/voice and a folder made by its scripts/install.py with English.
func TestTheRealProgram(t *testing.T) {
	image, models, voice := os.Getenv("POPCAN_IT_VOICE_IMAGE"), os.Getenv("POPCAN_IT_VOICE_MODELS"), os.Getenv("POPCAN_IT_VOICE")
	if image == "" || models == "" || voice == "" {
		t.Skip("no POPCAN_IT_VOICE_IMAGE, POPCAN_IT_VOICE_MODELS and POPCAN_IT_VOICE")
	}
	dir, err := os.MkdirTemp("", "sp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	used, trial := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	for _, d := range []string{used, trial} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	box := docker.NewVoice("it", func(context.Context) docker.Config {
		return docker.Config{Socket: os.Getenv("POPCAN_IT_DOCKER_SOCKET")}
	})
	cli := []string{"docker", "--host"}
	if strings.Contains(os.Getenv("POPCAN_IT_DOCKER_SOCKET"), "podman") {
		cli = []string{"podman", "--url"}
	}
	tell := func(args ...string) {
		t.Helper()
		args = append([]string{cli[1], "unix://" + os.Getenv("POPCAN_IT_DOCKER_SOCKET")}, args...)
		if out, err := exec.CommandContext(t.Context(), cli[0], args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v", out, err)
		}
	}
	e := engine.New(engine.Options{Containers: box, Sockets: used, Trial: trial})
	t.Cleanup(func() { _ = box.Stop(context.Background(), "") })
	if b, err := e.List(t.Context(), image); err != nil {
		t.Fatal(err)
	} else if _, err := local.ParseList(b); err != nil {
		t.Fatal(err)
	}
	if err := e.Try(t.Context(), image, models, local.Trial{Hear: []string{"en"}, Speak: map[string]string{"en": voice}}); err != nil {
		t.Fatal("the trial", err)
	}
	if err := e.Use(t.Context(), image, models); err != nil {
		t.Fatal(err)
	}
	s := e.Speech(installed{hears: []string{"en"}, voices: map[string]string{"en": voice}})
	const text = "The weather is good today, and the train leaves at ten."
	round := func(name string) []int16 {
		begin := time.Now()
		a, err := s.Speak(t.Context(), ai.SpeechCall{Text: text})
		if err != nil {
			t.Fatal(name, err)
		}
		spoken := time.Since(begin)
		begin = time.Now()
		got, err := s.Transcribe(t.Context(), ai.AudioCall{Audio: a.Data})
		if err != nil || !strings.Contains(strings.ToLower(got), "weather is good today") {
			t.Fatalf("%s %q %v", name, got, err)
		}
		t.Logf("%s: spoken in %v, heard in %v", name, spoken, time.Since(begin))
		pcm, rate, err := audio.DecodeWAV(a.Data, 1<<22)
		if err != nil {
			t.Fatal(err)
		}
		return audio.Resample(pcm, rate, 16000)
	}
	round("cold")
	pcm := round("warm")
	tell("update", "--cpus", "1", "popcan-voice-it")
	round("one core")

	var partial atomic.Int32
	l, err := s.Listen(t.Context(), "", func(string) { partial.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for i := 0; i < len(pcm); i += 1600 {
		l.Audio(pcm[i:min(i+1600, len(pcm))])
		time.Sleep(100 * time.Millisecond)
	}
	got, err := l.End(t.Context())
	if err != nil || !strings.Contains(strings.ToLower(got), "weather is good") {
		t.Fatalf("live on one core: %q %v", got, err)
	}
	t.Logf("live on one core: %d early texts, %q", partial.Load(), got)

	tell("kill", "popcan-voice-it")
	round("after a kill")
	for _, odd := range []string{"\x00", strings.Repeat("-", 2000), "<speak>&amp;</speak> {}", strings.Repeat("a", 2000)} {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		_, err := s.Speak(ctx, ai.SpeechCall{Text: odd})
		cancel()
		t.Logf("%.12q: %v", odd, err)
	}
	round("after odd texts")
}
