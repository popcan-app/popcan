package move

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
)

// line stands before a storage: it counts writes, repeats them or loses their answers.
type line struct {
	objects.Client
	mu     sync.Mutex
	twice  bool
	lost   bool
	early  bool
	blind  string
	missed chan struct{}
	writes map[string]int
	bare   map[string]int
}

func newLine(c objects.Client) *line {
	return &line{Client: c, missed: make(chan struct{}), writes: map[string]int{}, bare: map[string]int{}}
}

func (l *line) set(do func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	do()
}

func (l *line) wrote(name string) (all, bare int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.writes[name], l.bare[name]
}

func (l *line) send(name string, c objects.Condition, do func() (string, error)) (string, error) {
	l.mu.Lock()
	twice, lost := l.twice, l.lost
	l.writes[name]++
	if !c.IfNone {
		l.bare[name]++
	}
	l.mu.Unlock()
	tag, err := do()
	if twice && err == nil {
		tag, err = do()
	}
	if lost && err == nil {
		return "", objects.ErrUnclear
	}
	return tag, err
}

// misses fails the first question after a refusal: at once, or once whoever asks gives up.
func (l *line) misses(ctx context.Context, how, name string) bool {
	l.mu.Lock()
	is := l.writes[name] > 0 && l.blind == how
	if is {
		l.blind = ""
		close(l.missed)
	}
	l.mu.Unlock()
	if is && how == "hang" {
		<-ctx.Done()
	}
	return is
}

func (l *line) Head(ctx context.Context, bucket, key string) (objects.Object, error) {
	if l.misses(ctx, "head", key) || l.misses(ctx, "hang", key) {
		return objects.Object{}, objects.ErrAway
	}
	return l.Client.Head(ctx, bucket, key)
}

func (l *line) Get(ctx context.Context, bucket, key string, r objects.Range) (io.ReadCloser, objects.Object, error) {
	if l.misses(ctx, "get", key) {
		return nil, objects.Object{}, objects.ErrAway
	}
	return l.Client.Get(ctx, bucket, key, r)
}

func (l *line) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, o objects.Object, c objects.Condition) (string, error) {
	if strings.HasPrefix(key, objects.TryFolder) {
		return l.Client.Put(ctx, bucket, key, body, size, o, c)
	}
	l.mu.Lock()
	early := l.early
	l.mu.Unlock()
	if _, err := l.Client.Head(ctx, bucket, key); early && c.IfNone && err == nil {
		_, _ = l.send(key, c, func() (string, error) { return "", nil })
		return "", objects.ErrCondition
	}
	raw, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	return l.send(key, c, func() (string, error) {
		return l.Client.Put(ctx, bucket, key, strings.NewReader(string(raw)), size, o, c)
	})
}

func (l *line) Complete(ctx context.Context, u objects.Upload, parts []objects.Part, c objects.Condition) (string, error) {
	if strings.HasPrefix(u.Key, objects.TryFolder) {
		return l.Client.Complete(ctx, u, parts, c)
	}
	done := false
	return l.send(u.Key, c, func() (string, error) {
		// Some storages look at the condition before they look for the upload.
		if done && c.IfNone {
			return "", objects.ErrCondition
		}
		done = true
		return l.Client.Complete(ctx, u, parts, c)
	})
}

// behind is a storage with one bucket behind a line.
func (r *rig) behind(can objects.Can) (*objectstest.Store, *line) {
	r.t.Helper()
	s := objectstest.NewStore("mine")
	l := newLine(s)
	r.place(oneBucket, objects.Outside, can, "mine")
	r.set(func() { r.clients[oneBucket], r.stores[oneBucket] = l, s })
	r.again(false)
	return s, l
}

// meanwhile does something after the look and before the first copy.
func (r *rig) meanwhile(do func()) objects.BucketMove {
	r.t.Helper()
	m := r.planned(oneBucket)
	var once sync.Once
	r.set(func() {
		r.step = func(name string) error {
			if name == "listed" {
				once.Do(do)
			}
			return nil
		}
	})
	r.again(false)
	_, err := r.mover.Start(r.t.Context(), files, m.ID)
	r.must(err)
	return m
}

