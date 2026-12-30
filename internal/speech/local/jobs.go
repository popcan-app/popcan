package local

import (
	"cmp"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	tellEvery = time.Second
	triesGone = 4
	builtHere = "localhost/"
)

// Run does the jobs one after the other until ctx ends. A job that was cut by that goes on at the next start.
func (m *Manager) Run(ctx context.Context) {
	m.begin(ctx)
	for {
		m.mu.Lock()
		i := slices.IndexFunc(m.tasks, func(t *task) bool { return t.Status == Waiting })
		var t *task
		var jctx context.Context
		if i >= 0 {
			t = m.tasks[i]
			jctx, t.cancel = context.WithCancel(ctx)
			t.Status = Running
		}
		m.mu.Unlock()
		if t == nil {
			select {
			case <-ctx.Done():
				return
			case <-m.wake:
				continue
			}
		}
		err := m.do(jctx, t)
		t.cancel()
		if ctx.Err() != nil {
			return
		}
		m.forget(t)
		m.end(ctx, t, err)
	}
}

// begin tells the engine what to start and asks for what is missing, as after a backup was brought back, which has no models.
func (m *Manager) begin(ctx context.Context) {
	m.moving.Lock()
	defer m.moving.Unlock()
	if m.o.Programs == nil {
		return
	}
	m.mu.Lock()
	image, models := m.image, m.d.set(m.list.Version)
	m.mu.Unlock()
	var p Program
	var err error
	if image != "" {
		if p, err = m.o.Programs.Image(ctx, image); err == nil {
			err = m.o.Programs.Use(ctx, image, models)
		}
	}
	if err != nil {
		m.o.Log.Warn("local speech did not start", "err", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.settle(nil); err != nil {
		m.o.Log.Warn("the models of local speech are not in order", "err", err)
	}
	hearing, voices := m.models(m.list, nil)
	left, _ := m.missing(slices.Concat(hearing, voices))
	if (left == 0 && (err != nil || p.Here)) || m.busy("") || len(m.owned) == 0 {
		return
	}
	t := &task{Kind: JobAdd, Total: left}
	for _, w := range m.owned {
		if m.list.languages[w.code] != nil {
			t.Languages = append(t.Languages, w.code)
		}
	}
	if _, err := m.queue(ctx, t); err != nil {
		m.o.Log.Warn("what is missing of local speech was not asked for", "err", err)
	}
}

func (m *Manager) end(ctx context.Context, t *task, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Contains(m.tasks, t) {
		return
	}
	t.Ended, t.NextTry, t.Code = m.o.Now().Unix(), 0, ""
	switch {
	case err == nil:
		t.Status, t.Step = Done, ""
	case t.stopped:
		t.Status, t.Step = Stopped, ""
	default:
		t.Status, t.Code = Failed, codeOf(err)
		if t.Kind == JobUpdate && t.Code == "trial" {
			t.Status = Back
		}
		m.o.Log.Warn("a job of local speech failed", "kind", t.Kind, "step", t.Step, "code", t.Code, "err", err)
	}
	if err := errors.Join(m.save(ctx, t), m.o.Q.PruneSpeechJobs(ctx)); err != nil {
		m.o.Log.Warn("a job of local speech was not written down", "err", err)
	}
	m.bell.Ring("")
}

func codeOf(err error) string {
	switch {
	case errors.Is(err, ErrFull), errors.Is(err, ErrSpace):
		return "space"
	case errors.Is(err, errChanged):
		return "changed"
	case errors.Is(err, ErrUnsigned):
		return "signature"
	case errors.Is(err, ErrTrial):
		return "trial"
	case errors.Is(err, ErrUnavailable):
		return "engine"
	case errors.Is(err, errNetwork):
		return "network"
	}
	return "failed"
}

var errNetwork = errors.New("speech: nothing arrived for too long")

func (m *Manager) step(ctx context.Context, t *task, s JobStep) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t.Step = s
	if err := m.save(ctx, t); err != nil {
		m.o.Log.Warn("a job of local speech was not written down", "err", err)
	}
	m.bell.Ring("")
}

// counter adds up what arrives for a job. Of a file or an image it is told how much of it is here.
type counter struct {
	m    *Manager
	t    *task
	base int64
	told time.Time
}

func (c *counter) at(n int64) {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	now := c.m.o.Now()
	if c.base+n > c.t.Bytes {
		c.t.MovedAt = now.Unix()
	}
	c.t.Bytes, c.t.NextTry = c.base+n, 0
	c.t.Total = max(c.t.Total, c.t.Bytes)
	if now.Sub(c.told) >= tellEvery {
		c.told = now
		c.m.bell.Ring("")
	}
}

func (c *counter) next(n int64) { c.base += n }

// again repeats what fails for a reason of the network, until nothing arrived for GiveUp.
func (m *Manager) again(ctx context.Context, t *task, do func() error) error {
	since, bytes := m.o.Now(), int64(-1)
	for n := 1; ; n++ {
		err := do()
		if err == nil || ctx.Err() != nil {
			return cmp.Or(err, ctx.Err())
		}
		if errors.Is(err, ErrFull) || errors.Is(err, errChanged) || errors.Is(err, ErrUnavailable) || errors.Is(err, os.ErrPermission) {
			return err
		}
		if errors.Is(err, errGone) && n >= triesGone {
			return errors.Join(errNetwork, err)
		}
		wait := m.o.Retry(n)
		m.mu.Lock()
		if t.Bytes > bytes {
			since, bytes, n = m.o.Now(), t.Bytes, 1
			wait = m.o.Retry(n)
		}
		over := m.o.Now().Sub(since) > m.o.GiveUp
		if !over {
			t.NextTry = m.o.Now().Add(wait).Unix()
			m.bell.Ring("")
		}
		m.mu.Unlock()
		if over {
			return errors.Join(errNetwork, err)
		}
		m.o.Log.Info("a download of local speech is tried again", "in", wait, "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (m *Manager) do(ctx context.Context, t *task) error {
	m.mu.Lock()
	used, list := m.image, m.list
	image := cmp.Or(used, Image)
	if t.Kind == JobUpdate {
		image = m.newest.image
	}
	t.image, t.Bytes, t.MovedAt = image, 0, 0
	m.mu.Unlock()
	if m.o.Programs == nil {
		return ErrUnavailable
	}
	if image == "" {
		return errNetwork
	}
	count := &counter{m: m, t: t}
	m.step(ctx, t, StepProgram)
	if err := m.bring(ctx, t, image, count); err != nil {
		return err
	}
	fresh := image != used
	if fresh {
		raw, err := m.o.Programs.List(ctx, image)
		if err != nil {
			return errors.Join(ErrUnavailable, err)
		}
		if list, err = ParseList(raw); err != nil {
			return errors.Join(errChanged, err)
		}
	}
	m.mu.Lock()
	next, err := m.after(list, t)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	m.step(ctx, t, StepModels)
	if err := m.fetch(ctx, t, next.models, count); err != nil {
		return err
	}
	m.moving.Lock()
	defer m.moving.Unlock()
	if fresh {
		if err := m.try(ctx, t, image, next); err != nil {
			return err
		}
	}
	m.unpack(ctx, image, next.list, fresh)
	m.step(ctx, t, StepSwitch)
	return m.commit(ctx, t, image, next.list, fresh)
}

func (m *Manager) bring(ctx context.Context, t *task, image string, count *counter) error {
	p, err := m.o.Programs.Image(ctx, image)
	if err != nil {
		return ErrUnavailable
	}
	if p.Here {
		return nil
	}
	var size int64
	err = m.again(ctx, t, func() error {
		return m.o.Programs.Fetch(ctx, image, func(done, total int64) {
			size = max(size, total, done)
			count.at(done)
		})
	})
	count.next(size)
	return err
}

// ahead is what the owner will have when a job is done.
type ahead struct {
	list   *List
	owned  []own
	models []*model
}

// after is called with m.mu held.
func (m *Manager) after(l *List, t *task) (ahead, error) {
	out := ahead{list: l}
	for _, w := range m.owned {
		g := l.languages[w.code]
		if g == nil {
			continue
		}
		w.understood = w.understood && g.hears()
		if w.voice != "" && g.voice(w.voice) == nil {
			w.voice = ""
			// The list has this voice no more. Another one of the language speaks, if its terms need no answer first.
			if i := slices.IndexFunc(g.Voices, func(v listVoice) bool {
				at := l.models[v.Model]
				return at.Terms == "" || m.terms[l.Terms[at.Terms].SHA256]
			}); i >= 0 {
				w.voice = g.Voices[i].ID
			}
		}
		if w.understood || w.voice != "" {
			out.owned = append(out.owned, w)
		}
	}
	picked, err := m.choose(l, t.choices)
	if err != nil {
		return out, err
	}
	for _, c := range picked {
		w := own{code: c.g.Code, understood: c.understand}
		if c.voice != nil {
			if at := l.models[c.voice.Model]; at.Terms != "" && !m.terms[l.Terms[at.Terms].SHA256] {
				return out, ErrTerms
			}
			w.voice = c.voice.ID
		}
		if i := slices.IndexFunc(out.owned, func(o own) bool { return o.code == w.code }); i >= 0 {
			out.owned[i] = w
		} else {
			out.owned = append(out.owned, w)
		}
	}
	var hears, voices []string
	for _, w := range out.owned {
		g := l.languages[w.code]
		if w.understood {
			hears = append(hears, w.code)
		}
		if v := g.voice(w.voice); v != nil && !slices.Contains(voices, v.Model) {
			voices = append(voices, v.Model)
		}
	}
	out.models = m.named(l, append(l.hearing(hears, m.here(l)), voices...))
	return out, nil
}

func (m *Manager) fetch(ctx context.Context, t *task, models []*model, count *counter) error {
	m.mu.Lock()
	arrives, disk := m.missing(models)
	t.Total = count.base + arrives
	for _, at := range models {
		if !m.d.hasModel(at) {
			t.brings = append(t.brings, at.Name)
		}
	}
	m.mu.Unlock()
	if arrives > 0 && disk+spareRoom > m.d.free() {
		return ErrSpace
	}
	for _, at := range models {
		for _, f := range at.Files {
			if m.d.has(f) {
				continue
			}
			if err := m.again(ctx, t, func() error { return m.x.file(ctx, f, count.at) }); err != nil {
				return err
			}
			n, _ := f.arrives()
			count.next(n)
		}
	}
	return nil
}

func (m *Manager) try(ctx context.Context, t *task, image string, next ahead) error {
	m.step(ctx, t, StepTrial)
	m.mu.Lock()
	version := m.list.Version
	used := m.image != ""
	m.mu.Unlock()
	if err := m.show(next.list, next.owned, next.models); err != nil {
		return err
	}
	trial := Trial{Speak: map[string]string{}}
	for _, w := range next.owned {
		if w.understood {
			trial.Hear = append(trial.Hear, w.code)
		}
		if w.voice != "" {
			trial.Speak[w.code] = w.voice
		}
	}
	err := m.o.Programs.Try(ctx, image, m.d.set(next.list.Version), trial)
	if err == nil || ctx.Err() != nil {
		return cmp.Or(err, ctx.Err())
	}
	if !used || version != next.list.Version {
		err = errors.Join(err, os.RemoveAll(m.d.set(next.list.Version)))
	}
	if used {
		m.dropImage(ctx, image)
	}
	return err
}

// commit writes down what the owner has now and lets the program see it. m.moving is held.
func (m *Manager) commit(ctx context.Context, t *task, image string, l *List, fresh bool) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	before, err := m.write(ctx, t, image, l, fresh)
	if err != nil || !fresh {
		return err
	}
	if err := m.o.Programs.Use(ctx, image, m.d.set(l.Version)); err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	if err := m.d.tidy(l); err != nil {
		m.o.Log.Warn("old models of local speech stay", "err", err)
	}
	if before != "" && before != image {
		m.dropImage(ctx, before)
	}
	return nil
}

func (m *Manager) dropImage(ctx context.Context, image string) {
	if image == "" || strings.HasPrefix(image, builtHere) {
		return
	}
	if err := m.o.Programs.RemoveImage(ctx, image); err != nil {
		m.o.Log.Warn("an image of local speech stays", "err", err)
	}
}

func (m *Manager) write(ctx context.Context, t *task, image string, l *List, fresh bool) (before string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Contains(m.tasks, t) {
		return "", context.Canceled
	}
	// The owner may have changed other languages while files arrived.
	next, err := m.after(l, t)
	if err != nil {
		return "", err
	}
	for _, w := range m.owned {
		if !slices.ContainsFunc(next.owned, func(o own) bool { return o.code == w.code }) {
			if err := m.o.Q.DropSpeechLanguage(ctx, w.code); err != nil {
				return "", err
			}
		}
	}
	for _, w := range next.owned {
		if err := m.put(ctx, w); err != nil {
			return "", err
		}
	}
	if fresh {
		if err := m.o.Q.UseSpeechProgram(ctx, db.UseSpeechProgramParams{Image: image, List: l.raw}); err != nil {
			return "", err
		}
	}
	before = m.image
	m.image, m.list, m.owned, m.browser = image, l, next.owned, m.d.readBrowser(l)
	return before, m.settle(nil)
}

// forget takes away what a cancelled job brought.
func (m *Manager) forget(t *task) {
	m.moving.Lock()
	defer m.moving.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !t.stopped || len(t.brings) == 0 {
		return
	}
	if err := m.settle(t.brings); err != nil {
		m.o.Log.Warn("what a cancelled job brought stays", "err", err)
	}
}

// StopJob cancels a job. What only it downloaded goes.
func (m *Manager) StopJob(ctx context.Context, id string) (Job, error) {
	m.mu.Lock()
	t := m.task(id)
	if t == nil {
		m.mu.Unlock()
		return Job{}, ErrNotFound
	}
	if !t.open() || t.Step == StepSwitch {
		defer m.mu.Unlock()
		return t.Job, nil
	}
	running := t.Status == Running
	t.stopped, t.Status, t.Step, t.NextTry, t.Ended = true, Stopped, "", 0, m.o.Now().Unix()
	if running {
		t.cancel()
	}
	err := m.save(ctx, t)
	out := t.Job
	m.mu.Unlock()
	return out, err
}
