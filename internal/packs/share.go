package packs

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/takes"
)

const (
	doSetting = "setting"
	doReplace = "replace"
	doFine    = "fine"
	doAsk     = "ask"

	shareKept    = 14 * 24 * time.Hour
	shareFor     = 30 * time.Minute
	maxAnswers   = 1000
	maxKeep      = 1000
	maxKeepText  = 4000
	maxShareTry  = 64
	maxParams    = 64 << 10
	maxRecipe    = 64 << 10
	failedToWork = "Popcan could not finish this. Try again."
)

// Tries makes the runs takes are made of, each over an empty database.
type Tries interface {
	Try(ctx context.Context, by skills.Caller, label, ref string, params json.RawMessage) (work, run string, err error)
	Take(ctx context.Context, work, run string) (takes.Take, error)
}

// Out is the way of a share to a source.
type Out interface {
	Fork(ctx context.Context, source string) (sources.Fork, error)
	Agreement(ctx context.Context, source, login string) (text string, file map[string][]byte, err error)
	Send(ctx context.Context, fork sources.Fork, p packfile.Pack, extra map[string][]byte) (compare string, err error)
}

type ShareOptions struct {
	Tries Tries
	Out   Out
	// Where are the folders of a skill or of a server app in the workspace.
	Where func(ctx context.Context, slug string) ([]string, error)
	// Known is what Popcan knows of the owner and the people around them. It stays in this process.
	Known func(ctx context.Context) ([]takes.Private, error)
}

// Sharer makes packs of the owner's own code. The work goes on without the request that began it.
type Sharer struct {
	s *Service
	o ShareOptions

	ctx  context.Context //nolint:containedctx // the life of the work begun by requests
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu    sync.Mutex
	works map[string]*sharing
	// room lets one share at a time use the engine and the phone.
	room chan struct{}
}

type sharing struct {
	done  chan struct{}
	again bool
	tries []trying
}

type trying struct {
	ShareTry
	by    skills.Caller
	label string
}

type tried struct {
	Work  string `json:"work,omitempty"`
	Run   string `json:"run,omitempty"`
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
}

// shareState is a row of pack_shares. Takes are read from the runs each time, so what the app really showed is not kept twice.
type shareState struct {
	Slug    string           `json:"slug"`
	Source  string           `json:"source,omitempty"`
	Header  *packfile.Header `json:"header,omitempty"`
	Readme  *string          `json:"readme,omitempty"`
	Recipe  *string          `json:"recipe,omitempty"`
	Answers []FindAnswer     `json:"answers,omitempty"`
	Keep    []string         `json:"keep,omitempty"`
	Tried   map[string]tried `json:"tried,omitempty"`
	Built   *Share           `json:"built,omitempty"`
	Files   []byte           `json:"files,omitempty"`
	// Before is the version the source had then, 0 without one.
	Before  int    `json:"before,omitempty"`
	Failed  string `json:"failed,omitempty"`
	Compare string `json:"compare,omitempty"`
}

func NewSharer(s *Service, o ShareOptions) *Sharer {
	x := &Sharer{s: s, o: o, works: map[string]*sharing{}, room: make(chan struct{}, 1)}
	x.ctx, x.stop = context.WithCancel(context.Background())
	return x
}

func (x *Sharer) Close() error {
	x.stop()
	x.wg.Wait()
	return nil
}

func (x *Sharer) read(ctx context.Context, id string) (shareState, error) {
	var st shareState
	r, err := x.s.o.Store.Q.PackShareGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return st, ErrNotFound
	}
	if err == nil {
		err = json.Unmarshal([]byte(r.State), &st)
	}
	return st, err
}

// change is the only way to write a state: the work and the owner may both have something to say.
func (x *Sharer) change(ctx context.Context, id string, f func(st *shareState) error) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	st, err := x.read(ctx, id)
	if err != nil {
		return err
	}
	if err := f(&st); err != nil {
		return err
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = x.s.o.Store.Q.PackShareStateSet(ctx, db.PackShareStateSetParams{State: string(b), ID: id})
	return err
}

func (x *Sharer) open(ctx context.Context, slug string) (string, error) {
	where, err := x.o.Where(ctx, slug)
	if err != nil {
		return "", err
	}
	if len(where) == 0 {
		return "", ErrNotFound
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	q, now := x.s.o.Store.Q, x.s.o.Now()
	if _, err := q.PackSharePrune(ctx, now.Add(-shareKept).Unix()); err != nil {
		return "", err
	}
	r, err := q.PackShareOf(ctx, slug)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return r.ID, err
	}
	b, err := json.Marshal(shareState{Slug: slug})
	if err != nil {
		return "", err
	}
	id := ids.New("shr_")
	return id, q.PackShareCreate(ctx, db.PackShareCreateParams{ID: id, Pack: slug, State: string(b), CreatedAt: now.Unix()})
}

