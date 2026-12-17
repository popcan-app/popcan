package gitpack

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"crypto/sha1" //nolint:gosec // git sums packs with SHA-1
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
)

type raw struct {
	kind int
	size int
	ref  []byte
	data []byte
}

func build(objects ...raw) []byte {
	var b bytes.Buffer
	b.WriteString("PACK")
	_ = binary.Write(&b, binary.BigEndian, uint32(2))
	_ = binary.Write(&b, binary.BigEndian, uint32(len(objects)))
	for _, o := range objects {
		size := o.size
		if size == 0 {
			size = len(o.data)
		}
		c := byte(o.kind<<4 | size&15)
		for size >>= 4; size > 0; size >>= 7 {
			b.WriteByte(c | 0x80)
			c = byte(size & 0x7f)
		}
		b.WriteByte(c)
		b.Write(o.ref)
		z := zlib.NewWriter(&b)
		_, _ = z.Write(o.data)
		_ = z.Close()
	}
	sum := sha1.Sum(b.Bytes()) //nolint:gosec // see the import
	b.Write(sum[:])
	return b.Bytes()
}

func read(b []byte, base Base, l Limits) (*Pack, error) {
	return Read(bufio.NewReader(bytes.NewReader(b)), base, l)
}

// add is a delta that puts text after the whole base.
func add(base int, text string) []byte {
	b := binary.AppendUvarint(nil, uint64(base))
	b = binary.AppendUvarint(b, uint64(base+len(text)))
	b = append(b, 0x80|0x10|0x20, byte(base), byte(base>>8))
	return append(append(b, byte(len(text))), text...)
}

func blobID(s string) plumbing.Hash { return plumbing.ComputeHash(plumbing.BlobObject, []byte(s)) }

