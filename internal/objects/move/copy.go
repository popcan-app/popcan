package move

import (
	"cmp"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

const (
	workers = 16
	// batch is how many names are claimed at once.
	batch = 256
	// single is the largest file that is sent in one piece, so it keeps its fingerprint.
	single   = 1 << 30
	partSize = 64 << 20
	maxParts = 9000
	// maxFails is how many files in a row may fail before a round ends.
	maxFails = 24

	sideFrom = "from"
	sideTo   = "to"
)

var md5Form = regexp.MustCompile(`^[0-9a-f]{32}$`)

// sideError says which side did not do what it was asked.
type sideError struct {
	side string
	err  error
}

func (e *sideError) Error() string { return e.err.Error() }
func (e *sideError) Unwrap() error { return e.err }

func of(side string, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*sideError](err); ok {
		return err
	}
	return &sideError{side, err}
}

// end is one side with its client.
type end struct {
	objects.Client
	storage objects.Storage
	bucket  string
}

// copier copies files as they are now from one side to the other.
type copier struct {
	from, to end
	tags     bool
	single   int64
	part     int64
	// list hears of each write to the new side before it is sent. It is nil on a way back, where the side was the app's.
	list *table
	// odd are sides whose fingerprints look like an MD5 and are none.
	odd [2]atomic.Bool
}

// noted remembers an error of the file that is read, apart from one of the side that is written.
// Whoever sends it may still read when the answer is there.
type noted struct {
	src io.Reader
	mu  sync.Mutex
	sum hash.Hash
	n   int64
	bad error
}

func note(src io.Reader) *noted { return &noted{src: src, sum: md5.New()} }

func (n *noted) Read(p []byte) (int, error) {
	k, err := n.src.Read(p)
	n.mu.Lock()
	defer n.mu.Unlock()
	_, _ = n.sum.Write(p[:k])
	n.n += int64(k)
	if err != nil && !errors.Is(err, io.EOF) {
		n.bad = err
	}
	return k, err
}

func (n *noted) err() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.bad
}

// read is how much was read and its MD5.
func (n *noted) read() (int64, string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.n, hex.EncodeToString(n.sum.Sum(nil))
}

// errDoubt goes with an error after which the other side may still do what it was asked.
var errDoubt = errors.New("objects: a copy may still arrive")

func (c *copier) copy(ctx context.Context, r row) (row, error) {
	var last string
	for try := 0; ; try++ {
		out, sum, err := c.once(ctx, r)
		if !errors.Is(err, errDamage) {
			return out, err
		}
		if sum == last || try > 3 {
			if sum == last {
				c.learn(sum, out)
				return out, nil
			}
			return out, of(sideTo, objects.ErrStorage)
		}
		last = sum
	}
}

var errDamage = errors.New("objects: a fingerprint is not that of the content")

// learn is called when a file gave the same content twice and still another fingerprint: then that is no MD5.
func (c *copier) learn(sum string, r row) {
	for i, tag := range []string{r.srcTag, r.dstTag} {
		if md5Form.MatchString(tag) && tag != sum {
			c.odd[i].Store(true)
		}
	}
}

func (c *copier) damaged(sum string, r row) bool {
	for i, tag := range []string{r.srcTag, r.dstTag} {
		if md5Form.MatchString(tag) && tag != sum && !c.odd[i].Load() {
			return true
		}
	}
	return false
}