// Begin opens the share of a skill or a server app. One that is there already goes on with the code as it is now.
func (x *Sharer) Begin(ctx context.Context, slug string) (Share, error) {
	if err := x.s.may(ctx); err != nil {
		return Share{}, err
	}
	id, err := x.open(ctx, slug)
	if err != nil {
		return Share{}, err
	}
	x.start(id, nil)
	return x.Get(ctx, id)
}

// Get answers the last state. A share whose work was cut by a restart begins again, without the runs somebody asked for.
func (x *Sharer) Get(ctx context.Context, id string) (Share, error) {
	if err := x.s.may(ctx); err != nil {
		return Share{}, err
	}
	return x.view(ctx, id)
}

func (x *Sharer) view(ctx context.Context, id string) (Share, error) {
	working := x.working(id)
	st, err := x.read(ctx, id)
	if err != nil {
		return Share{}, err
	}
	if st.Built == nil && st.Failed == "" && !working {
		x.start(id, nil)
		working = true
	}
	out := Share{
		Missing: []string{}, Mattered: []ShareMattered{}, LeftOut: []string{}, Finds: []takes.Find{}, Stayed: []string{}, Constants: []string{}, Files: []string{},
		Problems: []packfile.Problem{}, Look: []string{},
	}
	if st.Built != nil {
		out = *st.Built
	}
	out.ID, out.Slug, out.Working, out.Failed, out.Compare = id, st.Slug, working, st.Failed, st.Compare
	out.Answers, out.Keep, out.Tried = append([]FindAnswer{}, st.Answers...), append([]string{}, st.Keep...), []ShareTried{}
	for _, ref := range slices.Sorted(maps.Keys(st.Tried)) {
		out.Tried = append(out.Tried, ShareTried{Function: ref, Error: st.Tried[ref].Error})
	}
	out.Ready = st.Built != nil && !working && st.Failed == "" && len(out.Finds) == 0 && len(out.Problems) == 0
	fork, err := x.o.Out.Fork(ctx, out.Source)
	if errors.Is(err, sources.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return Share{}, err
	}
	out.Fork = &fork
	if st.Built != nil && len(st.Built.Header.Authors) == 0 && !working {
		x.start(id, nil)
		out.Working, out.Ready = true, false
	}
	out.Agree, _, err = x.o.Out.Agreement(ctx, out.Source, fork.Login)
	return out, err
}

func (x *Sharer) Set(ctx context.Context, id string, in ShareEdit) (Share, error) {
	if err := x.s.may(ctx); err != nil {
		return Share{}, err
	}
	if err := x.edit(ctx, id, in); err != nil {
		return Share{}, err
	}
	x.start(id, tryings(in.Try, asOwner(), "You"))
	return x.view(ctx, id)
}

func tryings(in []ShareTry, by skills.Caller, label string) []trying {
	var out []trying
	for _, t := range in {
		out = append(out, trying{ShareTry: t, by: by, label: label})
	}
	return out
}

func (x *Sharer) edit(ctx context.Context, id string, in ShareEdit) error {
	if in.Source != "" {
		if _, err := x.source(ctx, in.Source); err != nil {
			return err
		}
	}
	if len(in.Try) > maxShareTry || slices.ContainsFunc(in.Try, func(t ShareTry) bool { return len(t.Params) > maxParams }) {
		return ErrInvalid
	}
	if in.Keep != nil && (len(*in.Keep) > maxKeep || slices.ContainsFunc(*in.Keep, func(s string) bool { return len(s) > maxKeepText })) {
		return ErrInvalid
	}
	if in.Header != nil {
		if b, err := json.Marshal(in.Header); err != nil || len(b) > 2*packfile.MaxHeader {
			return ErrInvalid
		}
	}
	if in.Readme != nil && len(*in.Readme) > packfile.MaxReadme {
		return ErrInvalid
	}
	if in.Recipe != nil && len(*in.Recipe) > maxRecipe {
		return ErrInvalid
	}
	return x.change(ctx, id, func(st *shareState) error {
		for _, t := range in.Try {
			if slug, name, ok := strings.Cut(t.Function, "#"); !ok || slug == "" || name == "" {
				return ErrInvalid
			}
		}
		for _, a := range in.Answers {
			if err := st.answer(a); err != nil {
				return err
			}
		}
		if len(st.Answers) > maxAnswers {
			return ErrInvalid
		}
		if in.Source != "" {
			st.Source = in.Source
		}
		if in.Keep != nil {
			st.Keep = *in.Keep
		}
		if in.Header != nil {
			st.Header = in.Header
		}
		if in.Readme != nil {
			st.Readme = in.Readme
		}
		if in.Recipe != nil {
			st.Recipe = in.Recipe
		}
		st.Compare = ""
		return nil
	})
}

