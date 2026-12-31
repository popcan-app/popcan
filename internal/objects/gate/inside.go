package gate

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

func (g *gate) Inside() objects.Client { return inside{g} }

// inside is the way of the panel and of cleaning.
type inside struct{ g *gate }

func (i inside) at(ctx context.Context, bucket string) (objects.Client, objects.Bucket, error) {
	b, err := i.g.read(bucket)
	if err != nil {
		return nil, b, err
	}
	c, err := i.g.o.Clients.Client(ctx, b.At.Storage)
	return c, b, err
}

func named(keys ...string) error {
	for _, k := range keys {
		if !s3.Name(k) || hidden(k) {
			return objects.ErrInvalid
		}
	}
	return nil
}

// write is a change the caller may stop waiting for. The storage may do it all the same, so it counts as running until
// its answer is there.
func (i inside) write(ctx context.Context, bucket string, keys []string, grows, asked bool, do func(ctx context.Context, c objects.Client, b objects.Bucket) error) error {
	over := make(chan error, 1)
	go func() {
		err := objects.ErrUnclear
		defer func() {
			if recover() != nil {
				i.g.o.Log.Error("the gate broke at a change of Popcan")
			}
			over <- err
		}()
		err = i.g.change(ctx, bucket, keys, grows, asked, func(b objects.Bucket) error {
			c, err := i.g.o.Clients.Client(ctx, b.At.Storage)
			if err != nil {
				return err
			}
			return do(context.WithoutCancel(ctx), c, b)
		})
	}()
	select {
	case err := <-over:
		return err
	case <-ctx.Done():
		return objects.ErrUnclear
	}
}

// lent is a body that may not be read any more once its owner stopped waiting.
type lent struct {
	ctx context.Context
	mu  sync.Mutex
	src io.Reader
}

func (l *lent) Read(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.ctx.Err(); err != nil {
		return 0, err
	}
	return l.src.Read(p)
}

func (i inside) can(b objects.Bucket) objects.Can {
	s, _ := i.g.o.Storages.Storage(b.At.Storage)
	return s.Can
}

func (i inside) List(ctx context.Context, bucket, prefix, delimiter, next string, most int) (objects.Page, error) {
	m, err := readMark(next)
	if err != nil {
		return objects.Page{}, objects.ErrInvalid
	}
	c, b, err := i.at(ctx, bucket)
	if err != nil {
		return objects.Page{}, err
	}
	return i.g.list(ctx, c, b, prefix, delimiter, m, most)
}

func (i inside) Head(ctx context.Context, bucket, key string) (objects.Object, error) {
	if err := named(key); err != nil {
		return objects.Object{}, err
	}
	c, b, err := i.at(ctx, bucket)
	if err != nil {
		return objects.Object{}, err
	}
	return c.Head(ctx, b.At.Bucket, key)
}

func (i inside) Get(ctx context.Context, bucket, key string, r objects.Range) (io.ReadCloser, objects.Object, error) {
	if err := named(key); err != nil {
		return nil, objects.Object{}, err
	}
	c, b, err := i.at(ctx, bucket)
	if err != nil {
		return nil, objects.Object{}, err
	}
	return c.Get(ctx, b.At.Bucket, key, r)
}