var large = strings.Repeat("large ", 300)

func (r *rig) stands(file string) {
	r.t.Helper()
	m := r.wait("it stands for "+file, func(m objects.BucketMove) bool { return m.Code == "not-trusted" && m.File == file })
	if m.Side != sideTo || m.Since == 0 || r.side().Storage != home {
		r.t.Fatalf("%+v %+v", m, r.side())
	}
}

func TestAFileInTheWayIsNotWrittenOver(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"small", "large"} {
		for _, early := range []bool{false, true} {
			t.Run(name+" early "+strconv.FormatBool(early), func(t *testing.T) {
				t.Parallel()
				r := newRig(t)
				want := r.fill(40)
				want["small"], want["large"] = "of the app", large
				r.put("small", want["small"])
				r.put("large", want["large"])
				s, l := r.behind(allYes)
				l.early = early
				r.meanwhile(func() { r.foreign(s, "mine", name) })
				r.stands(name)
				time.Sleep(20 * r.times.again)
				if n, bare := l.wrote(name); n != 1 || bare != 0 {
					t.Fatalf("sent %d times, %d without a condition", n, bare)
				}
				if got := s.Files("mine"); got[name] != "theirs" || len(got) != len(want) {
					t.Fatalf("%q, %d files", got[name], len(got))
				}
				r.again(true)
				r.stands(name)
				if s.Files("mine")[name] != "theirs" {
					t.Fatal("written over after a kill")
				}
				_, err := s.Delete(t.Context(), "mine", []string{name})
				r.must(err)
				if m := r.until(objects.MoveOpen); m.Code != "" || m.File != "" {
					t.Fatalf("%+v", m)
				}
				r.holds(want)
			})
		}
	}
}

// TestARefusalIsCertain although the question after it, whose file that is, has no answer.
func TestARefusalIsCertain(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ how, name, text string }{
		{"head", "small", "of the app"},
		{"head", "large", large},
		{"get", "small", "app's "},
		{"hang", "small", "of the app"},
		{"hang", "large", large},
	} {
		for _, then := range []string{"goes on", "is stopped", "starts again"} {
			if x.how == "hang" && then == "goes on" {
				continue
			}
			t.Run(x.how+" "+x.name+" "+then, func(t *testing.T) {
				t.Parallel()
				r := newRig(t)
				r.put(x.name, x.text)
				s, l := r.behind(allYes)
				l.blind = x.how
				m := r.meanwhile(func() { r.foreign(s, "mine", x.name) })
				select {
				case <-l.missed:
				case <-time.After(10 * time.Second):
					t.Fatal("nobody asked whose file it is")
				}
				switch then {
				case "goes on":
					r.stands(x.name)
				case "starts again":
					r.again(false)
					r.stands(x.name)
				}
				r.stops()
				r.cleaned(m.ID)
				r.onlyHolds(s, map[string]string{x.name: "theirs"})
				if _, bare := l.wrote(x.name); bare != 0 {
					t.Fatalf("%d writes had no condition", bare)
				}
			})
		}
	}
}

func TestAFileInTheWayStaysAfterAStop(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.fill(20)
	r.put("ours", "of the app")
	s, _ := r.behind(allYes)
	m := r.meanwhile(func() { r.foreign(s, "mine", "ours") })
	r.stands("ours")
	r.stops()
	r.cleaned(m.ID)
	r.onlyHolds(s, map[string]string{"ours": "theirs"})
	if m := r.get(); m.Code != "" || m.File != "" {
		t.Fatalf("%+v", m)
	}
	if d, err := r.desk.Detail(t.Context(), files); err != nil || d.Move != nil {
		t.Fatalf("%+v %v", d.Move, err)
	}
}