func (st *shareState) answer(a FindAnswer) error {
	secret := a.Kind == takes.KindSecret
	switch {
	case strings.TrimSpace(a.Text) == "" || len(a.Text) > maxKeepText:
		return ErrInvalid
	case secret && a.Do != doReplace && a.Do != doAsk:
		return ErrInvalid
	case a.Do == doSetting && !settingName.MatchString(a.Setting):
		return ErrInvalid
	}
	if a.Do == doSetting && slices.ContainsFunc(st.Answers, func(o FindAnswer) bool { return o.Do == doSetting && o.Setting == a.Setting && o.Text != a.Text }) {
		return ErrInvalid
	}
	st.Answers = slices.DeleteFunc(st.Answers, func(o FindAnswer) bool {
		return o.Text == a.Text && (o.Kind == takes.KindSecret) == secret && (a.Do != doFine || o.Do != doFine || o.File == a.File)
	})
	if a.Do != doAsk {
		st.Answers = append(st.Answers, a)
	}
	return nil
}

// Prepare is Begin for an agent: it runs what has no take yet when asked to, waits for the work and answers what is missing.
// The answer has private texts, so whoever shows it to a model takes them out. Of tests that were left out it has the folders alone.
func (x *Sharer) Prepare(ctx context.Context, slug string, by skills.Caller, label string, news *string, params map[string]json.RawMessage, runs bool) (Share, error) {
	out, err := x.prepare(ctx, slug, by, label, news, params, runs)
	left := []string{}
	for _, p := range out.LeftOut {
		if dir := folderOf(p); !slices.Contains(left, dir) {
			left = append(left, dir)
		}
	}
	out.LeftOut = left
	return out, err
}

func (x *Sharer) prepare(ctx context.Context, slug string, by skills.Caller, label string, news *string, params map[string]json.RawMessage, runs bool) (Share, error) {
	id, err := x.open(ctx, slug)
	if err != nil {
		return Share{}, err
	}
	if news != nil {
		if err := x.change(ctx, id, func(st *shareState) error {
			if st.Header == nil {
				if st.Built == nil {
					st.Header = &packfile.Header{}
				} else {
					h := st.Built.Header
					st.Header = &h
				}
			}
			st.Header.News, st.Compare = *news, ""
			return nil
		}); err != nil {
			return Share{}, err
		}
	}
	x.start(id, nil)
	out, err := x.rests(ctx, id)
	if err != nil || out.Working || !runs {
		return out, err
	}
	var tries []ShareTry
	for _, ref := range out.Missing {
		_, name, _ := strings.Cut(ref, "#")
		given, again := params[name]
		if again || !slices.ContainsFunc(out.Mattered, func(m ShareMattered) bool { return m.Function == ref }) {
			tries = append(tries, ShareTry{Function: ref, Params: given})
		}
	}
	if len(tries) == 0 {
		return out, nil
	}
	x.start(id, tryings(tries[:min(len(tries), maxShareTry)], by, label))
	return x.rests(ctx, id)
}

// rests waits for the work, at most as long as ctx.
func (x *Sharer) rests(ctx context.Context, id string) (Share, error) {
	x.mu.Lock()
	w := x.works[id]
	x.mu.Unlock()
	if w != nil {
		select {
		case <-w.done:
		case <-ctx.Done():
		}
	}
	return x.view(context.WithoutCancel(ctx), id)
}

func (x *Sharer) working(id string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.works[id] != nil
}

func (x *Sharer) start(id string, tries []trying) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.ctx.Err() != nil {
		return
	}
	if w := x.works[id]; w != nil {
		w.again, w.tries = true, append(w.tries, tries...)
		return
	}
	w := &sharing{done: make(chan struct{}), tries: tries}
	x.works[id] = w
	x.wg.Go(func() { x.work(id, w) })
}

func (x *Sharer) work(id string, w *sharing) {
	defer close(w.done)
	select {
	case x.room <- struct{}{}:
		defer func() { <-x.room }()
	case <-x.ctx.Done():
		return
	}
	for {
		x.mu.Lock()
		tries := w.tries
		w.again, w.tries = false, nil
		x.mu.Unlock()
		err := x.once(id, tries)
		if x.ctx.Err() != nil {
			return
		}
		if err != nil {
			x.s.o.Log.Warn("a share was not finished", "share", id, "error", err)
			err = x.change(x.ctx, id, func(st *shareState) error {
				st.Built, st.Files, st.Failed = nil, nil, failedToWork
				return nil
			})
			if err != nil && !errors.Is(err, ErrNotFound) {
				x.s.o.Log.Warn("the state of a share was not kept", "share", id, "error", err)
			}
		}
		x.mu.Lock()
		if !w.again {
			delete(x.works, id)
			x.mu.Unlock()
			return
		}
		x.mu.Unlock()
	}
}

