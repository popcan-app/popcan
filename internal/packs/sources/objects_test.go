package sources

import (
	"bytes"
	"compress/zlib"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
)

type rawObject struct {
	kind plumbing.ObjectType
	size int
	base []byte
	data []byte
}

func rawPack(objects ...rawObject) []byte {
	var b bytes.Buffer
	b.WriteString("PACK")
	_ = binary.Write(&b, binary.BigEndian, uint32(2))
	_ = binary.Write(&b, binary.BigEndian, uint32(len(objects)))
	for _, o := range objects {
		c, n := byte(o.kind)<<4|byte(o.size&15), o.size>>4
		for n > 0 {
			b.WriteByte(c | 0x80)
			c, n = byte(n&0x7f), n>>7
		}
		b.WriteByte(c)
		b.Write(o.base)
		z := zlib.NewWriter(&b)
		_, _ = z.Write(o.data)
		_ = z.Close()
	}
	sum := sha1.Sum(b.Bytes())
	return append(b.Bytes(), sum[:]...)
}

func blob(s string) rawObject { return rawObject{plumbing.BlobObject, len(s), nil, []byte(s)} }

func refDelta(base plumbing.Hash, delta []byte) rawObject {
	return rawObject{plumbing.REFDeltaObject, len(delta), base[:], delta}
}

func appending(base int, text string) []byte {
	d := binary.AppendUvarint(nil, uint64(base))
	d = binary.AppendUvarint(d, uint64(base+len(text)))
	d = append(d, 0x80|0x10, byte(base))
	return append(append(d, byte(len(text))), text...)
}

func pileOf(t testing.TB, b []byte, l limits) (*pile, error) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(t.TempDir(), "p"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if _, err := f.Write(b); err != nil {
		t.Fatal(err)
	}
	p, err := newPile(f, l)
	if err != nil {
		return nil, err
	}
	return p, p.index(t.Context())
}

func blobID(s string) plumbing.Hash { return plumbing.ComputeHash(plumbing.BlobObject, []byte(s)) }

func TestDeltasInAnyOrder(t *testing.T) {
	t.Parallel()
	if _, err := pileOf(t, rawPack(blob("hello"), refDelta(blobID("hello"), appending(5, "!")), refDelta(blobID("hello!"), appending(6, "?"))), packLimits); err != nil {
		t.Fatal(err)
	}
	p, err := pileOf(t, rawPack(refDelta(blobID("hello world"), appending(11, "!")), refDelta(blobID("hello"), appending(5, " world")), blob("hello")), packLimits)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"hello", "hello world", "hello world!"} {
		if b, err := p.read(blobID(want), plumbing.BlobObject, 100); err != nil || string(b) != want {
			t.Fatal(want, string(b), err)
		}
	}
	at := filepath.Join(t.TempDir(), "objects")
	if err := p.save(at); err != nil {
		t.Fatal(err)
	}
	again, err := newPile(p.f, packLimits)
	if err != nil || again.load(at) != nil {
		t.Fatal(err)
	}
	if b, err := again.read(blobID("hello world!"), plumbing.BlobObject, 100); err != nil || string(b) != "hello world!" {
		t.Fatal(string(b), err)
	}
	if _, err := again.read(blobID("hello world!"), plumbing.BlobObject, 5); !errors.Is(err, ErrTooBig) {
		t.Fatal(err)
	}
	if _, err := again.read(blobID("hello"), plumbing.TreeObject, 100); err == nil {
		t.Fatal("a file was read as a folder")
	}
}

