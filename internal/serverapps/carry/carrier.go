package carry

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// Rounds is how often a folder in use is copied at most, Enough the bytes of a round after which one more gains little.
	Rounds = 3
	Enough = 100 << 20

	spare     = 64 << 20
	firstWait = time.Second
	mostWait  = 30 * time.Second
)

// Dial opens a connection to the socket of one side.
type Dial func(ctx context.Context) (net.Conn, error)

// Carrier runs the rounds from the main machine. It goes on after a cut until its context ends, and every call can be
// repeated.
type Carrier struct {
	From, To Dial
	// Streams is how many parts are copied at once, 1 to MaxStreams.
	Streams int
	// Over is for a side that takes and had the folder from before.
	Over bool
	Log  *slog.Logger

	moved atomic.Int64
}

// Moved is how many bytes went over, both ways.
func (c *Carrier) Moved() int64 { return c.moved.Load() }

func open(ctx context.Context, d Dial, a ask) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, greet)
	defer cancel()
	s, err := d(ctx)
	if err != nil {
		return nil, errors.Join(errCut, err)
	}
	// The other side may be waiting for the end of the turn before.
	stop := context.AfterFunc(ctx, func() { _ = s.SetDeadline(time.Unix(1, 0)) })
	answer := make([]byte, 1)
	err = writeLine(s, a)
	if err == nil {
		_, err = io.ReadFull(s, answer)
	}
	if !stop() || err != nil {
		_ = s.Close()
		return nil, errors.Join(errCut, err)
	}
	if answer[0] != yes {
		_ = s.Close()
		return nil, ErrRefused
	}
	return s, nil
}

// lineOf reads the next line that says something.
func lineOf(ctx context.Context, s net.Conn, into any) error {
	defer context.AfterFunc(ctx, func() { _ = s.Close() })()
	one := make([]byte, 1)
	for {
		_ = s.SetReadDeadline(time.Now().Add(maxSilent))
		if _, err := io.ReadFull(s, one); err != nil {
			return errCut
		}
		if one[0] == '\n' {
			continue
		}
		err := readLine(io.MultiReader(newOnce(one[0]), s), into)
		if err != nil && !errors.Is(err, ErrMessage) {
			return errCut
		}
		return err
	}
}

type once struct {
	b    byte
	done bool
}

func newOnce(b byte) *once { return &once{b: b} }

func (o *once) Read(p []byte) (int, error) {
	if o.done || len(p) == 0 {
		return 0, io.EOF
	}
	o.done, p[0] = true, o.b
	return 1, nil
}

func (c *Carrier) again(ctx context.Context, what string, do func() error) error {
	wait := firstWait
	for {
		before := c.moved.Load()
		err := do()
		if err == nil || !errors.Is(err, errCut) || errors.Is(err, ErrEnded) || errors.Is(err, ErrRoom) {
			return err
		}
		if ctx.Err() != nil {
			return errors.Join(ctx.Err(), err)
		}
		if c.moved.Load()-before > 1<<20 {
			wait = firstWait
		}
		c.Log.Info("a copy between machines goes on after a cut", "round", what, "in", wait, "err", err)
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), err)
		case <-time.After(wait):
		}
		wait = min(2*wait, mostWait)
	}
}

func measure(ctx context.Context, d Dial) (Size, error) {
	var out Size
	s, err := open(ctx, d, ask{Do: doSize})
	if err != nil {
		return out, err
	}
	defer s.Close()
	if err := lineOf(ctx, s, &out); err != nil {
		return out, err
	}
	if out.Files < 0 || out.Disk < 0 || out.Free < 0 || out.Inodes < 0 {
		return Size{}, ErrMessage
	}
	return out, nil
}

// Sizes measures both sides.
func (c *Carrier) Sizes(ctx context.Context) (from, to Size, err error) {
	err = c.again(ctx, doSize, func() error {
		var err error
		if from, err = measure(ctx, c.From); err == nil {
			to, err = measure(ctx, c.To)
		}
		return err
	})
	return from, to, err
}

// Fits is ErrRoom when what is missing at the other side needs more than its disk has left, with a twentieth to spare.
func Fits(from, to Size) error {
	need := max(from.Disk-to.Disk, 0)
	if need+need/20+spare > to.Free || to.Inodes > 0 && from.Files-to.Files > to.Inodes {
		return ErrRoom
	}
	return nil
}

// Warm copies the folder while it is in use, a few times when much changes meanwhile.
func (c *Carrier) Warm(ctx context.Context) error {
	from, to, err := c.Sizes(ctx)
	if err != nil {
		return err
	}
	if err := Fits(from, to); err != nil {
		return err
	}
	for range Rounds {
		before := c.Moved()
		if _, err := c.round(ctx, part, c.streams()*partsEach, 0); err != nil {
			return err
		}
		if c.Moved()-before < Enough {
			break
		}
	}
	if c.Over {
		_, err := c.round(ctx, over, 1, 0)
		return err
	}
	return nil
}

