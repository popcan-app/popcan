package workspace

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"testing"
)

type item struct {
	tar.Header
	body string
}

func plainFile(name, body string) item {
	return item{tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644}, body}
}

func archive(t testing.TB, items ...item) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, i := range items {
		h := i.Header
		h.Size = int64(len(i.body))
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(tw, i.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// rooted is what an engine makes of a folder: the same files below its name.
func rooted(t testing.TB, b []byte) []byte {
	t.Helper()
	items := []item{{Name: "workspace/", Typeflag: tar.TypeDir, Mode: 0o755}}
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return archive(t, items...)
		}
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(tr)
		h.Name = "workspace/" + h.Name
		items = append(items, item{*h, string(body)})
	}
}

func TestPackAndUnpack(t *testing.T) {
	files := []File{
		{Path: "AGENTS.md", Text: "guide", ReadOnly: true},
		{Path: ".popcan/examples/x/index.ts", Text: "x", ReadOnly: true},
		{Path: "AGENTS.local.md"},
		{Path: "apps/com.vinted/index.ts", Text: "one\n"},
		{Path: ".agents/rules/a.md", Text: "rule"},
	}
	b, err := Pack(files, Folders, 1000, 1001)
	if err != nil {
		t.Fatal(err)
	}
	owner := map[string]int{}
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		if _, twice := owner[h.Name]; twice {
			t.Errorf("%s is twice in it", h.Name)
		}
		owner[h.Name] = h.Uid
	}
	for name, uid := range map[string]int{
		".agents/": 0, ".popcan/": 0, ".popcan/examples/": 0, ".popcan/examples/x/": 0, "AGENTS.md": 0, ".popcan/examples/x/index.ts": 0,
		".agents/rules/": 1000, "apps/": 1000, "apps/com.vinted/": 1000, "shared/": 1000, "apps/com.vinted/index.ts": 1000, "AGENTS.local.md": 1000,
	} {
		if got, ok := owner[name]; !ok || got != uid {
			t.Errorf("%s belongs to %d (%v)", name, got, ok)
		}
	}
	for name := range owner {
		if name == "/" || name == "./" {
			t.Error("the archive changes the root")
		}
	}
	got, err := Unpack(bytes.NewReader(rooted(t, b)), "workspace")
	if err != nil || len(got.Refused) != 0 || len(got.Files) != len(files) {
		t.Fatal(got, err)
	}
	for _, f := range files {
		if got.Files[f.Path] != f.Text {
			t.Errorf("%s: %q", f.Path, got.Files[f.Path])
		}
	}
}

// fromTop is what Podman makes of the same folder in a container that is paused or has stopped.
func fromTop(t testing.TB, b []byte) []byte {
	t.Helper()
	items := []item{{Name: "/", Typeflag: tar.TypeDir, Mode: 0o755}}
	tr := tar.NewReader(bytes.NewReader(b))
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return archive(t, items...)
		}
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(tr)
		h.Name = "/" + h.Name
		items = append(items, item{*h, string(body)})
	}
}

func TestUnpackFromPodman(t *testing.T) {
	b, err := Pack([]File{{Path: "AGENTS.md", Text: "guide"}, {Path: "shared/deep/a.ts", Text: "a"}, {Path: "workspace/b.ts", Text: "b"}}, Folders, 1000, 1000)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unpack(bytes.NewReader(fromTop(t, b)), "workspace")
	want := map[string]string{"AGENTS.md": "guide", "shared/deep/a.ts": "a", "workspace/b.ts": "b"}
	if err != nil || !maps.Equal(got.Files, want) || len(got.Refused) != 0 {
		t.Fatal(got, err)
	}
	stopped, err := os.ReadFile("testdata/podman-stopped.tar")
	if err != nil {
		t.Fatal(err)
	}
	got, err = Unpack(bytes.NewReader(stopped), "workspace")
	if err != nil || !maps.Equal(got.Files, map[string]string{"root.txt": "r\n", "shared/a": "a\n"}) || len(got.Refused) != 2 || got.Refused["l"] == "" || got.Refused["shared/hard"] == "" {
		t.Fatal(got, err)
	}
}

