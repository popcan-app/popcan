package try

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
)

// What is asked of a storage, in this order.
const (
	Reach       = "reach"
	Clock       = "clock"
	List        = "list"
	Make        = "make"
	Write       = "write"
	Delete      = "delete"
	Changes     = "changes"
	IfNoneMatch = "if-none-match"
	IfMatch     = "if-match"
	Tags        = "tags"
	Half        = "half"
	Parts       = "parts"
	CopyParts   = "copy-parts"
)

// What a test answers: no is a limit one can live with, failed ends it.
const (
	Yes    = "yes"
	No     = "no"
	Failed = "failed"
	Open   = "open"
)

const (
	// Skew is how far the clocks may be apart before it is said.
	Skew = 5 * time.Minute

	partSize  = 5 << 20
	rounds    = 3
	cleanWait = 30 * time.Second
)

// Whats are all of them in their order.
var Whats = []string{Reach, Clock, List, Make, Write, Delete, Changes, IfNoneMatch, IfMatch, Tags, Half, Parts, CopyParts}

var (
	// ErrKey is a key nobody knows there, ErrList one that may not list buckets while no bucket was named.
	ErrKey  = errors.New("objects: the storage does not know the key")
	ErrList = errors.New("objects: the key may not list buckets")
	// ErrEmpty is a storage where no bucket can be made and no empty one is.
	ErrEmpty = errors.New("objects: there is no empty bucket")
	// ErrWrong is a storage that answered with something else than was written, or showed what is no longer there.
	ErrWrong = errors.New("objects: the storage does not give back what was written")
)

// Failure is a test that ended before its time, or that could not take away what it wrote. Left are names of files, and
// of a bucket with a slash behind it.
type Failure struct {
	What string
	Err  error
	Left []string
}

func (f *Failure) Error() string { return "try: " + f.What + ": " + f.Err.Error() }
func (f *Failure) Unwrap() error { return f.Err }

type test struct {
	c      objects.Client
	said   func(objects.StorageTried)
	can    objects.Can
	bucket string
	prefix string
	made   bool
}

// Outside tests a storage with c and tells every result. It writes only below objects.TryFolder and deletes what it wrote,
// also when ctx ends. Without a bucket it makes one of its own, or takes an empty one where it may not. Its error is a
// Failure.
func Outside(ctx context.Context, c objects.Client, bucket string, said func(objects.StorageTried)) (objects.Can, error) {
	if said == nil {
		said = func(objects.StorageTried) {}
	}
	name := objects.TryFolder + strings.ToLower(rand.Text()[:12])
	t := &test{c: c, said: said, bucket: bucket, prefix: name + "/", can: objects.Can{
		ListBuckets: objects.Unknown, MakeBuckets: objects.Unknown, IfNoneMatch: objects.Unknown, IfMatch: objects.Unknown,
		Parts: objects.Unknown, CopyParts: objects.Unknown, Tags: objects.Unknown, RefusesHalf: objects.Unknown,
	}}
	what, err := t.enter(ctx, name)
	if err == nil {
		what, err = t.files(ctx)
	}
	left := t.clean(ctx)
	if err == nil && len(left) > 0 {
		what, err = Delete, ErrWrong
	}
	if err != nil {
		if ctx.Err() == nil {
			t.say(what, Failed)
		}
		return t.can, &Failure{what, err, left}
	}
	return t.can, nil
}

func (t *test) say(what, answer string) { t.said(objects.StorageTried{What: what, Answer: answer}) }

func (t *test) answer(what string, into *objects.Answer, yes bool) {
	*into = objects.No
	if yes {
		*into = objects.Yes
	}
	t.say(what, string(*into))
}

// Empty are those of the buckets that have no file.
func Empty(ctx context.Context, c objects.Client, names []string) []string {
	out := []string{}
	for _, n := range names {
		if p, err := c.List(ctx, n, "", "", "", 1); err == nil && len(p.Objects) == 0 {
			out = append(out, n)
		}
		if len(out) == 20 {
			break
		}
	}
	return out
}

