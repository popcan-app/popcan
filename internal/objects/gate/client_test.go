package gate_test

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

// The client on its own over the storage Popcan runs. It stands here for the helper that starts it.
func TestTheClientOverVersity(t *testing.T) {
	t.Parallel()
	address, _ := versity(t)
	l, ctx := newLand(t), t.Context()
	c := l.add("sto_a", address, allYes)
	must(t, c.MakeBucket(ctx, "box"))
	want(t, c.MakeBucket(ctx, "box"), objects.ErrExists)
	want(t, c.MakeBucket(ctx, "../box"), objects.ErrInvalid)
	names, err := c.Buckets(ctx)
	must(t, err)
	if !slices.Equal(names, []string{"box"}) {
		t.Fatal(names)
	}
	keeps, err := c.Keeps(ctx, "box")
	must(t, err)
	if keeps != (objects.Keeps{}) {
		t.Fatal(keeps)
	}
	_, err = c.Keeps(ctx, "nobox")
	want(t, err, objects.ErrNotFound)

	o := objects.Object{
		Type: "text/x", Headers: map[string]string{"Cache-Control": "no-store", "Content-Encoding": "x", "Expires": "Thu, 01 Jan 2099 00:00:00 GMT"},
		Meta: map[string]string{"who-is": "me ü"}, Tags: map[string]string{"a b": "c+d=e"},
	}
	key := "a b/ü+%/x?y#z"
	tag, err := c.Put(ctx, "box", key, strings.NewReader("0123456789"), 10, o, objects.Condition{IfNone: true})
	must(t, err)
	_, err = c.Put(ctx, "box", key, strings.NewReader("x"), 1, o, objects.Condition{IfNone: true})
	want(t, err, objects.ErrCondition)
	_, err = c.Put(ctx, "box", key, strings.NewReader("short"), 6, o, objects.Condition{})
	want(t, err, objects.ErrInvalid)
	got, err := c.Head(ctx, "box", key)
	must(t, err)
	if got.ETag != tag || got.Size != 10 || got.Type != "text/x" || got.Headers["Expires"] != o.Headers["Expires"] || got.Headers["Content-Encoding"] != "x" || got.Meta["who-is"] != "me ü" || got.Changed.IsZero() {
		t.Fatalf("%+v", got)
	}
	tags, err := c.Tags(ctx, "box", key)
	must(t, err)
	if tags["a b"] != "c+d=e" || len(tags) != 1 {
		t.Fatal(tags)
	}
	must(t, c.SetTags(ctx, "box", key, nil))
	tags, err = c.Tags(ctx, "box", key)
	must(t, err)
	if len(tags) != 0 {
		t.Fatal(tags)
	}
	for r, is := range map[objects.Range]string{{}: "0123456789", {From: 8}: "89", {From: 2, Length: 3}: "234", {From: 0, Length: 1}: "0", {From: 9, Length: 50}: "9"} {
		f, o, err := c.Get(ctx, "box", key, r)
		must(t, err)
		raw, err := io.ReadAll(f)
		must(t, err)
		must(t, f.Close())
		if string(raw) != is || o.Size != 10 {
			t.Fatalf("%+v: %q of %d", r, raw, o.Size)
		}
	}
	_, _, err = c.Get(ctx, "box", key, objects.Range{From: 10})
	want(t, err, objects.ErrInvalid)

	for _, clash := range []string{key + "/below", "a b"} {
		_, err = c.Put(ctx, "box", clash, strings.NewReader("x"), 1, objects.Object{}, objects.Condition{})
		want(t, err, objects.ErrInvalid)
	}

	u, err := c.Upload(ctx, "box", "big", o)
	must(t, err)
	part := bytes.Repeat([]byte("p"), 5<<20)
	one, err := c.PutPart(ctx, u, 1, bytes.NewReader(part), int64(len(part)))
	must(t, err)
	two, err := c.CopyPart(ctx, u, 2, "box", key, objects.Range{From: 1, Length: 2})
	must(t, err)
	three, err := c.CopyPart(ctx, u, 3, "box", key, objects.Range{})
	want(t, err, nil)
	open, err := c.Uploads(ctx, "box")
	must(t, err)
	parts, err := c.Parts(ctx, u)
	must(t, err)
	if len(open) != 1 || open[0].ID != u.ID || open[0].Key != "big" || !slices.Equal(parts, []objects.Part{one, two, three}) || three.Size != 10 {
		t.Fatal(open, parts)
	}
	_, err = c.Complete(ctx, u, []objects.Part{one, {Number: 2, ETag: "00000000000000000000000000000000"}}, objects.Condition{})
	want(t, err, objects.ErrInvalid)
	_, err = c.Complete(ctx, u, []objects.Part{one, two}, objects.Condition{})
	if no, ok := errors.AsType[*s3.Refusal](err); err != nil && ok {
		t.Fatal(no.Status, no.Code)
	}
	must(t, err)
	v, err := c.Upload(ctx, "box", "big", o)
	must(t, err)
	must(t, c.Abort(ctx, v))
	want(t, c.Abort(ctx, v), objects.ErrNotFound)

	want(t, c.RemoveBucket(ctx, "box"), objects.ErrInUse)
	failed, err := c.Delete(ctx, "box", []string{"big", key, "never", "a/../b"})
	must(t, err)
	if !slices.Equal(failed, []string{"a/../b"}) {
		t.Fatal(failed)
	}
	must(t, c.RemoveBucket(ctx, "box"))
}