func (i inside) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, o objects.Object, cond objects.Condition) (string, error) {
	if err := named(key); err != nil {
		return "", err
	}
	tag := make(chan string, 1)
	err := i.write(ctx, bucket, []string{key}, true, cond != objects.Condition{}, func(on context.Context, c objects.Client, b objects.Bucket) error {
		if able(i.can(b), cond, o) != nil {
			return objects.ErrUnsupported
		}
		got, err := c.Put(on, b.At.Bucket, key, &lent{ctx: ctx, src: body}, size, o, cond)
		if err == nil {
			tag <- got
			i.g.o.Table.Wrote(bucket, size, false)
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return <-tag, nil
}

func (i inside) Delete(ctx context.Context, bucket string, keys []string) ([]string, error) {
	if err := named(keys...); err != nil {
		return keys, err
	}
	keys = append([]string{}, keys...)
	failed := make(chan []string, 1)
	err := i.write(ctx, bucket, keys, false, false, func(on context.Context, c objects.Client, b objects.Bucket) error {
		left, err := c.Delete(on, b.At.Bucket, keys)
		failed <- left
		return err
	})
	select {
	case left := <-failed:
		return left, err
	default:
		return keys, err
	}
}

func (i inside) Tags(ctx context.Context, bucket, key string) (map[string]string, error) {
	if err := named(key); err != nil {
		return nil, err
	}
	c, b, err := i.at(ctx, bucket)
	if err != nil {
		return nil, err
	}
	return c.Tags(ctx, b.At.Bucket, key)
}

func (i inside) Upload(ctx context.Context, bucket, key string, o objects.Object) (objects.Upload, error) {
	if err := named(key); err != nil {
		return objects.Upload{}, err
	}
	got := make(chan objects.Upload, 1)
	err := i.write(ctx, bucket, nil, true, false, func(on context.Context, c objects.Client, b objects.Bucket) error {
		if able(i.can(b), objects.Condition{}, o) != nil {
			return objects.ErrUnsupported
		}
		u, err := c.Upload(on, b.At.Bucket, key, o)
		if err != nil {
			return err
		}
		u.Bucket, u.ID = bucket, uploadID(b.At.Gen, u.ID)
		i.g.alive(bucket, u.ID, true)
		got <- u
		return nil
	})
	if err != nil {
		return objects.Upload{}, err
	}
	return <-got, nil
}

func (i inside) Uploads(ctx context.Context, bucket string) ([]objects.Upload, error) {
	c, b, err := i.at(ctx, bucket)
	if err != nil {
		return nil, err
	}
	all, err := c.Uploads(ctx, b.At.Bucket)
	for n := range all {
		all[n].Bucket, all[n].ID = bucket, uploadID(b.At.Gen, all[n].ID)
	}
	return all, err
}

func real(b objects.Bucket, u objects.Upload) (objects.Upload, error) {
	id, err := realUpload(b, u.ID)
	if err != nil {
		return u, objects.ErrNotFound
	}
	u.Bucket, u.ID = b.At.Bucket, id
	return u, nil
}

func (i inside) part(ctx context.Context, u objects.Upload, do func(ctx context.Context, c objects.Client, b objects.Bucket, at objects.Upload) (objects.Part, error)) (objects.Part, error) {
	got := make(chan objects.Part, 1)
	err := i.write(ctx, u.Bucket, nil, true, false, func(on context.Context, c objects.Client, b objects.Bucket) error {
		at, err := real(b, u)
		if err != nil {
			return err
		}
		i.g.alive(u.Bucket, u.ID, true)
		p, err := do(on, c, b, at)
		if err == nil {
			got <- p
			i.g.o.Table.Wrote(u.Bucket, p.Size, false)
		}
		return err
	})
	if err != nil {
		return objects.Part{}, err
	}
	return <-got, nil
}

func (i inside) PutPart(ctx context.Context, u objects.Upload, number int, body io.Reader, size int64) (objects.Part, error) {
	return i.part(ctx, u, func(on context.Context, c objects.Client, _ objects.Bucket, at objects.Upload) (objects.Part, error) {
		return c.PutPart(on, at, number, &lent{ctx: ctx, src: body}, size)
	})
}

func (i inside) CopyPart(ctx context.Context, u objects.Upload, number int, bucket, key string, r objects.Range) (objects.Part, error) {
	if err := named(key); err != nil {
		return objects.Part{}, err
	}
	return i.part(ctx, u, func(on context.Context, c objects.Client, b objects.Bucket, at objects.Upload) (objects.Part, error) {
		from, err := i.g.read(bucket)
		if err != nil {
			return objects.Part{}, err
		}
		if from.At.Storage != b.At.Storage || i.can(b).CopyParts != objects.Yes {
			return objects.Part{}, objects.ErrUnsupported
		}
		return c.CopyPart(on, at, number, from.At.Bucket, key, r)
	})
}

func (i inside) Parts(ctx context.Context, u objects.Upload) ([]objects.Part, error) {
	c, b, err := i.at(ctx, u.Bucket)
	if err != nil {
		return nil, err
	}
	at, err := real(b, u)
	if err != nil {
		return nil, err
	}
	return c.Parts(ctx, at)
}

func (i inside) Complete(ctx context.Context, u objects.Upload, parts []objects.Part, cond objects.Condition) (string, error) {
	if err := named(u.Key); err != nil {
		return "", err
	}
	tag := make(chan string, 1)
	err := i.write(ctx, u.Bucket, []string{u.Key}, true, cond != objects.Condition{}, func(on context.Context, c objects.Client, b objects.Bucket) error {
		at, err := real(b, u)
		if err != nil {
			return err
		}
		if able(i.can(b), cond, objects.Object{}) != nil {
			return objects.ErrUnsupported
		}
		got, err := c.Complete(on, at, parts, cond)
		if err == nil {
			i.g.alive(u.Bucket, u.ID, false)
			tag <- got
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return <-tag, nil
}

func (i inside) Abort(ctx context.Context, u objects.Upload) error {
	return i.write(ctx, u.Bucket, nil, false, false, func(on context.Context, c objects.Client, b objects.Bucket) error {
		at, err := real(b, u)
		if err != nil {
			return err
		}
		err = c.Abort(on, at)
		if err == nil || errors.Is(err, objects.ErrNotFound) {
			i.g.alive(u.Bucket, u.ID, false)
		}
		return err
	})
}

func (inside) MakeBucket(context.Context, string) error   { return objects.ErrUnsupported }
func (inside) RemoveBucket(context.Context, string) error { return objects.ErrUnsupported }

// Buckets is not answered here: the table knows a bucket by its name alone. Desk has the list.
func (inside) Buckets(context.Context) ([]string, error) { return nil, objects.ErrUnsupported }

func (i inside) Keeps(ctx context.Context, bucket string) (objects.Keeps, error) {
	c, b, err := i.at(ctx, bucket)
	if err != nil {
		return objects.Keeps{}, err
	}
	return c.Keeps(ctx, b.At.Bucket)
}

func (i inside) Clock() time.Time { return i.g.o.Now() }
