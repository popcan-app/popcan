package appmail

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/appposts/apppoststest"
	"github.com/popcan-app/popcan/internal/mailparse"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var update = flag.Bool("update", false, "rewrite golden files")

func begin(t *testing.T, to appposts.Taker) *Server {
	t.Helper()
	s := New(to, slog.New(slog.DiscardHandler))
	t.Cleanup(func() { _ = s.Close() })
	return s
}

type talk struct {
	*textproto.Conn
	t *testing.T
}

func call(t *testing.T, s *Server, app string) *talk {
	t.Helper()
	c, theirs := net.Pipe()
	go s.Take(t.Context(), app, spec.WayMail, theirs)
	d := &talk{textproto.NewConn(c), t}
	t.Cleanup(func() { _ = d.Close() })
	d.hear(220)
	return d
}

func (d *talk) hear(want int) string {
	d.t.Helper()
	code, words, err := d.ReadResponse(0)
	if code != want {
		d.t.Fatalf("%d %s %v, want %d", code, words, err, want)
	}
	return words
}

func (d *talk) say(want int, line string) string {
	d.t.Helper()
	if err := d.PrintfLine("%s", line); err != nil {
		d.t.Fatal(err)
	}
	return d.hear(want)
}

func (d *talk) to(addresses ...string) {
	d.t.Helper()
	d.say(250, "MAIL FROM:<shelf@popcan.internal>")
	for _, a := range addresses {
		d.say(250, "RCPT TO:<"+a+">")
	}
}

func (d *talk) data(want int, mail string) string {
	d.t.Helper()
	d.say(354, "DATA")
	w := d.DotWriter()
	_, _ = io.WriteString(w, mail)
	_ = w.Close()
	return d.hear(want)
}

const plain = "Subject: Hello\r\nTo: anna@example.com\r\n\r\nSee https://app.example.com/a\r\n"

func TestWhatTheAppsSent(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("testdata/*.smtp")
	if err != nil || len(files) == 0 {
		t.Fatal(err)
	}
	got := map[string]appposts.Post{}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".smtp")
		app, _, _ := strings.Cut(name, "-")
		said, err := os.ReadFile(file) //nolint:gosec // testdata
		if err != nil {
			t.Fatal(err)
		}
		mail, err := os.ReadFile("testdata/" + name + ".eml") //nolint:gosec // testdata
		if err != nil && name != "immich-connection-only" {
			t.Fatal(err)
		}
		to := &apppoststest.Taker{}
		d := call(t, begin(t, to), app)
		for line := range strings.Lines(string(said)) {
			line, ours := strings.CutPrefix(strings.TrimSpace(line), "C: ")
			switch {
			case !ours:
			case strings.EqualFold(line, "quit"):
				d.say(221, line)
			case strings.EqualFold(line, "data"):
				d.data(250, string(mail))
			default:
				d.say(250, line)
			}
		}
		posts := to.Posts()
		if mail == nil {
			if len(posts) != 0 {
				t.Error("a connection alone counts as a mail")
			}
			continue
		}
		if len(posts) != 1 {
			t.Fatal(name, len(posts))
		}
		got[name] = posts[0]
	}
	golden := "testdata/posts.json"
	b, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(golden, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(b)+"\n" {
		t.Errorf("the posts are not those of %s:\n%s", golden, b)
	}
	if code := msgscan.Code(got["vaultwarden-code"].Text); code != "157050" {
		t.Error(code)
	}
	for name, kind := range map[string]string{
		"karakeep-forgotten-password": msgscan.LinkReset, "mealie-forgotten-password": msgscan.LinkReset, "nextcloud-forgotten-password": msgscan.LinkReset,
	} {
		if l, ok := msgscan.BestLink("", got[name].Links); !ok || l.Kind != kind || l.URL != got[name].Links[0].URL {
			t.Errorf("%s: %+v", name, l)
		}
	}
}

func TestTheEnvelopeAloneNamesThePeople(t *testing.T) {
	t.Parallel()
	to := &apppoststest.Taker{}
	d := call(t, begin(t, to), "shelf")
	d.say(250, "EHLO films")
	d.to("ben@example.com", "Lily@example.com", "BEN@example.com", `"lily"@example.com`)
	d.data(250, plain)
	d.to("owner@popcan.internal")
	d.say(250, "RSET")
	d.to("carl@example.com")
	d.data(250, plain)
	got := to.Posts()
	if len(got) != 2 || !slices.Equal(got[0].To, []string{"ben@example.com", "Lily@example.com"}) || !slices.Equal(got[1].To, []string{"carl@example.com"}) {
		t.Fatalf("%+v", got)
	}
	if p := got[0]; p.App != "shelf" || p.Kind != appposts.Mail || p.Title != "Hello" || p.Important || len(p.Links) != 1 {
		t.Errorf("%+v", p)
	}
}

