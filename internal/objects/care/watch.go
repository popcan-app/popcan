package care

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/desk"
)

// NoticeKind is something about a storage the owner has to hear.
type NoticeKind string

const (
	// NoticeLow is a disk that gets full, NoticeFull one that takes nothing more.
	NoticeLow  NoticeKind = "low"
	NoticeFull NoticeKind = "full"
	NoticeAway NoticeKind = "away"
	// NoticeGone is a bucket whose files are gone.
	NoticeGone NoticeKind = "gone"
	// NoticeOld are files a move left a month ago.
	NoticeOld NoticeKind = "old"
)

// Notice is told once. Over takes it back.
type Notice struct {
	Kind NoticeKind
	// Key names what it is about among those of its kind.
	Key  string
	Name string
	// Apps are the names of the apps that suffer.
	Apps  []string
	Bytes int64
	Free  int64
	Over  bool
}

func (c *Care) look(ctx context.Context) error {
	if c.o.Tell == nil {
		return nil
	}
	p, err := c.o.Desk.Page(ctx)
	if err != nil {
		return err
	}
	all, err := c.o.Desk.Kept(ctx)
	if err != nil {
		return err
	}
	if err := c.recall(ctx); err != nil {
		return err
	}
	now, found := c.o.Now(), []Notice{}
	for _, s := range p.Storages {
		n := Notice{Key: s.ID, Name: s.Name, Free: s.Free}
		for _, a := range s.Affected {
			n.Apps = append(n.Apps, a.Title)
		}
		switch {
		case s.State == objects.NoWrites:
			n.Kind = NoticeFull
		case s.State == objects.NearlyFull:
			n.Kind = NoticeLow
		case (s.State == objects.Away || s.State == objects.Refused) && s.Buckets > 0 && now.Sub(time.Unix(s.Since, 0)) >= awayFor:
			n.Kind = NoticeAway
		default:
			continue
		}
		found = append(found, n)
	}
	for _, k := range all {
		if k.Closed == objects.ClosedGone {
			found = append(found, Notice{Kind: NoticeGone, Key: k.Name, Name: k.Name})
		}
	}
	for _, o := range p.Old {
		if !o.Kept && now.Sub(time.Unix(o.Since, 0)) >= oldFiles {
			found = append(found, Notice{Kind: NoticeOld, Key: o.Move, Name: o.Bucket, Bytes: o.Bytes})
		}
	}
	is := map[string]bool{}
	for _, n := range found {
		at := string(n.Kind) + ":" + n.Key
		if is[at] = true; !c.told[at] {
			c.tell(ctx, at, n)
		}
	}
	// After a start nobody has asked the storages yet.
	asked := now.Sub(c.began).Abs() >= awayFor
	for _, s := range p.Storages {
		for _, kind := range []NoticeKind{NoticeLow, NoticeFull, NoticeAway} {
			c.over(ctx, is, Notice{Kind: kind, Key: s.ID, Name: s.Name, Over: true}, asked && (s.State == objects.Works || s.State == objects.NearlyFull || s.State == objects.NoWrites))
		}
	}
	for _, k := range all {
		c.over(ctx, is, Notice{Kind: NoticeGone, Key: k.Name, Name: k.Name, Over: true}, k.Closed == "")
	}
	c.forgotten(ctx, is, p, all)
	return nil
}

// forgotten takes back what was told of a storage or a bucket that is not there any more.
func (c *Care) forgotten(ctx context.Context, is map[string]bool, p objects.StoragesPage, all []desk.Kept) {
	for _, at := range slices.Sorted(maps.Keys(c.told)) {
		kind, key, _ := strings.Cut(at, ":")
		there := false
		switch NoticeKind(kind) {
		case NoticeLow, NoticeFull, NoticeAway:
			there = slices.ContainsFunc(p.Storages, func(s objects.StorageCard) bool { return s.ID == key })
		case NoticeGone:
			there = slices.ContainsFunc(all, func(k desk.Kept) bool { return k.Name == key })
		case NoticeOld:
			// The page hides old files while nobody said which side of a bucket holds.
			there = slices.ContainsFunc(p.Old, func(o objects.StorageOldFiles) bool { return o.Move == key && !o.Kept }) ||
				slices.ContainsFunc(all, func(k desk.Kept) bool { return k.Closed == objects.ClosedUnseen || k.Closed == objects.ClosedMoved })
		default:
			continue
		}
		if is[at] || there {
			continue
		}
		if c.told[at] {
			c.tell(ctx, at, Notice{Kind: NoticeKind(kind), Key: key, Name: key, Over: true})
		}
		delete(c.told, at)
	}
}

// over takes a notice back once it is sure that it does not hold. The first look after a start does it for all, since what
// was told last may not have been noted.
func (c *Care) over(ctx context.Context, is map[string]bool, n Notice, sure bool) {
	at := string(n.Kind) + ":" + n.Key
	if told, known := c.told[at]; is[at] || !sure || known && !told {
		return
	}
	c.tell(ctx, at, n)
}

func (c *Care) recall(ctx context.Context) error {
	if c.knows {
		return nil
	}
	all, err := c.o.Desk.Told(ctx)
	if err != nil {
		return err
	}
	for _, at := range all {
		c.told[at] = true
	}
	c.knows = true
	return nil
}

func (c *Care) tell(ctx context.Context, at string, n Notice) {
	c.o.Tell(ctx, n)
	c.told[at] = !n.Over
	if err := c.o.Desk.SetTold(ctx, at, !n.Over); err != nil {
		c.o.Log.Warn("what the owner was told was not noted", "err", err)
	}
}

// sweep ends uploads nobody went on with. A wrong clock would make every one of them old, so it waits while the clocks
// differ or this one jumped.
func (c *Care) sweep(ctx context.Context) error {
	now := c.o.Now()
	if gone := now.Sub(c.seen); gone < 0 || gone >= clockJump {
		c.jumped = now
	}
	c.seen = now
	if now.Sub(c.began).Abs() < sweepFirst || now.Sub(c.swept).Abs() < sweepEvery || !c.jumped.IsZero() && now.Sub(c.jumped).Abs() < sweepEvery {
		return nil
	}
	all, err := c.o.Desk.Kept(ctx)
	if err != nil {
		return err
	}
	c.swept = now
	var errs []error
	for _, k := range all {
		if k.Closed != "" || k.Moving {
			continue
		}
		if err := c.sweepOne(ctx, k.Name, k.Storage); err != nil && !errors.Is(err, objects.ErrUnsupported) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (c *Care) sweepOne(ctx context.Context, bucket, storage string) error {
	inside := c.o.Gate.Inside()
	all, err := inside.Uploads(ctx, bucket)
	if err != nil {
		return err
	}
	s, err := c.o.Clients.Client(ctx, storage)
	if err != nil {
		return err
	}
	now, there := c.o.Now(), s.Clock()
	if there.IsZero() || now.Sub(there).Abs() > clocksApart {
		return nil
	}
	all = slices.DeleteFunc(all, func(u objects.Upload) bool { return u.Began.IsZero() || now.Sub(u.Began) < uploadsStay })
	for _, u := range all {
		if err := inside.Abort(ctx, u); err != nil && !errors.Is(err, objects.ErrNotFound) {
			return err
		}
	}
	if len(all) > 0 {
		c.o.Log.Info("uploads that were never finished are gone", "bucket", bucket, "uploads", len(all))
	}
	return nil
}
