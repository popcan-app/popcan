package folders

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// peek looks at the folder while the file is written.
type peek struct {
	from io.Reader
	look func()
}

func (p *peek) Read(b []byte) (int, error) {
	n, err := p.from.Read(b)
	if err == nil {
		p.look()
	}
	return n, err
}

func TestAnAppNeverSeesHalfAFile(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	in := filepath.Join(tr.apps, "docs/inbox")
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	seen := func() (visible, hidden []string) {
		all, err := os.ReadDir(in)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range all {
			if strings.HasPrefix(e.Name(), ".") {
				hidden = append(hidden, e.Name())
			} else {
				visible = append(visible, e.Name())
			}
		}
		return visible, hidden
	}
	looked := false
	h := Handed{Folder: "docs/inbox", Name: "Bill.pdf"}
	name, err := tr.hand(h, &peek{strings.NewReader("whole"), func() {
		looked = true
		if v, h := seen(); len(v) != 0 || len(h) != 1 {
			t.Errorf("while it is written: %v %v", v, h)
		}
	}})
	if err != nil || name != "Bill.pdf" || !looked {
		t.Fatal(name, err, looked)
	}
	if name, err = tr.hand(h, strings.NewReader("second")); err != nil || name != "Bill (1).pdf" {
		t.Fatal(name, err)
	}
	if b, _ := os.ReadFile(filepath.Join(in, "Bill.pdf")); string(b) != "whole" {
		t.Errorf("%q", b)
	}
	if _, err := tr.hand(h, io.MultiReader(strings.NewReader("ha"), &chunks{in: strings.NewReader("")})); err == nil {
		t.Error("a file that broke off went in")
	}
	old := filepath.Join(in, HandedPrefix+"old.part")
	if err := errors.Join(os.WriteFile(old, nil, 0o600), os.Chtimes(old, time.Time{}, time.Now().Add(-2*handLeft))); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.hand(h, strings.NewReader("third")); err != nil {
		t.Fatal(err)
	}
	if v, h := seen(); len(v) != 3 || len(h) != 0 {
		t.Errorf("%v %v", v, h)
	}

	if gone, err := tr.handed(Handed{Folder: "docs/inbox", Name: "Bill.pdf"}); gone || err != nil {
		t.Error(gone, err)
	}
	time.AfterFunc(50*time.Millisecond, func() { _ = os.Remove(filepath.Join(in, "Bill.pdf")) })
	if gone, err := tr.handed(Handed{Folder: "docs/inbox", Name: "Bill.pdf", Wait: 10 * time.Second}); !gone || err != nil {
		t.Error(gone, err)
	}
}

func TestAFileGoesNowhereElse(t *testing.T) {
	t.Parallel()
	tr := ground(t)
	if err := errors.Join(os.MkdirAll(filepath.Join(tr.apps, "wiki/data"), 0o755), os.MkdirAll(filepath.Join(tr.apps, "docs"), 0o755),
		os.Symlink(filepath.Join(tr.apps, "wiki/data"), filepath.Join(tr.apps, "docs/inbox"))); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		h    Handed
		want error
	}{
		{Handed{Folder: "docs/inbox", Name: "a"}, ErrLink},
		{Handed{Folder: "docs/none", Name: "a"}, ErrNone},
		{Handed{Folder: "docs/../wiki", Name: "a"}, ErrJob},
		{Handed{Folder: ".", Name: "a"}, ErrJob},
		{Handed{Folder: "wiki/data", Name: "../a"}, ErrJob},
		{Handed{Folder: "wiki/data", Name: ".a"}, ErrJob},
	} {
		if _, err := tr.hand(x.h, strings.NewReader("x")); !errors.Is(err, x.want) {
			t.Errorf("%+v: %v", x.h, err)
		}
	}
	if l, _ := os.ReadDir(filepath.Join(tr.apps, "wiki/data")); len(l) != 0 {
		t.Error("the other app got it")
	}
}