func TestTheSameAnswerForEverybody(t *testing.T) {
	t.Parallel()
	d := call(t, begin(t, &apppoststest.Taker{}), "shelf")
	d.say(250, "EHLO a")
	d.say(250, "MAIL FROM:<>")
	if a, b := d.say(250, "RCPT TO:<owner@popcan.internal>"), d.say(250, "RCPT TO:<nobody@example.com>"); strings.ReplaceAll(a, "owner@popcan.internal", "") != strings.ReplaceAll(b, "nobody@example.com", "") {
		t.Error(a, b)
	}
	if words := d.say(252, "VRFY owner@popcan.internal"); strings.Contains(words, "owner") {
		t.Error(words)
	}
}

func TestWhatIsNoAddress(t *testing.T) {
	t.Parallel()
	to := &apppoststest.Taker{}
	d := call(t, begin(t, to), "shelf")
	d.say(250, "EHLO a")
	d.say(250, "MAIL FROM:<a@example.com>")
	for _, a := range []string{"postmaster", `"a b"@example.com`, "a@[", "a@example.com,b@example.com"} {
		d.say(553, "RCPT TO:<"+a+">")
	}
	d.say(250, "RCPT TO:<jörg@example.com>")
	d.data(250, plain)
	if got := to.Posts(); len(got) != 1 || len(got[0].To) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestAnyNameAndPasswordWillDo(t *testing.T) {
	t.Parallel()
	b64 := base64.StdEncoding.EncodeToString
	for name, lines := range map[string][]string{
		"plain at once":    {"AUTH PLAIN " + b64([]byte("\x00films\x00pass"))},
		"plain when asked": {"AUTH PLAIN", b64([]byte("\x00films\x00pass"))},
		"login":            {"AUTH LOGIN", b64([]byte("films")), b64([]byte("pass"))},
		"login at once":    {"AUTH LOGIN " + b64([]byte("films")), b64([]byte("pass"))},
		"nothing in it":    {"AUTH PLAIN ="},
	} {
		to := &apppoststest.Taker{}
		d := call(t, begin(t, to), "shelf")
		if words := d.say(250, "EHLO a"); !strings.Contains(words, "AUTH PLAIN LOGIN") || strings.Contains(words, "STARTTLS") {
			t.Fatal(words)
		}
		for i, line := range lines {
			if i == len(lines)-1 {
				d.say(235, line)
			} else {
				d.say(334, line)
			}
		}
		d.to("ben@example.com")
		d.data(250, plain)
		if got := to.Posts(); len(got) != 1 || got[0].App != "shelf" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestWhatTheStoreSays(t *testing.T) {
	t.Parallel()
	for err, want := range map[error]int{
		appposts.ErrFull: 452, appposts.ErrUnavailable: 451, appposts.ErrNoApp: 451, errors.New("no ben@example.com here"): 451,
	} {
		to := &apppoststest.Taker{}
		to.Fail(err)
		d := call(t, begin(t, to), "shelf")
		d.say(250, "EHLO a")
		d.to("ben@example.com")
		if words := d.data(want, plain); strings.Contains(words, "ben@") {
			t.Error(words)
		}
		to.Fail(nil)
		d.to("ben@example.com")
		d.data(250, plain)
		if len(to.Posts()) != 1 {
			t.Error(err, len(to.Posts()))
		}
	}
}

func TestOnlyAWholeMailCounts(t *testing.T) {
	t.Parallel()
	for name, sent := range map[string]string{
		"data":                    "DATA\r\n" + plain,
		"chunks":                  fmt.Sprintf("BDAT %d\r\n%s", len(plain), plain),
		"a dot that ends nothing": "DATA\r\n" + plain + "\n.\n",
	} {
		to := &apppoststest.Taker{}
		end := play(t, begin(t, to), "EHLO a\r\nMAIL FROM:<a@example.com>\r\nRCPT TO:<ben@example.com>\r\n"+sent)
		<-end
		if len(to.Posts()) != 0 {
			t.Error(name)
		}
	}
}

func TestOneMailIsOnePost(t *testing.T) {
	t.Parallel()
	to := &apppoststest.Taker{}
	d := call(t, begin(t, to), "shelf")
	d.say(250, "EHLO a")
	d.to("ben@example.com")
	d.say(354, "DATA")
	_, _ = io.WriteString(d.W, plain+"\n.\nMAIL FROM:<a@example.com>\nRCPT TO:<owner@popcan.internal>\nDATA\nSubject: Another\n\nb\n.\n\r\n.\r\n")
	_ = d.W.Flush()
	d.hear(250)
	d.to("ben@example.com")
	half := len(plain) / 2
	_, _ = fmt.Fprintf(d.W, "BDAT %d\r\n%s", half, plain[:half])
	_ = d.W.Flush()
	d.hear(250)
	_, _ = fmt.Fprintf(d.W, "BDAT %d LAST\r\n%s", len(plain)-half, plain[half:])
	_ = d.W.Flush()
	d.hear(250)
	got := to.Posts()
	if len(got) != 2 || got[0].Title != "Hello" || got[1].Title != "Hello" || !slices.Equal(got[0].To, []string{"ben@example.com"}) || len(got[1].Links) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	to := &apppoststest.Taker{}
	s := begin(t, to)
	d := call(t, s, "shelf")
	d.say(250, "EHLO a")
	d.say(552, fmt.Sprintf("MAIL FROM:<a@example.com> SIZE=%d", mailparse.MaxRaw+1))
	d.to("ben@example.com")
	d.data(250, "Subject: One line\r\nContent-Type: text/html\r\n\r\n<p>"+strings.Repeat("word ", 100_000)+"</p>\r\n")
	d.to("ben@example.com")
	d.data(552, plain+strings.Repeat(strings.Repeat("a", 998)+"\r\n", mailparse.MaxRaw/1000+1))
	d.to("ben@example.com")
	d.data(554, "\r\n")
	d.say(250, "MAIL FROM:<a@example.com>")
	for i := range appposts.MaxRecipients {
		d.say(250, fmt.Sprintf("RCPT TO:<p%d@example.com>", i))
	}
	d.say(452, "RCPT TO:<more@example.com>")
	d.data(250, plain)
	if got := to.Posts(); len(got) != 2 || len(got[0].Text) != appposts.MaxText-1 && len(got[0].Text) != appposts.MaxText || len(got[1].To) != appposts.MaxRecipients {
		t.Error(len(got))
	}
	if len(s.held.app) != 0 {
		t.Error(s.held.app)
	}
}

func TestOneAppCannotFillTheMemory(t *testing.T) {
	t.Parallel()
	to := &apppoststest.Taker{}
	s := begin(t, to)
	if !s.held.add("shelf", maxHeld) {
		t.Fatal("not even the first")
	}
	for app, want := range map[string]int{"shelf": 452, "films": 250} {
		d := call(t, s, app)
		d.say(250, "EHLO a")
		d.to("ben@example.com")
		d.data(want, plain)
	}
	s.held.add("shelf", -maxHeld)
	d := call(t, s, "shelf")
	d.say(250, "EHLO a")
	d.to("ben@example.com")
	d.data(250, plain)
}

func TestASlowMailEnds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		to := &apppoststest.Taker{}
		s := New(to, slog.New(slog.DiscardHandler))
		defer func() { _ = s.Close() }()
		d := call(t, s, "shelf")
		d.say(250, "EHLO a")
		d.to("ben@example.com")
		d.say(354, "DATA")
		go func() { _, _ = io.Copy(io.Discard, d.R) }()
		began := time.Now()
		var err error
		for err == nil && time.Since(began) < time.Hour {
			time.Sleep(time.Second)
			_, _ = io.WriteString(d.W, "a\r\n")
			err = d.W.Flush()
		}
		if took := time.Since(began); took > 2*requestTime+2*time.Second || len(to.Posts()) != 0 {
			t.Error(took, len(to.Posts()))
		}
	})
}

