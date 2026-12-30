package try

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
)

// lax is a storage that does one thing wrong and says yes to it.
type lax struct {
	*objectstest.Store
	conditions, halves, wrong, noTags, noCopy, noUploads bool
}

func (s *lax) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, o objects.Object, c objects.Condition) (string, error) {
	if s.noTags && len(o.Tags) > 0 {
		return "", objects.ErrUnsupported
	}
	if s.conditions {
		c = objects.Condition{}
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	if s.wrong && len(data) > 0 {
		data[0]++
	}
	if s.halves {
		size = int64(len(data))
	}
	return s.Store.Put(ctx, bucket, key, strings.NewReader(string(data)), size, o, c)
}

func (s *lax) CopyPart(ctx context.Context, u objects.Upload, n int, bucket, key string, r objects.Range) (objects.Part, error) {
	if s.noCopy {
		return objects.Part{}, objects.ErrUnsupported
	}
	return s.Store.CopyPart(ctx, u, n, bucket, key, r)
}

func (s *lax) Upload(ctx context.Context, bucket, key string, o objects.Object) (objects.Upload, error) {
	if s.noUploads {
		return objects.Upload{}, objects.ErrUnsupported
	}
	return s.Store.Upload(ctx, bucket, key, o)
}

func TestWhatAStorageCanDo(t *testing.T) {
	t.Parallel()
	all := objects.Can{ListBuckets: "yes", MakeBuckets: "yes", IfNoneMatch: "yes", IfMatch: "yes", Parts: "yes", CopyParts: "yes", Tags: "yes", RefusesHalf: "yes"}
	for name, x := range map[string]struct {
		c    lax
		want func(*objects.Can)
	}{
		"everything":            {lax{}, func(*objects.Can) {}},
		"heeds no condition":    {lax{conditions: true}, func(c *objects.Can) { c.IfNoneMatch, c.IfMatch = "no", "no" }},
		"keeps half a file":     {lax{halves: true}, func(c *objects.Can) { c.RefusesHalf = "no" }},
		"no tags":               {lax{noTags: true}, func(c *objects.Can) { c.Tags = "no" }},
		"no copies of parts":    {lax{noCopy: true}, func(c *objects.Can) { c.CopyParts = "no" }},
		"no large files at all": {lax{noUploads: true}, func(c *objects.Can) { c.Parts, c.CopyParts = "no", "no" }},
	} {
		x.c.Store = objectstest.NewStore()
		want := all
		x.want(&want)
		said := []string{}
		can, err := Outside(t.Context(), &x.c, "", func(r objects.StorageTried) { said = append(said, r.What) })
		if err != nil || can != want {
			t.Errorf("%s: %+v %v", name, can, err)
		}
		if !slices.Equal(said, Whats) {
			t.Errorf("%s: said %v", name, said)
		}
		if left, _ := x.c.Buckets(t.Context()); len(left) != 0 {
			t.Errorf("%s: %v stayed", name, left)
		}
	}
}

func TestADamagedFileEndsTheTest(t *testing.T) {
	t.Parallel()
	c := &lax{Store: objectstest.NewStore("mine"), wrong: true}
	_, err := Outside(t.Context(), c, "mine", nil)
	f, ok := errors.AsType[*Failure](err)
	if !ok || f.What != Write || !errors.Is(err, ErrWrong) || len(f.Left) != 0 || len(c.Files("mine")) != 0 {
		t.Fatal(err, c.Files("mine"))
	}
}

func TestFilesOfTheOwnerStay(t *testing.T) {
	t.Parallel()
	c := objectstest.NewStore("mine")
	if _, err := c.Put(t.Context(), "mine", "popcan-test", strings.NewReader("x"), 1, objects.Object{}, objects.Condition{}); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	_, err := Outside(ctx, c, "mine", func(r objects.StorageTried) {
		if r.What == Changes {
			stop()
		}
	})
	if !errors.Is(err, context.Canceled) || len(c.Files("mine")) != 1 {
		t.Fatal(err, c.Files("mine"))
	}
}