// enter finds a bucket to write to.
func (t *test) enter(ctx context.Context, name string) (string, error) {
	all, err := t.c.Buckets(ctx)
	switch {
	case err == nil:
	case errors.Is(err, objects.ErrClock):
		return Clock, err
	case !errors.Is(err, objects.ErrDenied) && !errors.Is(err, objects.ErrUnsupported):
		return Reach, err
	case t.bucket == "":
		// A key that is known hears that a bucket nobody has does not exist.
		if _, err := t.c.List(ctx, name, "", "", "", 1); errors.Is(err, objects.ErrNotFound) {
			return List, ErrList
		}
		return List, ErrKey
	}
	t.say(Reach, Yes)
	if at := t.c.Clock(); !at.IsZero() {
		if time.Since(at).Abs() > Skew {
			t.say(Clock, No)
		} else {
			t.say(Clock, Yes)
		}
	}
	t.answer(List, &t.can.ListBuckets, err == nil)
	err = t.c.MakeBucket(ctx, name)
	switch {
	case err == nil:
		t.answer(Make, &t.can.MakeBuckets, true)
		if t.bucket == "" {
			t.bucket, t.made = name, true
		} else if err := t.c.RemoveBucket(ctx, name); err != nil {
			t.made = true
			return Delete, err
		}
	case errors.Is(err, objects.ErrUnclear), errors.Is(err, objects.ErrAway), ctx.Err() != nil:
		return Make, err
	default:
		t.answer(Make, &t.can.MakeBuckets, false)
	}
	if t.bucket == "" {
		empty := Empty(ctx, t.c, all)
		if len(empty) == 0 {
			return Make, ErrEmpty
		}
		t.bucket = empty[0]
	}
	if _, err := t.c.List(ctx, t.bucket, t.prefix, "", "", 1); errors.Is(err, objects.ErrDenied) && t.can.ListBuckets == objects.No {
		return List, ErrKey
	} else if err != nil {
		return List, err
	}
	return "", nil
}