func TestPacksThatLie(t *testing.T) {
	t.Parallel()
	small := limits{wire: 4 << 10, unpacked: 1 << 10, object: 512, objects: 4, depth: 2, work: 8 << 10}
	good := rawPack(blob("hello"))
	broken := bytes.Clone(good)
	broken[14] ^= 1
	for name, c := range map[string]struct {
		b    []byte
		want error
	}{
		"empty":              {nil, errDamaged},
		"no pack":            {[]byte(strings.Repeat("x", 100)), errDamaged},
		"another byte":       {broken, errDamaged},
		"cut off":            {good[:len(good)-1], errDamaged},
		"a longer file":      {rawPack(rawObject{plumbing.BlobObject, 4, nil, []byte("hello")}), errDamaged},
		"a shorter file":     {rawPack(rawObject{plumbing.BlobObject, 6, nil, []byte("hello")}), errDamaged},
		"no base":            {rawPack(refDelta(blobID("none"), appending(4, "!"))), errDamaged},
		"base after itself":  {rawPack(blob("a"), rawObject{plumbing.OFSDeltaObject, 6, []byte{0}, appending(1, "!")}), errDamaged},
		"unknown kind":       {rawPack(rawObject{5, 1, nil, []byte("a")}), errDamaged},
		"a large file":       {rawPack(blob(strings.Repeat("a", 513))), ErrTooBig},
		"many files":         {rawPack(blob("a"), blob("b"), blob("c"), blob("d"), blob("e")), ErrTooBig},
		"much together":      {rawPack(blob(strings.Repeat("a", 500)), blob(strings.Repeat("b", 500)), blob(strings.Repeat("c", 500))), ErrTooBig},
		"a delta that grows": {rawPack(blob("a"), refDelta(blobID("a"), append(binary.AppendUvarint([]byte{1}, 1<<30), 0x91, 0, 1))), ErrTooBig},
		"a long chain":       {rawPack(blob("a"), refDelta(blobID("a"), appending(1, "b")), refDelta(blobID("ab"), appending(2, "c")), refDelta(blobID("abc"), appending(3, "d"))), ErrTooBig},
		"more than it says":  {rawPack(blob("a"), refDelta(blobID("a"), append(appending(1, "b"), 1, 'c'))), errDamaged},
	} {
		if _, err := pileOf(t, c.b, small); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

func FuzzPile(f *testing.F) {
	f.Add(rawPack(blob("hello"), refDelta(blobID("hello"), appending(5, "!"))))
	f.Add(rawPack(blob("a"), rawObject{plumbing.OFSDeltaObject, 6, []byte{10}, appending(1, "!")}))
	f.Add([]byte("PACK"))
	l := limits{wire: 64 << 10, unpacked: 1 << 20, object: 64 << 10, objects: 100, depth: 8, work: 4 << 20}
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > sha1.Size {
			sum := sha1.Sum(b[:len(b)-sha1.Size])
			b = append(b[:len(b)-sha1.Size:len(b)-sha1.Size], sum[:]...)
		}
		p, err := pileOf(t, b, l)
		if err != nil {
			return
		}
		for _, o := range p.list {
			data, err := p.read(o.Hash, plumbing.ObjectType(o.Kind), l.object)
			if err != nil && !errors.Is(err, ErrTooBig) {
				t.Fatalf("an object that was named cannot be read: %v", err)
			}
			if err == nil && int64(len(data)) != o.Size {
				t.Fatal("size")
			}
		}
	})
}

func TestReadsWhatGitPacks(t *testing.T) {
	t.Parallel()
	r := newRepo(t, t.TempDir(), "a")
	rng := rand.New(rand.NewPCG(1, 2))
	text := strings.Repeat("a line that stays the same\n", 2000)
	for i := range 20 {
		files := map[string]string{}
		for j := range 10 {
			files[fmt.Sprintf("f%d/%d", i%3, j)] = text[:rng.IntN(len(text))] + fmt.Sprint(i, j)
		}
		r.commit(files)
	}
	r.git("gc", "-q", "--aggressive")
	packs, _ := filepath.Glob(filepath.Join(r.dir(), ".git/objects/pack/*.pack"))
	if len(packs) != 1 {
		t.Fatal(packs)
	}
	b, err := os.ReadFile(packs[0])
	if err != nil {
		t.Fatal(err)
	}
	p, err := pileOf(t, b, packLimits)
	if err != nil {
		t.Fatal(err)
	}
	deltas := 0
	for line := range strings.SplitSeq(r.git("cat-file", "--batch-all-objects", "--batch-check"), "\n") {
		var h, kind string
		var size int64
		_, _ = fmt.Sscan(line, &h, &kind, &size)
		k, err := plumbing.ParseObjectType(kind)
		if err != nil {
			t.Fatal(line)
		}
		data, err := p.read(plumbing.NewHash(h), k, packLimits.object)
		if err != nil || int64(len(data)) != size {
			t.Fatal(line, len(data), err)
		}
		if p.list[p.byHash[plumbing.NewHash(h)]].Base >= 0 {
			deltas++
		}
	}
	if deltas < 50 {
		t.Fatal("git made no deltas to speak of", deltas)
	}
}

func TestASourceThatIsTooBig(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	w := overHTTPS(t, root)
	b := newBench(t, func(o *Options) {
		o.net.roots = w.roots()
		o.limits = packLimits
		o.limits.unpacked = 64 << 10
	})
	s := b.addWeb(t, w, "packs.git")
	r.commit(join(pack("one", 2), map[string]string{"docs/film": strings.Repeat("0", 1<<20)}))
	if s = b.look(t, s.ID); s.Error != "too-big" || s.Packs != 1 {
		t.Fatalf("%+v", s)
	}
	same(t, b.ids(t, s.ID), []string{"one@1"})
	n := w.fetched.Load()
	b.later(askEvery)
	b.tick(t.Context())
	if w.fetched.Load() != n {
		t.Fatal("it was fetched again on the same day")
	}
	left, err := os.ReadDir(filepath.Join(b.o.Folder, s.ID))
	if err != nil || len(left) != 2 {
		t.Fatal(left, err)
	}
}

func TestDeletingStopsAFetch(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	reached := make(chan struct{})
	w.answer(func(_ http.ResponseWriter, r *http.Request) {
		close(reached)
		<-r.Context().Done()
	})
	done := make(chan error, 1)
	go func() {
		_, err := b.Look(t.Context(), s.ID)
		done <- err
	}()
	<-reached
	if err := b.Delete(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil && !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.o.Folder, s.ID)); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
