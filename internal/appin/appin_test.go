package appin_test

import (
	"context"
	"net"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/appin"
	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/msgscan"
)

func closed(c net.Conn) bool {
	_, err := c.Write([]byte("a"))
	return err != nil
}

func TestALineSaysWhoseAConnectionIs(t *testing.T) {
	t.Parallel()
	l := appin.NewLine("mail")
	defer func() { _ = l.Close() }()
	ours, theirs := net.Pipe()
	go l.Take(t.Context(), "shelf", "mail", theirs)
	c, err := l.Accept()
	if err != nil || appin.App(c) != "shelf" {
		t.Fatal(err, appin.App(c))
	}
	if appin.App(ours) != "" {
		t.Error("a connection from elsewhere has an app")
	}
	for name, as := range map[string][2]string{"another way": {"shelf", "messages"}, "nobody": {"", "mail"}} {
		ours, theirs := net.Pipe()
		l.Take(t.Context(), as[0], as[1], theirs)
		if !closed(ours) {
			t.Error(name)
		}
	}
}

func TestOneAppCannotTakeTheWholeLine(t *testing.T) {
	t.Parallel()
	l := appin.NewLine("mail")
	defer func() { _ = l.Close() }()
	enter := func(app string) (net.Conn, net.Conn) {
		ours, theirs := net.Pipe()
		go l.Take(t.Context(), app, "mail", theirs)
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		return ours, c
	}
	_, first := enter("shelf")
	for range appin.MostConns - 1 {
		enter("shelf")
	}
	ours, theirs := net.Pipe()
	l.Take(t.Context(), "shelf", "mail", theirs)
	if !closed(ours) {
		t.Fatal("one more than the most")
	}
	enter("films")
	_ = first.Close()
	_ = first.Close()
	enter("shelf")
	ours, theirs = net.Pipe()
	l.Take(t.Context(), "shelf", "mail", theirs)
	if !closed(ours) {
		t.Fatal("a connection closed twice gave two places")
	}
}

func TestALineThatCloses(t *testing.T) {
	t.Parallel()
	l := appin.NewLine("mail")
	ours, theirs := net.Pipe()
	go l.Take(t.Context(), "shelf", "mail", theirs)
	if _, err := l.Accept(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	late, theirs := net.Pipe()
	l.Take(t.Context(), "shelf", "mail", theirs)
	if _, err := l.Accept(); err == nil || !closed(ours) || !closed(late) {
		t.Error("something stayed open", err)
	}

	l = appin.NewLine("mail")
	defer func() { _ = l.Close() }()
	ctx, stop := context.WithCancel(t.Context())
	stop()
	ours, theirs = net.Pipe()
	l.Take(ctx, "shelf", "mail", theirs)
	if !closed(ours) {
		t.Error("nobody takes it and it waits")
	}
}

func TestWords(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"a\x00b\x1b[31mc\r\nd": "ab[31mc\nd",
		"New media\n\u200c\u200b\u200d\ufeff \u200c\u200b\u200d\ufeff \n\n\n\nHey": "New media\n\nHey",
		"\n\n a  \n\n\n\n b ": "a\n\n b",
		"\u202eevil\u2066":    "evil",
		"👩‍🍳 dinner":          "👩‍🍳 dinner",
		"\xff":                "\ufffd",
	} {
		if got := appin.Text(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := appin.Title(" a\nb\tc\u200b "); got != "a b c" {
		t.Errorf("%q", got)
	}
	if got := appin.Title(strings.Repeat("ж", appposts.MaxTitle)); len(got) != appposts.MaxTitle || !utf8.ValidString(got) {
		t.Error(len(got))
	}
}

func TestLinksKeepTheirOrder(t *testing.T) {
	t.Parallel()
	got := appin.Links([]msgscan.Anchor{{URL: "https://app.example.com/reset", Text: "New\npassword"}, {URL: "javascript:alert(1)"}, {URL: "https://ben@app.example.com/"}, {}},
		"See (https://www.example.org/title), https://app.example.com/reset and [this](https://a.example.com/?b=1). http:// ftp://a.example.com")
	want := []msgscan.Anchor{{URL: "https://app.example.com/reset", Text: "New password"}, {URL: "https://www.example.org/title"}, {URL: "https://a.example.com/?b=1"}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%+v, want %+v", got[i], want[i])
		}
	}
	many := strings.Builder{}
	for i := range 3 * appposts.MaxLinks {
		many.WriteString(" https://example.com/" + strings.Repeat("a", i))
	}
	if got := appin.Links(nil, many.String()); len(got) != appposts.MaxLinks {
		t.Error(len(got))
	}
}

func FuzzWords(f *testing.F) {
	f.Add("a\u200b\x00 https://example.com/a\n\n\n b", "https://example.com/\xff")
	f.Fuzz(func(t *testing.T, text, link string) {
		p := appposts.Post{App: "shelf", Kind: appposts.Message, Title: appin.Title(text), Text: appin.Text(text)}
		p.Links = appin.Links([]msgscan.Anchor{{URL: link, Text: text}}, text)
		if p.Title+p.Text != "" && p.Check() != nil {
			t.Fatalf("%+v", p)
		}
		if appin.Title(p.Title) != p.Title || appin.Text(p.Text) != p.Text {
			t.Fatalf("not clean yet: %q, %q", p.Title, p.Text)
		}
	})
}