func (c *copier) once(ctx context.Context, r row) (row, string, error) {
	body, o, err := c.from.Get(ctx, c.from.bucket, r.name, objects.Range{})
	if errors.Is(err, objects.ErrNotFound) {
		return row{name: r.name}, "", c.remove(ctx, r.name)
	}
	if err != nil {
		return r, "", of(sideFrom, err)
	}
	defer func() { _ = body.Close() }()
	if c.tags {
		o.Tags, err = c.from.Tags(ctx, c.from.bucket, r.name)
		if err != nil && !errors.Is(err, objects.ErrUnsupported) {
			return r, "", of(sideFrom, err)
		}
	}
	out := row{name: r.name, size: o.Size, srcTag: o.ETag, srcAt: unix(o.Changed), copied: true}
	if out.srcTag == "" {
		return r, "", of(sideFrom, objects.ErrStorage)
	}
	first, err := c.first(ctx, r.name)
	if err != nil {
		return r, "", err
	}
	if o.Size > c.single {
		_ = body.Close()
		out.dstTag, err = c.large(ctx, r.name, o, first)
		return out, "", err
	}
	in := note(body)
	if err := c.begins(r.name); err != nil {
		return r, "", err
	}
	out.dstTag, err = c.to.Put(ctx, c.to.bucket, r.name, in, o.Size, o, first)
	n, text := in.read()
	if first.IfNone && errors.Is(err, objects.ErrCondition) {
		if out.dstTag, err = c.whose(ctx, r.name, sent{o.Size, o.Size, []string{text}, n == o.Size}); err != nil {
			return r, "", c.failed(r.name, err)
		}
	}
	if err != nil {
		return r, "", c.failed(r.name, c.why(ctx, in, err))
	}
	if c.damaged(text, out) {
		if c.list != nil {
			if err := c.list.unanswered(r.name); err != nil {
				return r, "", err
			}
		}
		return out, text, errDamage
	}
	return out, text, nil
}

// why says whose fault a write was that failed, and whether it may still happen.
func (c *copier) why(ctx context.Context, in *noted, err error) error {
	_, cut := errors.AsType[*s3.Cut](err)
	err = of(sideTo, err)
	if in != nil {
		if bad := in.err(); bad != nil {
			cut, err = true, of(sideFrom, bad)
		}
	}
	if cut && c.to.storage.Can.RefusesHalf == objects.Yes {
		return err
	}
	if cut || errors.Is(err, objects.ErrUnclear) || ctx.Err() != nil {
		return errors.Join(errDoubt, err)
	}
	return err
}

// remove deletes a file the other side no longer has. That answer has to come from a bucket that is there.
func (c *copier) remove(ctx context.Context, name string) error {
	if _, err := c.from.List(ctx, c.from.bucket, name, "", "", 1); err != nil {
		return of(sideFrom, err)
	}
	if ours, err := c.ours(ctx, name); err != nil || !ours {
		return err
	}
	left, err := c.to.Delete(ctx, c.to.bucket, []string{name})
	if err != nil {
		return c.why(ctx, nil, err)
	}
	if len(left) > 0 {
		return of(sideTo, objects.ErrStorage)
	}
	return nil
}

// large sends a file in parts, each read by itself, so that a line that breaks costs one part.
func (c *copier) large(ctx context.Context, name string, o objects.Object, first objects.Condition) (tag string, err error) {
	u, err := c.upload(ctx, name, o)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			end, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer stop()
			if bad := c.to.Abort(end, u); bad != nil && !errors.Is(bad, objects.ErrNotFound) {
				return
			}
		}
		if c.list != nil {
			_ = c.list.uploaded(u)
		}
	}()
	size := max(c.part, o.Size/maxParts+1)
	parts, sums := []objects.Part{}, []string{}
	for at := int64(0); at < o.Size; at += size {
		var p objects.Part
		sum, last := "", ""
		for try := 0; ; try++ {
			if p, sum, err = c.piece(ctx, u, len(parts)+1, o, objects.Range{From: at, Length: min(size, o.Size-at)}); err == nil {
				break
			}
			if errors.Is(err, errDamage) {
				if sum == last {
					c.odd[1].Store(true)
					break
				}
				last, err = sum, of(sideTo, objects.ErrStorage)
			}
			if try == 3 || ctx.Err() != nil || errors.Is(err, objects.ErrChanged) || errors.Is(err, objects.ErrNotFound) {
				return "", err
			}
			if !pause(ctx, time.Duration(try+1)*time.Second) {
				return "", ctx.Err()
			}
		}
		parts, sums = append(parts, p), append(sums, sum)
	}
	if err = c.begins(name); err != nil {
		return "", err
	}
	tag, err = c.to.Complete(ctx, u, parts, first)
	switch {
	case first.IfNone && errors.Is(err, objects.ErrUnsupported):
		tag, err = c.to.Complete(ctx, u, parts, objects.Condition{})
	case first.IfNone && errors.Is(err, objects.ErrCondition):
		if tag, err = c.whose(ctx, name, sent{o.Size, size, sums, true}); err != nil {
			return "", c.failed(name, err)
		}
		_ = c.to.Abort(ctx, u)
	}
	if errors.Is(err, objects.ErrNotFound) {
		// The upload was there a moment ago, so it may be finished already.
		err = errors.Join(errDoubt, err)
	}
	if err != nil {
		return "", c.failed(name, c.why(ctx, nil, err))
	}
	return tag, nil
}