func text(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func (t *test) put(ctx context.Context, name string, data []byte, o objects.Object, c objects.Condition) (string, error) {
	return t.c.Put(ctx, t.bucket, t.prefix+name, bytes.NewReader(data), int64(len(data)), o, c)
}

func (t *test) same(ctx context.Context, name string, data []byte) error {
	f, o, err := t.c.Get(ctx, t.bucket, t.prefix+name, objects.Range{})
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	got, err := io.ReadAll(io.LimitReader(f, int64(len(data))+1))
	if err != nil {
		return err
	}
	if !bytes.Equal(got, data) || o.Size != int64(len(data)) {
		return ErrWrong
	}
	return nil
}

func (t *test) listed(ctx context.Context, name string) (bool, error) {
	p, err := t.c.List(ctx, t.bucket, t.prefix+name, "", "", 10)
	return slices.ContainsFunc(p.Objects, func(o objects.Object) bool { return o.Key == t.prefix+name }), err
}

func (t *test) delete(ctx context.Context, name string) error {
	failed, err := t.c.Delete(ctx, t.bucket, []string{t.prefix + name})
	if err == nil && len(failed) > 0 {
		err = objects.ErrDenied
	}
	return err
}

func (t *test) files(ctx context.Context) (string, error) {
	one := text(1000)
	if _, err := t.put(ctx, "one", one, objects.Object{Type: "text/plain", Meta: map[string]string{"made-by": "popcan"}}, objects.Condition{}); err != nil {
		return Write, err
	}
	if err := t.same(ctx, "one", one); err != nil {
		return Write, err
	}
	if there, err := t.listed(ctx, "one"); err != nil {
		return List, err
	} else if !there {
		return Changes, ErrWrong
	}
	t.say(Write, Yes)
	if err := t.delete(ctx, "one"); err != nil {
		return Delete, err
	}
	t.say(Delete, Yes)
	if err := t.changes(ctx); err != nil {
		return Changes, err
	}
	t.say(Changes, Yes)
	for _, x := range []struct {
		what string
		into *objects.Answer
		does func(context.Context) (bool, error)
	}{
		{IfNoneMatch, &t.can.IfNoneMatch, t.ifNone},
		{IfMatch, &t.can.IfMatch, t.ifMatch},
		{Tags, &t.can.Tags, t.tags},
		{Half, &t.can.RefusesHalf, t.half},
		{Parts, &t.can.Parts, t.parts},
		{CopyParts, &t.can.CopyParts, t.copyParts},
	} {
		yes, err := x.does(ctx)
		if err := ctx.Err(); err != nil {
			return x.what, err
		}
		for _, end := range []error{objects.ErrAway, objects.ErrUnclear, objects.ErrFull, objects.ErrSlow} {
			if errors.Is(err, end) {
				return x.what, err
			}
		}
		t.answer(x.what, x.into, yes && err == nil)
	}
	return "", nil
}

// changes writes over a file and deletes it, and looks at once each time.
func (t *test) changes(ctx context.Context) error {
	for range rounds {
		for range 2 {
			now := text(500)
			if _, err := t.put(ctx, "changes", now, objects.Object{}, objects.Condition{}); err != nil {
				return err
			}
			if err := t.same(ctx, "changes", now); err != nil {
				return late(err)
			}
		}
		if err := t.delete(ctx, "changes"); err != nil {
			return err
		}
		if _, err := t.c.Head(ctx, t.bucket, t.prefix+"changes"); err == nil {
			return ErrWrong
		} else if !errors.Is(err, objects.ErrNotFound) {
			return err
		}
		if there, err := t.listed(ctx, "changes"); err != nil {
			return err
		} else if there {
			return ErrWrong
		}
	}
	return nil
}

// late takes a file that is not there yet for one shown late.
func late(err error) error {
	if errors.Is(err, objects.ErrNotFound) {
		return ErrWrong
	}
	return err
}

func (t *test) ifNone(ctx context.Context) (bool, error) {
	first := text(100)
	if _, err := t.put(ctx, "none", first, objects.Object{}, objects.Condition{IfNone: true}); err != nil {
		return false, err
	}
	if _, err := t.put(ctx, "none", text(100), objects.Object{}, objects.Condition{IfNone: true}); !errors.Is(err, objects.ErrCondition) {
		return false, err
	}
	return true, t.same(ctx, "none", first)
}

func (t *test) ifMatch(ctx context.Context) (bool, error) {
	first, second := text(100), text(100)
	tag, err := t.put(ctx, "match", first, objects.Object{}, objects.Condition{})
	if err != nil {
		return false, err
	}
	if _, err := t.put(ctx, "match", second, objects.Object{}, objects.Condition{IfMatch: tag}); err != nil {
		return false, err
	}
	if _, err := t.put(ctx, "match", first, objects.Object{}, objects.Condition{IfMatch: tag}); !errors.Is(err, objects.ErrCondition) {
		return false, err
	}
	return true, t.same(ctx, "match", second)
}

func (t *test) tags(ctx context.Context) (bool, error) {
	if _, err := t.put(ctx, "tags", text(10), objects.Object{Tags: map[string]string{"kind": "test"}}, objects.Condition{}); err != nil {
		return false, err
	}
	got, err := t.c.Tags(ctx, t.bucket, t.prefix+"tags")
	return got["kind"] == "test", err
}

// half sends less than it said, once over a file and once where nothing is.
func (t *test) half(ctx context.Context) (bool, error) {
	whole := text(1000)
	if _, err := t.put(ctx, "half", whole, objects.Object{}, objects.Condition{}); err != nil {
		return false, err
	}
	for _, name := range []string{"half", "half-new"} {
		_, err := t.c.Put(ctx, t.bucket, t.prefix+name, bytes.NewReader(text(100_000)), 200_000, objects.Object{}, objects.Condition{})
		if err == nil {
			return false, nil
		}
	}
	if err := t.same(ctx, "half", whole); err != nil {
		return false, late(err)
	}
	_, err := t.c.Head(ctx, t.bucket, t.prefix+"half-new")
	if errors.Is(err, objects.ErrNotFound) {
		return true, nil
	}
	return false, err
}

func (t *test) parts(ctx context.Context) (bool, error) {
	u, err := t.c.Upload(ctx, t.bucket, t.prefix+"parts", objects.Object{})
	if err != nil {
		return false, err
	}
	whole := text(partSize + 1000)
	parts := []objects.Part{}
	for i, data := range [][]byte{whole[:partSize], whole[partSize:]} {
		p, err := t.c.PutPart(ctx, u, i+1, bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return false, err
		}
		parts = append(parts, p)
	}
	if _, err := t.c.Complete(ctx, u, parts, objects.Condition{}); err != nil {
		return false, err
	}
	return true, t.same(ctx, "parts", whole)
}

func (t *test) copyParts(ctx context.Context) (bool, error) {
	data := text(2000)
	if _, err := t.put(ctx, "source", data, objects.Object{}, objects.Condition{}); err != nil {
		return false, err
	}
	u, err := t.c.Upload(ctx, t.bucket, t.prefix+"copy", objects.Object{})
	if err != nil {
		return false, err
	}
	p, err := t.c.CopyPart(ctx, u, 1, t.bucket, t.prefix+"source", objects.Range{From: 500, Length: 1000})
	if err != nil {
		return false, err
	}
	if _, err := t.c.Complete(ctx, u, []objects.Part{p}, objects.Condition{}); err != nil {
		return false, err
	}
	return true, t.same(ctx, "copy", data[500:1500])
}

// clean takes away what the test wrote and answers what is still there.
func (t *test) clean(ctx context.Context) []string {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), cleanWait)
	defer stop()
	left := []string{}
	if t.bucket != "" {
		if all, err := t.c.Uploads(ctx, t.bucket); err == nil {
			for _, u := range all {
				if strings.HasPrefix(u.Key, t.prefix) {
					_ = t.c.Abort(ctx, u)
				}
			}
		}
		for range 2 {
			p, err := t.c.List(ctx, t.bucket, t.prefix, "", "", 1000)
			left = left[:0]
			for _, o := range p.Objects {
				if strings.HasPrefix(o.Key, t.prefix) {
					left = append(left, o.Key)
				}
			}
			if err != nil || len(left) == 0 {
				break
			}
			_, _ = t.c.Delete(ctx, t.bucket, left)
		}
	}
	if t.made {
		name := strings.TrimSuffix(t.prefix, "/")
		if err := t.c.RemoveBucket(ctx, name); err != nil && !errors.Is(err, objects.ErrNotFound) {
			left = append(left, name+"/")
		}
	}
	return left
}