func TestUnpackAttacksFromTheTop(t *testing.T) {
	top := item{Name: "/", Typeflag: tar.TypeDir}
	ok := plainFile("/shared/a.ts", "a")
	for name, items := range map[string][]item{
		"up":                    {top, plainFile("/../etc/passwd", "x")},
		"up inside":             {top, plainFile("/shared/../../x", "x")},
		"only up":               {top, plainFile("/..", "x")},
		"dot":                   {top, plainFile("/./shared/a.ts", "x")},
		"double slash":          {top, plainFile("//shared/a.ts", "x")},
		"no slash":              {top, plainFile("shared/a.ts", "x")},
		"empty name":            {top, item{Name: "", Typeflag: tar.TypeReg}},
		"twice":                 {top, ok, ok},
		"twice, once a folder":  {top, ok, {Name: "/shared/a.ts/", Typeflag: tar.TypeDir}},
		"the top twice":         {top, top},
		"both forms of a file":  {top, ok, plainFile("workspace/shared/a.ts", "b")},
		"both forms, reversed":  {{Name: "workspace/", Typeflag: tar.TypeDir}, plainFile("workspace/shared/a.ts", "b"), ok},
		"the top comes later":   {{Name: "workspace/", Typeflag: tar.TypeDir}, top, ok},
		"no top":                {ok},
		"the top is a link":     {{Name: "/", Typeflag: tar.TypeSymlink, Linkname: "/etc"}, ok},
		"the top comes after":   {ok, top},
		"the root and the top":  {top, {Name: "workspace", Typeflag: tar.TypeDir}},
		"a dot stands for root": {{Name: "./", Typeflag: tar.TypeDir}, plainFile("./shared/a.ts", "x")},
	} {
		if got, err := Unpack(bytes.NewReader(archive(t, items...)), "workspace"); !errors.Is(err, ErrArchive) || len(got.Files) != 0 {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	for name, kind := range map[string]byte{"link": tar.TypeSymlink, "hard": tar.TypeLink, "char": tar.TypeChar, "block": tar.TypeBlock, "fifo": tar.TypeFifo} {
		got, err := Unpack(bytes.NewReader(archive(t, top, ok, item{Name: "/shared/" + name, Typeflag: kind, Linkname: "/etc/passwd"})), "workspace")
		if err != nil || len(got.Files) != 1 || got.Refused["shared/"+name] == "" {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

func TestUnpackAttacks(t *testing.T) {
	ok := plainFile("workspace/shared/a.ts", "a")
	for name, items := range map[string][]item{
		"up":             {plainFile("workspace/../etc/passwd", "x")},
		"up inside":      {plainFile("workspace/shared/../../x", "x")},
		"absolute":       {plainFile("/etc/passwd", "x")},
		"another root":   {plainFile("home/node/x", "x")},
		"a root alike":   {plainFile("workspace2/x", "x")},
		"dot":            {plainFile("workspace/./shared/x", "x")},
		"double slash":   {plainFile("workspace//shared/x", "x")},
		"twice":          {ok, ok},
		"root is a file": {plainFile("workspace", "x")},
		"root is a link": {{Name: "workspace", Typeflag: tar.TypeSymlink, Linkname: "/etc"}},
	} {
		if got, err := Unpack(bytes.NewReader(archive(t, items...)), "workspace"); !errors.Is(err, ErrArchive) || len(got.Files) != 0 {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	for name, kind := range map[string]byte{"link": tar.TypeSymlink, "hard": tar.TypeLink, "char": tar.TypeChar, "block": tar.TypeBlock, "fifo": tar.TypeFifo} {
		odd := item{Name: "workspace/shared/" + name, Typeflag: kind, Linkname: "/etc/passwd"}
		got, err := Unpack(bytes.NewReader(archive(t, ok, odd)), "workspace")
		if err != nil || len(got.Files) != 1 || got.Refused["shared/"+name] == "" {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	big := plainFile("workspace/shared/big.ts", strings.Repeat("x", MaxArchiveFile+1))
	if got, err := Unpack(bytes.NewReader(archive(t, big, ok)), "workspace"); err != nil || len(got.Files) != 1 || got.Refused["shared/big.ts"] == "" {
		t.Error(len(got.Files), got.Refused, err)
	}
	many := make([]item, 0, MaxArchiveItems+1)
	for i := range MaxArchiveItems + 1 {
		many = append(many, plainFile(fmt.Sprintf("workspace/shared/%d", i), ""))
	}
	if _, err := Unpack(bytes.NewReader(archive(t, many...)), "workspace"); !errors.Is(err, ErrArchive) {
		t.Error("too many files", err)
	}
	var bomb bytes.Buffer
	tw := tar.NewWriter(&bomb)
	_ = tw.WriteHeader(&tar.Header{Name: "workspace/shared/bomb", Typeflag: tar.TypeReg, Size: MaxArchiveBytes + 1})
	if _, err := Unpack(&bomb, "workspace"); !errors.Is(err, ErrArchive) {
		t.Error("a file of many gigabytes", err)
	}
}

// A connection that breaks must not look like an agent that deleted files.
func TestUnpackCutShort(t *testing.T) {
	whole := archive(t, plainFile("workspace/AGENTS.md", "guide"), plainFile("workspace/shared/a.ts", "a"), plainFile("workspace/shared/b.ts", "b"))
	if _, err := Unpack(bytes.NewReader(whole), "workspace"); err != nil {
		t.Fatal(err)
	}
	for n := range len(whole) - 1 {
		if n%512 != 0 && n%97 != 0 {
			continue
		}
		if _, err := Unpack(bytes.NewReader(whole[:n]), "workspace"); !errors.Is(err, ErrArchive) {
			t.Fatalf("%d of %d bytes are enough: %v", n, len(whole), err)
		}
	}
}

func TestClash(t *testing.T) {
	tree := Tree{"apps/com.vinted/index.ts": {}, "shared/money.ts": {}, "shared/deep/a.ts": {}}
	for p, want := range map[string]bool{
		"apps/com.vinted/lib.ts": false, "shared/other.ts": false, "shared/money.ts": false, "shared/money2.ts": false, "workflows/x/index.ts": false,
		"shared/Money.ts": true, "apps/com.Vinted/lib.ts": true, "shared/Deep/b.ts": true, "shared/money.ts/x.ts": true, "shared/deep": true,
	} {
		if other, got := Clash(tree, p); got != want {
			t.Errorf("%s: %v %s", p, got, other)
		}
	}
}

func FuzzUnpack(f *testing.F) {
	f.Add(archive(f, plainFile("workspace/AGENTS.md", "guide"), plainFile("workspace/shared/a.ts", "a")))
	f.Add(archive(f, item{Name: "workspace/l", Typeflag: tar.TypeSymlink, Linkname: "/"}, plainFile("workspace/../x", "a")))
	top := item{Name: "/", Typeflag: tar.TypeDir}
	f.Add(archive(f, top, plainFile("/AGENTS.md", "guide"), plainFile("/shared/a.ts", "a")))
	f.Add(archive(f, top, plainFile("/shared/a.ts", "a"), plainFile("workspace/shared/a.ts", "b")))
	f.Add(archive(f, top, item{Name: "/l", Typeflag: tar.TypeSymlink, Linkname: "/"}, plainFile("/../x", "a")))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, b []byte) {
		got, err := Unpack(bytes.NewReader(b), "workspace")
		if err != nil {
			if len(got.Files) != 0 {
				t.Fatal("files of a bad archive")
			}
			return
		}
		for _, p := range slices.Concat(slices.Collect(maps.Keys(got.Files)), slices.Collect(maps.Keys(got.Refused))) {
			if p == "" || path.Clean(p) != p || path.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../") {
				t.Fatalf("%q leaves the workspace", p)
			}
		}
		names := map[string]bool{}
		fromTop := false
		for tr := tar.NewReader(bytes.NewReader(b)); ; {
			h, err := tr.Next()
			if err != nil {
				break
			}
			fromTop = fromTop || len(names) == 0 && strings.HasPrefix(h.Name, "/")
			if strings.HasPrefix(h.Name, "/") != fromTop {
				t.Fatalf("%q is taken beside the other form", h.Name)
			}
			clean := path.Join("/", h.Name)
			if names[clean] {
				t.Fatalf("%q is taken twice", h.Name)
			}
			names[clean] = true
		}
		for p, text := range got.Files {
			if len(text) > MaxArchiveFile || got.Refused[p] != "" {
				t.Fatalf("%q", p)
			}
		}
	})
}
