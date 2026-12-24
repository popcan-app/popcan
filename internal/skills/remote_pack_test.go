package skills

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/revlist"
	"github.com/go-git/go-git/v5/plumbing/storer"
)

func TestPackKeepsNoContentInMemory(t *testing.T) {
	t.Parallel()
	repo := MemoryRepo(func() time.Time { return time.Unix(1_800_000_000, 0) })
	for _, v := range []string{"a", "b", "c"} {
		if _, err := repo.Save("demo", map[string]string{"index.ts": "//" + strings.Repeat(v, 200_000)}, v, "Owner"); err != nil {
			t.Fatal(err)
		}
	}
	head, err := repo.pushHead()
	if err != nil {
		t.Fatal(err)
	}
	full := &pushObjects{repo: repo, stopped: t.Context().Err}
	hashes, err := revlist.Objects(full, []plumbing.Hash{head}, nil)
	if err != nil {
		t.Fatal(err)
	}
	pack := func(s storer.EncodedObjectStorer) []byte {
		var b bytes.Buffer
		if _, err := packfile.NewEncoder(&b, s, false).Encode(hashes, 0); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	if !bytes.Equal(pack(full), pack(packObjects{full})) {
		t.Error("the streamed pack differs")
	}
	for _, h := range hashes {
		o, err := packObjects{full}.EncodedObject(plumbing.AnyObject, h)
		if err != nil {
			t.Fatal(err)
		}
		if p, ok := o.(*packObject); !ok || p.hash != h {
			t.Fatalf("%T holds the content", o)
		}
	}
}