// Last copies the rest of a folder nothing uses any more, deletes what is too much and compares both sides, without
// what is in the files. since is Now of the giving side from before the first Warm began, also when that one failed. It
// is 0 without one, and when the other side had a folder before and Over is not set.
func (c *Carrier) Last(ctx context.Context, since int64) (Report, error) {
	if since == 0 {
		from, to, err := c.Sizes(ctx)
		if err != nil {
			return Report{}, err
		}
		if err := Fits(from, to); err != nil {
			return Report{}, err
		}
	}
	for _, k := range []kind{fresh, whole} {
		if _, err := c.round(ctx, k, 1, since); err != nil {
			return Report{}, err
		}
	}
	return c.Compare(ctx, false)
}

// Compare holds both sides against each other, with contents also what is in every file. Differences are ErrDiffers.
func (c *Carrier) Compare(ctx context.Context, contents bool) (Report, error) {
	k := check
	if contents {
		k = deep
	}
	got, err := c.round(ctx, k, 1, 0)
	if err != nil {
		return Report{}, err
	}
	r := got[0].Report
	if r == nil || len(r.Differences) > maxDifferences || r.Deep != contents || r.Different < int64(len(r.Differences)) {
		return Report{}, ErrMessage
	}
	if !r.Same() {
		return *r, ErrDiffers
	}
	return *r, nil
}

func (c *Carrier) streams() int { return min(max(c.Streams, 1), MaxStreams) }

// round runs all parts of one kind and those that were cut again.
func (c *Carrier) round(ctx context.Context, k kind, of int, since int64) ([]told, error) {
	places := make(chan struct{}, c.streams())
	ends, left := make([]told, of), make([]int, of)
	for i := range left {
		left[i] = i
	}
	err := c.again(ctx, string(k), func() error {
		turn := rand.Text()
		errs := make([]error, len(left))
		// A new try is a new turn for all parts, so the first that is cut ends the others: what they have stays there.
		all, broken := context.WithCancel(ctx)
		defer broken()
		var wg sync.WaitGroup
		for i, p := range left {
			wg.Go(func() {
				places <- struct{}{}
				defer func() { <-places }()
				if all.Err() != nil {
					errs[i] = errCut
					return
				}
				ends[p], errs[i] = c.stream(all, ask{Do: doRound, Turn: turn, Kind: k, Part: p, Of: of, Since: since})
				if errs[i] != nil {
					broken()
				}
			})
		}
		wg.Wait()
		var cut []int
		var bad error
		for i, p := range left {
			switch err := errs[i]; {
			case errors.Is(err, errCut):
				cut = append(cut, p)
			case err != nil:
				bad = err
			}
		}
		if bad != nil {
			return bad
		}
		if left = cut; len(left) > 0 {
			return errCut
		}
		return nil
	})
	return ends, err
}

// stream runs one part. Both sides say how it ended, and only the one that takes knows that its disk is full.
func (c *Carrier) stream(ctx context.Context, a ask) (told, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	hear := a
	hear.Do, hear.Kind, hear.Since = doTold, "", 0
	var says, works [2]net.Conn
	for i, d := range []Dial{c.From, c.To} {
		s, err := open(ctx, d, hear)
		if err != nil {
			return told{}, err
		}
		defer s.Close()
		says[i] = s
	}
	for i, d := range []Dial{c.From, c.To} {
		s, err := open(ctx, d, a)
		if errors.Is(err, ErrRefused) {
			// That side began anew since the line before.
			err = errCut
		}
		if err != nil {
			return told{}, err
		}
		defer s.Close()
		works[i] = s
	}
	var ends [2]told
	var errs [2]error
	var wg sync.WaitGroup
	wg.Go(func() {
		defer context.AfterFunc(ctx, func() { _ = works[0].Close(); _ = works[1].Close() })()
		join(works[0], works[1], &c.moved)
	})
	for i := range says {
		wg.Go(func() {
			ends[i], errs[i] = ending(ctx, says[i])
			if errs[i] != nil {
				// The other side then ends as well and may say more.
				_ = works[0].Close()
				_ = works[1].Close()
				time.AfterFunc(greet, cancel)
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if errors.Is(err, ErrRoom) {
			return ends[0], ErrRoom
		}
	}
	for _, err := range errs {
		if err != nil && !errors.Is(err, errCut) {
			return ends[0], err
		}
	}
	return ends[0], errors.Join(errs[:]...)
}

func ending(ctx context.Context, s net.Conn) (told, error) {
	for {
		var t told
		if err := lineOf(ctx, s, &t); err != nil {
			return t, err
		}
		if t.Ended {
			return t, t.err()
		}
	}
}

type counted struct {
	io.Writer
	n *atomic.Int64
}

func (c counted) Write(p []byte) (int, error) {
	n, err := c.Writer.Write(p)
	if c.n != nil {
		c.n.Add(int64(n))
	}
	return n, err
}

// join hands on both directions until both ended, or one with an error.
func join(a, b net.Conn, n *atomic.Int64) {
	var wg sync.WaitGroup
	for _, x := range [][2]net.Conn{{a, b}, {b, a}} {
		wg.Go(func() {
			if _, err := io.Copy(counted{x[0], n}, x[1]); err != nil {
				_ = a.Close()
				_ = b.Close()
				return
			}
			halfClose(x[0])
		})
	}
	wg.Wait()
}