// TestManyFilesInTheWayHoldUpNoOther although more of them come in a row than faults end a round.
func TestManyFilesInTheWayHoldUpNoOther(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	names := []string{}
	for i := range 3 * maxFails {
		names = append(names, "a"+strconv.Itoa(i))
		r.put(names[i], "of the app")
	}
	r.put("z", "last")
	s, _ := r.behind(allYes)
	r.meanwhile(func() {
		for _, n := range names {
			r.foreign(s, "mine", n)
		}
	})
	r.wait("it stands", func(m objects.BucketMove) bool { return m.Code == "not-trusted" && m.File != "" })
	if s.Files("mine")["z"] != "last" {
		t.Fatal("the last file waits for the others")
	}
}

func TestAnAppThatWritesDoesNotHideAFileInTheWay(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.put("ours", "of the app")
	s, _ := r.behind(allYes)
	a := r.app()
	defer a.end()
	r.meanwhile(func() { r.foreign(s, "mine", "ours") })
	r.stands("ours")
	end := time.Now().Add(time.Second)
	for time.Now().Before(end) {
		if m := r.get(); m.Code != "not-trusted" || m.Step == objects.MoveSwitch {
			t.Fatalf("%+v", m)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if s.Files("mine")["ours"] != "theirs" {
		t.Fatal("written over")
	}
	_, err := s.Delete(t.Context(), "mine", []string{"ours"})
	r.must(err)
	r.until(objects.MoveOpen)
}

func TestAFileInTheWayOfAFileTheAppDeletes(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	want := r.fill(20)
	r.put("ours", "of the app")
	s, _ := r.behind(allYes)
	r.meanwhile(func() { r.foreign(s, "mine", "ours") })
	r.stands("ours")
	r.drop("ours")
	r.until(objects.MoveOpen)
	want["ours"] = "theirs"
	r.holds(want)
}

// TestOurOwnWriteIsNeverInTheWay when a storage does it twice, or its answer is lost, also with a kill in between.
func TestOurOwnWriteIsNeverInTheWay(t *testing.T) {
	t.Parallel()
	for _, killed := range []bool{false, true} {
		for _, how := range []string{"twice", "twice, other fingerprints", "lost"} {
			t.Run(how+" killed "+strconv.FormatBool(killed), func(t *testing.T) {
				t.Parallel()
				r := newRig(t)
				want := map[string]string{"small": "of the app", "none": "", "large": large}
				for name, text := range want {
					r.put(name, text)
				}
				s, l := r.behind(allYes)
				s.Fault(func(f *objectstest.Faults) { f.Foreign = how == "twice, other fingerprints" })
				r.meanwhile(func() { l.set(func() { l.twice, l.lost = how != "lost", how == "lost" }) })
				if how == "lost" {
					r.wait("it stands", func(m objects.BucketMove) bool { return m.Code == "away" })
					r.put("small", "changed meanwhile")
					want["small"] = "changed meanwhile"
				}
				if killed {
					r.again(true)
				}
				l.set(func() { l.lost = false })
				r.wait("the switch", func(m objects.BucketMove) bool {
					if m.Code == "not-trusted" {
						t.Fatalf("%+v", m)
					}
					return m.Step == objects.MoveOpen
				})
				r.holds(want)
			})
		}
	}
}

func TestAStorageWithoutTheConditionIsWrittenAsBefore(t *testing.T) {
	t.Parallel()
	for _, can := range []objects.Answer{objects.No, objects.Unknown} {
		t.Run(string(can), func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			want := map[string]string{"small": "of the app", "large": large}
			r.put("small", want["small"])
			r.put("large", want["large"])
			less := allYes
			less.IfNoneMatch = can
			s, l := r.behind(less)
			r.meanwhile(func() { r.foreign(s, "mine", "small"); r.foreign(s, "mine", "large") })
			r.until(objects.MoveOpen)
			r.holds(want)
			for name := range want {
				if n, bare := l.wrote(name); n != bare || n == 0 {
					t.Fatalf("%s: %d of %d had no condition", name, bare, n)
				}
			}
		})
	}
}

// half takes the condition for a file in one piece alone.
type half struct{ objects.Client }

func (h half) Complete(ctx context.Context, u objects.Upload, parts []objects.Part, c objects.Condition) (string, error) {
	if c.IfNone {
		return "", objects.ErrUnsupported
	}
	return h.Client.Complete(ctx, u, parts, c)
}

func TestAStorageThatTakesNoConditionForParts(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.put("large", large)
	s := objectstest.NewStore("mine")
	r.only(s, "mine")
	r.set(func() { r.clients[oneBucket] = half{s} })
	r.again(false)
	r.start(oneBucket)
	r.until(objects.MoveOpen)
	r.holds(map[string]string{"large": large})
	_, err := r.mover.Back(t.Context(), files, false)
	r.must(err)
	r.until(objects.MoveOver)
	if p, err := r.desk.Page(t.Context()); err != nil || len(p.Old) != 1 || p.Old[0].Storage != oneBucket || !p.Old[0].Given {
		t.Fatalf("%+v %v", p.Old, err)
	}
}

func TestWhatTheListKnowsOfAFirstWrite(t *testing.T) {
	t.Parallel()
	at := filepath.Join(t.TempDir(), "list.db")
	open := func(fresh bool) *table {
		return openTable(t.Context(), at, fresh, time.Minute, time.Now, slog.New(slog.DiscardHandler))
	}
	must := func(errs ...error) {
		t.Helper()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
	}
	l := open(true)
	is := func(want map[string]bool) {
		t.Helper()
		got := map[string]bool{}
		for name := range want {
			ok, err := l.unsent(t.Context(), name)
			must(err)
			got[name] = ok
		}
		if !maps.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	is(map[string]bool{"new": false})
	must(l.setFact(t.Context(), factFirst, 1))
	for _, name := range []string{"runs", "refused", "unanswered", "done"} {
		must(l.begins(name))
	}
	must(l.refused("refused"), l.unanswered("unanswered"), l.done(false, row{name: "done", size: 1, srcTag: "x", dstTag: "y"}))
	want := map[string]bool{"new": true, "refused": true, "runs": false, "unanswered": false, "done": false}
	is(want)
	must(l.close(false))
	l = open(false)
	is(want)
	if boot() != 0 {
		must(l.setFact(t.Context(), factBoot, 1), l.close(false))
		l = open(false)
		is(map[string]bool{"new": false, "refused": false})
	}
	must(l.close(true))
}

// TestAFileInTheWayInARealStorage asks a versitygw for the condition, for a file in one piece and one in parts.
func TestAFileInTheWayInARealStorage(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"small", "large"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			there := newShelf(t).client()
			r := newRigOf(t, map[string]objects.Client{home: newShelf(t).client(), cloud: newShelf(t).client(), oneBucket: there})
			r.must(there.MakeBucket(t.Context(), "mine"))
			r.place(oneBucket, objects.Outside, allYes, "mine")
			r.again(false)
			want := map[string]string{"small": "of the app", "large": strings.Repeat("0123456789abcdef", 12<<20/16), "other": "too"}
			for n, text := range want {
				r.put(n, text)
			}
			theirs := func() (string, error) {
				body, _, err := there.Get(t.Context(), "mine", name, objects.Range{})
				if err != nil {
					return "", err
				}
				raw, err := io.ReadAll(body)
				return string(raw), errors.Join(err, body.Close())
			}
			r.meanwhile(func() {
				_, err := there.Put(t.Context(), "mine", name, strings.NewReader("theirs"), 6, objects.Object{}, objects.Condition{})
				if err != nil {
					t.Error(err)
				}
			})
			r.stands(name)
			r.again(true)
			r.stands(name)
			if got, err := theirs(); err != nil || got != "theirs" {
				t.Fatal(cutText(got), err)
			}
			_, err := there.Delete(t.Context(), "mine", []string{name})
			r.must(err)
			r.until(objects.MoveOpen)
			r.holds(want)
		})
	}
}