func TestReadsWhatGoGitPacks(t *testing.T) {
	t.Parallel()
	st := memory.NewStorage()
	want := map[plumbing.Hash]string{}
	hashes := []plumbing.Hash{}
	for i := range 30 {
		text := strings.Repeat("a line that all of them have\n", 40) + strings.Repeat("x", i)
		o := st.NewEncodedObject()
		o.SetType(plumbing.BlobObject)
		w, _ := o.Writer()
		_, _ = io.WriteString(w, text)
		h, _ := st.SetEncodedObject(o)
		want[h], hashes = text, append(hashes, h)
	}
	for _, refs := range []bool{false, true} {
		var b bytes.Buffer
		if _, err := packfile.NewEncoder(&b, st, refs).Encode(hashes, 10); err != nil {
			t.Fatal(err)
		}
		b.WriteString("after")
		in := bufio.NewReader(&b)
		p, err := Read(in, nil, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		if rest, _ := io.ReadAll(in); string(rest) != "after" {
			t.Errorf("read past the pack: %q is left", rest)
		}
		for h, text := range want {
			if string(p.Objects[h].Data) != text {
				t.Errorf("%s is wrong", h)
			}
		}
	}
}

func TestDeltas(t *testing.T) {
	t.Parallel()
	first, base := blobID("one"), blobID("server")
	b := build(
		raw{kind: 7, ref: first[:], data: add(3, "two")},
		raw{kind: 3, data: []byte("one")},
		raw{kind: 7, ref: base[:], data: add(6, "!")},
		raw{kind: 3, data: nil},
	)
	p, err := read(b, func(h plumbing.Hash) (Object, error) {
		if h != base {
			return Object{}, errors.New("no")
		}
		return Object{Type: plumbing.BlobObject, Data: []byte("server")}, nil
	}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"one", "onetwo", "server!", ""} {
		if o, ok := p.Objects[blobID(text)]; !ok || string(o.Data) != text {
			t.Errorf("%q is missing", text)
		}
	}
	if _, err := read(b, nil, Limits{}); !errors.Is(err, ErrCorrupt) {
		t.Error("a delta without its base was taken:", err)
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	zeros := make([]byte, 4<<20)
	one := raw{kind: 3, data: []byte("x")}
	for name, c := range map[string]struct {
		pack []byte
		l    Limits
		want error
	}{
		"wire":         {build(raw{kind: 3, data: []byte(strings.Repeat("abcdefgh", 20))}), Limits{Wire: 20}, ErrTooBig},
		"objects":      {build(one, one, one), Limits{Objects: 2}, ErrTooBig},
		"inflated":     {build(raw{kind: 3, data: zeros}), Limits{Inflated: 1 << 20}, ErrTooBig},
		"kept":         {build(raw{kind: 3, data: zeros[:1000]}, raw{kind: 3, data: zeros[:1001]}), Limits{Kept: 1500}, ErrTooBig},
		"tree":         {build(raw{kind: 2, data: make([]byte, maxObject+1)}), Limits{}, ErrTooBig},
		"longer":       {build(raw{kind: 3, size: 3, data: []byte("abcd")}), Limits{}, ErrCorrupt},
		"shorter":      {build(raw{kind: 3, size: 5, data: []byte("abcd")}), Limits{}, ErrCorrupt},
		"unknown kind": {build(raw{kind: 5, data: []byte("a")}), Limits{}, ErrCorrupt},
		"offset":       {build(raw{kind: 6, ref: []byte{100}, data: []byte("a")}), Limits{}, ErrCorrupt},
		"no sum":       {build(one)[:20], Limits{}, ErrCorrupt},
		"empty":        {nil, Limits{}, ErrCorrupt},
	} {
		if _, err := read(c.pack, nil, c.l); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b := build(one)
	b[len(b)-1] ^= 1
	if _, err := read(b, nil, Limits{}); !errors.Is(err, ErrCorrupt) {
		t.Error("a wrong sum was taken:", err)
	}
	h := blobID("x")
	grow := binary.AppendUvarint(binary.AppendUvarint(nil, 1), 1<<40)
	if _, err := read(build(one, raw{kind: 7, ref: h[:], data: append(grow, 0x90, 1)}), nil, Limits{}); !errors.Is(err, ErrTooBig) {
		t.Error("a delta that says it is huge was taken:", err)
	}
}

func TestBigFilesAreNamed(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("0123456789", 100)
	h := blobID(big)
	p, err := read(build(raw{kind: 3, data: []byte(big)}, raw{kind: 7, ref: h[:], data: add(1000, "more")}, raw{kind: 3, data: []byte("small")}), nil, Limits{Blob: 999})
	if err != nil {
		t.Fatal(err)
	}
	if p.Big[h] != 1000 || len(p.Objects) != 1 {
		t.Errorf("%v %d", p.Big, len(p.Objects))
	}
}

func commitText(extra string) string {
	id := strings.Repeat("a", 40)
	return "tree " + id + "\nparent " + id + "\nauthor A <a@b> 1 +0000\ncommitter A <a@b> 1 +0000\n" + extra + "\nHello\n"
}

func TestParseCommit(t *testing.T) {
	t.Parallel()
	c, err := ParseCommit([]byte(commitText("gpgsig -----BEGIN\n abc\n")))
	if err != nil || len(c.Parents) != 1 || c.Message != "Hello\n" {
		t.Fatal(c, err)
	}
	id := strings.Repeat("b", 40)
	for name, text := range map[string]string{
		"a second tree":    commitText("tree " + id + "\n"),
		"a late parent":    commitText("parent " + id + "\n"),
		"no committer":     strings.Replace(commitText(""), "committer", "someone", 1),
		"a zero":           commitText("x\x00y\n"),
		"upper case":       strings.Replace(commitText(""), "aaaa", "AAAA", 1),
		"nothing":          "",
		"too many parents": strings.Replace(commitText(""), "author", strings.Repeat("parent "+id+"\n", 20)+"author", 1),
	} {
		if _, err := ParseCommit([]byte(text)); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if _, err := ParseCommit([]byte(commitText(strings.Repeat("x", MaxCommit)))); !errors.Is(err, ErrTooBig) {
		t.Error(err)
	}
}

func treeText(entries ...string) []byte {
	var b []byte
	for _, e := range entries {
		b = append(append(append(b, e...), 0), make([]byte, 20)...)
	}
	return b
}

func TestParseTree(t *testing.T) {
	t.Parallel()
	got, err := ParseTree(treeText("100644 a.ts", "40000 a", "120000 link", "160000 sub"))
	if err != nil || len(got) != 4 || got[1].Mode != filemode.Dir {
		t.Fatal(got, err)
	}
	for name, b := range map[string][]byte{
		"order": treeText("100644 b", "100644 a"), "twice": treeText("100644 a", "100644 a"), "file and folder": treeText("100644 a", "40000 a"),
		"git": treeText("40000 .GIT"), "up": treeText("40000 .."), "slash": treeText("100644 a/b"), "mode": treeText("100600 a"),
		"short": treeText("100644 a")[:10], "name": treeText("100644 "), "bytes": treeText("100644 \xff"),
	} {
		if _, err := ParseTree(b); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func FuzzRead(f *testing.F) {
	h := blobID("one")
	f.Add(build(raw{kind: 3, data: []byte("one")}, raw{kind: 7, ref: h[:], data: add(3, "two")}, raw{kind: 6, ref: []byte{20}, data: add(3, "x")}))
	f.Add(build(raw{kind: 2, data: treeText("100644 a")}))
	f.Fuzz(func(t *testing.T, b []byte) {
		l := Limits{Wire: 1 << 16, Kept: 1 << 18, Inflated: 1 << 20, Objects: 100, Blob: 1 << 10}
		for _, fix := range []bool{false, true} {
			if fix && len(b) > 20 {
				sum := sha1.Sum(b[:len(b)-20]) //nolint:gosec // see the import
				b = append(bytes.Clone(b[:len(b)-20]), sum[:]...)
			}
			p, err := read(b, func(plumbing.Hash) (Object, error) {
				return Object{Type: plumbing.BlobObject, Data: []byte("base")}, nil
			}, l)
			if err != nil {
				continue
			}
			total := int64(0)
			for h, o := range p.Objects {
				if total += int64(len(o.Data)); plumbing.ComputeHash(o.Type, o.Data) != h || o.Type == plumbing.BlobObject && int64(len(o.Data)) > l.Blob {
					t.Fatal("an object is not what it says")
				}
			}
			if total > l.Kept {
				t.Fatal("kept too much")
			}
		}
	})
}

func FuzzParseCommit(f *testing.F) {
	f.Add([]byte(commitText("")))
	f.Add([]byte(commitText("gpgsig a\n b\n")))
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := ParseCommit(b)
		if err != nil {
			return
		}
		var o object.Commit
		if o.Decode(encoded(plumbing.CommitObject, b)) != nil || o.TreeHash != c.Tree {
			t.Fatal("go-git reads another commit")
		}
	})
}

func FuzzParseTree(f *testing.F) {
	f.Add(treeText("100644 a.ts", "40000 a"))
	f.Fuzz(func(t *testing.T, b []byte) {
		got, err := ParseTree(b)
		if err != nil {
			return
		}
		var o object.Tree
		if err := o.Decode(encoded(plumbing.TreeObject, b)); err != nil || len(o.Entries) != len(got) {
			t.Fatal("go-git reads another tree", err)
		}
	})
}