func (c *copier) piece(ctx context.Context, u objects.Upload, number int, o objects.Object, r objects.Range) (objects.Part, string, error) {
	body, now, err := c.from.Get(ctx, c.from.bucket, o.Key, r)
	if err != nil {
		return objects.Part{}, "", of(sideFrom, err)
	}
	defer func() { _ = body.Close() }()
	if now.ETag != o.ETag || now.Size != o.Size {
		return objects.Part{}, "", of(sideFrom, objects.ErrChanged)
	}
	in := note(body)
	p, err := c.to.PutPart(ctx, u, number, in, r.Length)
	if err != nil {
		if bad := in.err(); bad != nil {
			return p, "", of(sideFrom, bad)
		}
		return p, "", of(sideTo, err)
	}
	_, text := in.read()
	if md5Form.MatchString(p.ETag) && p.ETag != text && !c.odd[1].Load() {
		return p, text, errDamage
	}
	return p, text, nil
}

func pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// round copies what is on the list once. It answers how many files it did and the first error of those it did not.
func (j *job) round(ctx context.Context, c *copier, final bool) (int64, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var (
		all   sync.WaitGroup
		mu    sync.Mutex
		first error
		// strange is a file in the way, which is no fault of a side.
		strange error
		fails   int
		copied  int64
	)
	back := j.back()
	fail := func(err error, ends bool) {
		mu.Lock()
		defer mu.Unlock()
		if first == nil || errors.Is(err, errTable) {
			first = err
		}
		if fails++; ends || fails >= maxFails {
			stop()
		}
	}
	work := make(chan row)
	for range workers {
		all.Go(func() {
			for r := range work {
				out, err := row{}, ctx.Err()
				if err == nil {
					out, err = c.copy(ctx, r)
				}
				switch {
				case err == nil:
					if err := j.list.done(back, out); err != nil {
						fail(err, true)
						continue
					}
					j.did(out.size)
					mu.Lock()
					copied++
					fails = 0
					mu.Unlock()
				case errors.Is(err, errDoubt):
					if e := j.list.doubt(r.name); e != nil {
						fail(e, true)
						continue
					}
					fail(err, false)
				case errors.Is(err, errForeign) && !errors.Is(err, errTable):
					j.list.drop(r.name)
					mu.Lock()
					strange = cmp.Or(strange, err)
					mu.Unlock()
				case errors.Is(err, objects.ErrChanged):
					j.list.drop(r.name)
				default:
					j.list.drop(r.name)
					fail(err, false)
				}
			}
		})
	}
	after := ""
	for ctx.Err() == nil {
		got, next, err := j.list.take(ctx, back, after, batch, final)
		if err != nil {
			fail(err, true)
			break
		}
		if next == "" {
			break
		}
		for _, r := range got {
			work <- r
		}
		after = next
	}
	close(work)
	all.Wait()
	if strange != nil && (first == nil || copied > 0 && !errors.Is(first, errTable)) {
		first = strange
	}
	return copied, first
}