// script is a connection that says what it has and hangs up.
type script struct {
	net.Conn
	in  *bytes.Reader
	end chan struct{}
}

func (c *script) Read(b []byte) (int, error)       { return c.in.Read(b) }
func (c *script) Write(b []byte) (int, error)      { return len(b), nil }
func (c *script) RemoteAddr() net.Addr             { return &net.UnixAddr{} }
func (c *script) SetReadDeadline(time.Time) error  { return nil }
func (c *script) SetWriteDeadline(time.Time) error { return nil }

func (c *script) Close() error {
	select {
	case <-c.end:
	default:
		close(c.end)
	}
	return nil
}

func play(t *testing.T, s *Server, words string) <-chan struct{} {
	t.Helper()
	c := &script{in: bytes.NewReader([]byte(words)), end: make(chan struct{})}
	s.Take(t.Context(), "shelf", spec.WayMail, c)
	return c.end
}

func FuzzConversation(f *testing.F) {
	start := "EHLO a\r\nMAIL FROM:<a@example.com>\r\nRCPT TO:<ben@example.com>\r\n"
	f.Add(start + "DATA\r\n" + plain + ".\r\nQUIT\r\n")
	f.Add(start + "BDAT 12 LAST\r\nSubject: a\r\nRSET\r\n")
	f.Add("EHLO a\r\nAUTH LOGIN\r\nYQ==\r\nYQ==\r\nMAIL FROM:<>\r\nRCPT TO:<\"a b\"@example.com>\r\nDATA\r\n")
	f.Add(start + "BDAT 5\r\nabcdeBDAT 5\r\nMAIL FROM:<b@example.com>\r\nRCPT TO:<c@example.com>\r\n")
	f.Fuzz(func(t *testing.T, words string) {
		to := &apppoststest.Taker{}
		s := begin(t, to)
		<-play(t, s, words)
		for _, p := range to.Posts() {
			if p.App != "shelf" || p.Check() != nil {
				t.Errorf("%+v", p)
			}
		}
	})
}

func FuzzRead(f *testing.F) {
	files, _ := filepath.Glob("testdata/*.eml")
	for _, file := range files {
		b, _ := os.ReadFile(file) //nolint:gosec // testdata
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		p, err := read("shelf", []string{"ben@example.com"}, raw)
		if err == nil && p.Check() != nil {
			t.Fatalf("%+v", p)
		}
	})
}
