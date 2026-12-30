package engine

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/speech/local"
)

const (
	trialWait = 3 * time.Minute
	english   = "en"
	trialSays = "1 2 3 4 5"
	trialWord = "weather"
)

// hello is a sentence about the weather, spoken by a voice of the list.
//
//go:embed hello.wav
var hello []byte

// Try starts a version beside the one in use. It has to understand our recording and say a few words in one voice.
func (e *Engine) Try(ctx context.Context, image, models string, t local.Trial) (err error) {
	ctx, cancel := context.WithTimeout(ctx, trialWait)
	defer cancel()
	o := e.o
	o.Sockets = e.o.Trial
	p := &program{o: o, role: local.TrialRole, sockets: o.Trial}
	if err := e.o.Containers.Stop(ctx, p.role); err != nil {
		return fmt.Errorf("%w: %w", local.ErrUnavailable, err)
	}
	p.run = local.Run{Image: image, Models: models, Sockets: o.Trial}
	defer func() {
		if err != nil {
			p.log("a version of local speech did not pass its trial")
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if serr := e.o.Containers.Stop(ctx, p.role); serr != nil {
			e.o.Log.Warn("the container of a trial stays", "err", serr)
		}
	}()
	if err := p.trial(ctx, t); err != nil {
		if errors.Is(err, local.ErrUnavailable) || ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("%w: %w", local.ErrTrial, err)
	}
	return nil
}

func (p *program) trial(ctx context.Context, t local.Trial) error {
	c, err := p.dial(ctx, hearSocket)
	if err != nil {
		return err
	}
	_ = c.Close()
	if len(t.Hear) > 0 {
		pcm, rate, err := audio.DecodeWAV(hello, 1<<20)
		if err != nil {
			return err
		}
		q := ask{Language: t.Hear[0], Rate: rate}
		if slices.Contains(t.Hear, english) {
			q.Language = english
		}
		a, err := p.hear(ctx, q, pcm)
		if err != nil {
			return err
		}
		if q.Language == english && !strings.Contains(strings.ToLower(a.Text), trialWord) {
			return fmt.Errorf("it heard %.100q", a.Text)
		}
	}
	for _, code := range slices.Sorted(maps.Keys(t.Speak)) {
		pcm, _, rate, err := p.speak(ctx, say{Text: trialSays, Voice: t.Speak[code]})
		if err != nil {
			return err
		}
		if len(pcm) < rate/2 || !audible(pcm) {
			return errors.New("it said nothing")
		}
	}
	return nil
}

func audible(pcm []int16) bool {
	return slices.ContainsFunc(pcm, func(v int16) bool { return v > 1000 || v < -1000 })
}