func (x *Sharer) once(id string, tries []trying) error {
	ctx, stop := context.WithTimeout(x.ctx, shareFor)
	defer stop()
	st, err := x.read(ctx, id)
	if err != nil {
		return err
	}
	if len(tries) > 0 {
		c, err := x.collect(ctx, st.Slug)
		if err != nil {
			return err
		}
		for _, t := range tries {
			slug, _, _ := strings.Cut(t.Function, "#")
			got := tried{Code: c.sums[slug]}
			if got.Code == "" {
				got.Error = "This share has no such function."
			} else if got.Work, got.Run, err = x.o.Tries.Try(ctx, t.by, t.label, t.Function, t.Params); err == nil {
				_, err = x.o.Tries.Take(ctx, got.Work, got.Run)
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				got.Work, got.Run, got.Error = "", "", errtext.Of(err)
				err = nil
			}
			if err := x.change(ctx, id, func(st *shareState) error {
				if st.Tried == nil {
					st.Tried = map[string]tried{}
				}
				st.Tried[t.Function] = got
				return nil
			}); err != nil {
				return err
			}
		}
		if st, err = x.read(ctx, id); err != nil {
			return err
		}
	}
	built, files, before, err := x.build(ctx, st)
	if err != nil {
		return err
	}
	packedFiles, err := packed(map[string]map[string]string{inPack: files})
	if err != nil {
		return err
	}
	return x.change(ctx, id, func(st *shareState) error {
		if st.Built == nil || st.Built.Digest != built.Digest {
			st.Compare = ""
		}
		st.Built, st.Files, st.Before, st.Failed = built, packedFiles, before, ""
		return nil
	})
}

// finished is a share with nothing open, and its files.
func (x *Sharer) finished(ctx context.Context, id string) (Share, map[string][]byte, error) {
	if err := x.s.may(ctx); err != nil {
		return Share{}, nil, err
	}
	v, err := x.view(ctx, id)
	if err != nil {
		return v, nil, err
	}
	st, err := x.read(ctx, id)
	if err != nil {
		return v, nil, err
	}
	if !v.Ready || st.Built == nil || st.Built.Digest != v.Digest {
		return v, nil, ErrNotReady
	}
	texts, _, err := unpacked(st.Files)
	files := make(map[string][]byte, len(texts))
	for p, s := range texts {
		files[p] = []byte(s)
	}
	return v, files, err
}

func (x *Sharer) Zip(ctx context.Context, id string) ([]byte, error) {
	v, files, err := x.finished(ctx, id)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, p := range slices.Sorted(maps.Keys(files)) {
		w, err := z.CreateHeader(&zip.FileHeader{Name: path.Join(v.Header.ID, p), Method: zip.Deflate, Modified: x.s.o.Now().UTC().Truncate(24 * time.Hour)})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(files[p]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Send gives the owner's copy of the source exactly what they read.
func (x *Sharer) Send(ctx context.Context, id string, in ShareSend) (Share, error) {
	v, files, err := x.finished(ctx, id)
	if err != nil {
		return Share{}, err
	}
	if in.Digest != v.Digest {
		return Share{}, ErrChanged
	}
	if v.Fork == nil {
		return Share{}, ErrNoFork
	}
	if _, err := x.s.o.From.Look(ctx, v.Source); err != nil {
		return Share{}, err
	}
	before, err := x.newest(ctx, v.Source, v.Header.ID)
	if err != nil {
		return Share{}, err
	}
	st, err := x.read(ctx, id)
	if err != nil {
		return Share{}, err
	}
	if versionOf(before) != st.Before {
		x.start(id, nil)
		return Share{}, ErrChanged
	}
	agree, signed, err := x.o.Out.Agreement(ctx, v.Source, v.Fork.Login)
	if err != nil {
		return Share{}, err
	}
	if agree != "" && !in.Agreed {
		return Share{}, ErrAgree
	}
	compare, err := x.o.Out.Send(ctx, *v.Fork, packfile.Pack{Header: v.Header, Digest: v.Digest, Files: files}, signed)
	if err != nil {
		return Share{}, err
	}
	err = x.change(context.WithoutCancel(ctx), id, func(st *shareState) error {
		if st.Built != nil && st.Built.Digest == v.Digest {
			st.Compare = compare
		}
		return nil
	})
	if err != nil {
		return Share{}, err
	}
	return x.view(ctx, id)
}
