package contentline

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

var lim = Limits{Bytes: 1 << 16, Lines: 100, LineBytes: 1000}

func TestParse(t *testing.T) {
	in := "\xef\xbb\xbfBEGIN:VCARD\r\nitem1.TEL;TYPE=cell,voice;PREF=1:+1 555 0100\r\nNOTE:line one\r\n  folded\r\nX-Q;LABEL=\"a;b:c\":v:w\r\nbad line\r\nEMAIL;HOME:a@example.com\nEND:VCARD"
	ls, err := Parse([]byte(in), lim)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ group, name, value string }{
		{"", "BEGIN", "VCARD"}, {"ITEM1", "TEL", "+1 555 0100"}, {"", "NOTE", "line one folded"}, {"", "X-Q", "v:w"}, {"", "EMAIL", "a@example.com"}, {"", "END", "VCARD"},
	}
	if len(ls) != len(want) {
		t.Fatalf("%d lines: %+v", len(ls), ls)
	}
	for i, w := range want {
		if ls[i].Group != w.group || ls[i].Name != w.name || ls[i].Value != w.value {
			t.Errorf("line %d: %+v", i, ls[i])
		}
	}
	if !has(ls[1], "cell") || !has(ls[1], "VOICE") || ls[1].Param("PREF") != "1" {
		t.Fatalf("params %+v", ls[1].Params)
	}
	if ls[3].Param("LABEL") != "a;b:c" || !has(ls[4], "home") {
		t.Fatalf("quoted %+v / %+v", ls[3].Params, ls[4].Params)
	}
}

func TestLimits(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"bytes", strings.Repeat("A:b\n", 20000)},
		{"lines", strings.Repeat("A:b\n", 101)},
		{"line", "A:" + strings.Repeat("x", 2000)},
		{"folded line", "A:" + strings.Repeat("\n "+strings.Repeat("x", 100), 20)},
	}
	for _, tt := range tests {
		if _, err := Parse([]byte(tt.in), lim); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

func TestEscapes(t *testing.T) {
	if got := Unescape(`a\, b\; c\nd\\e\`); got != "a, b; c\nd\\e\\" {
		t.Fatalf("%q", got)
	}
	if got := Split(`Doe;Jane\;Q;;`, ';'); strings.Join(got, "|") != `Doe|Jane\;Q||` {
		t.Fatalf("%q", got)
	}
	v := "x, y; z\nw\\"
	if Unescape(Escape(v)) != v {
		t.Fatal("round trip")
	}
	long := "NOTE:" + strings.Repeat("é", 80)
	f := Fold(long)
	for l := range strings.SplitSeq(strings.TrimSuffix(f, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Fatalf("line %d bytes", len(l))
		}
	}
	ls, _ := Parse([]byte(f), lim)
	if len(ls) != 1 || "NOTE:"+ls[0].Value != long {
		t.Fatal("fold round trip")
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte("BEGIN:VCARD\r\nFN;CHARSET=\"x\":Jane\r\n Doe\r\nEND:VCARD\r\n"))
	f.Add([]byte(";;;:\n \t\n:"))
	f.Fuzz(func(t *testing.T, b []byte) {
		ls, err := Parse(b, lim)
		if err != nil {
			return
		}
		for _, l := range ls {
			if l.Name == "" || len(l.Params) > 32 {
				t.Fatalf("bad line %+v", l)
			}
			_ = Unescape(l.Value)
			_ = Split(l.Value, ';')
		}
	})
}

func has(l Line, kind string) bool {
	return slices.ContainsFunc(l.Params["TYPE"], func(v string) bool { return strings.EqualFold(v, kind) })
}
