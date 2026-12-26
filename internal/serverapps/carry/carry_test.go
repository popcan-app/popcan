package carry

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "join" {
		if err := Join(os.Args[2:], os.Stdin, os.Stdout); err != nil {
			_, _ = os.Stderr.WriteString(err.Error() + "\n")
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestAnAskIsOneOfAFewWords(t *testing.T) {
	t.Parallel()
	turn := strings.Repeat("A", 26)
	for line, want := range map[string]bool{
		`{"do":"size"}`:                                                        true,
		`{"do":"size","turn":"` + turn + `"}`:                                  false,
		`{"do":"told","turn":"` + turn + `","part":1,"of":2}`:                  true,
		`{"do":"round","turn":"` + turn + `","part":7,"of":8,"kind":"part"}`:   true,
		`{"do":"round","turn":"` + turn + `","part":8,"of":8,"kind":"part"}`:   false,
		`{"do":"round","turn":"` + turn + `","of":65,"kind":"part"}`:           false,
		`{"do":"round","turn":"` + turn + `","of":1,"kind":"--daemon"}`:        false,
		`{"do":"round","turn":"short","of":1,"kind":"whole"}`:                  false,
		`{"do":"round","turn":"` + turn + `","of":1,"kind":"whole","dir":"/"}`: false,
		`{"do":"round","turn":"` + turn + `","of":1,"kind":"over"}`:            true,
		`{"do":"sh"}`: false,
	} {
		var a ask
		if got := readLine(strings.NewReader(line+"\n"), &a) == nil && a.ok(); got != want {
			t.Errorf("%s: %v", line, got)
		}
	}
	if err := readLine(io.LimitReader(endless{}, 1<<20), &ask{}); !errors.Is(err, ErrMessage) {
		t.Error(err)
	}
}

type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

func TestRsyncMayAskOnlyForWhatTheOtherSideDoes(t *testing.T) {
	t.Parallel()
	for _, k := range []kind{part, fresh, whole, over} {
		asked := slices.DeleteFunc(takes(k, "/carry/data"), func(s string) bool { return slices.Contains(attributes, s) })
		if !asExpected(k, asked) {
			t.Error(k, asked)
		}
		if asExpected(k, append(slices.Clone(asked[:len(asked)-1]), "--remove-source-files", "/carry/data/")) {
			t.Error(k, "took another option")
		}
	}
	if asExpected(whole, takes(part, "/x")) || asExpected(check, takes(whole, "/x")) || asExpected(whole, nil) {
		t.Error("one kind passed for another")
	}
}

func TestTheOrderOfNamesIsThatOfFolders(t *testing.T) {
	t.Parallel()
	want := []string{".", "\x01", "a", "a/b", "a/b/c", "a\x01", "a b", "a-b", "a.b", "b", "\xff"}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortFunc(got, func(a, b string) int { return order([]byte(a), []byte(b)) })
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestAListThatEndsEarlyIsNoList(t *testing.T) {
	t.Parallel()
	one, two := `{"n":"YQ==","m":1}`, `{"n":"Yg==","m":1}`
	for text, want := range map[string]error{
		one + "\n\n" + two + "\n.\n":   nil,
		one + "\n":                     errCut,
		one + "\n" + two:               errCut,
		two + "\n" + one + "\n.\n":     ErrMessage,
		one + "\n" + one + "\n.\n":     ErrMessage,
		"{}\n.\n":                      ErrMessage,
		strings.Repeat("a", 2*maxLine): ErrMessage,
	} {
		r := newReader(strings.NewReader(text))
		var err error
		for e := (&entry{}); e != nil && err == nil; {
			e, err = r.next()
		}
		if !errors.Is(err, want) {
			t.Errorf("%.40q: %v", text, err)
		}
	}
}

func TestASignOfLifeStaysBetweenTheLines(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	w := &lines{w: bufio.NewWriterSize(&out, 64)}
	const names = 200
	for i := range names {
		if err := errors.Join(writeLine(w, entry{Name: fmt.Appendf(nil, "%04d", i)}), w.empty()); err != nil {
			t.Fatal(err)
		}
	}
	over := make(chan struct{})
	go func() {
		defer close(over)
		for range names {
			_ = w.empty()
		}
	}()
	for i := range names {
		if err := writeLine(w, entry{Name: fmt.Appendf(nil, "a%04d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	<-over
	_, _ = w.Write([]byte(listEnd + "\n"))
	_ = w.flush()
	r, n := newReader(&out), 0
	for {
		e, err := r.next()
		if err != nil {
			t.Fatal(n, err)
		}
		if e == nil {
			break
		}
		n++
	}
	if n != 2*names {
		t.Fatal(n)
	}
}

func FuzzList(f *testing.F) {
	f.Add([]byte(`{"n":"YQ==","m":1}` + "\n\n.\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		r := newReader(bytes.NewReader(b))
		var last []byte
		for {
			e, err := r.next()
			if e == nil || err != nil {
				return
			}
			if last != nil && order(last, e.Name) >= 0 {
				t.Fatal("out of order")
			}
			last = e.Name
		}
	})
}

func TestWhatDoesNotFitIsSaid(t *testing.T) {
	t.Parallel()
	const gib = 1 << 30
	for name, c := range map[string]struct {
		from, to Size
		want     error
	}{
		"fits":               {Size{Disk: 10 * gib}, Size{Free: 11 * gib}, nil},
		"no room to spare":   {Size{Disk: 10 * gib}, Size{Free: 10 * gib}, ErrRoom},
		"most is there":      {Size{Disk: 10 * gib}, Size{Disk: 9 * gib, Free: 2 * gib}, nil},
		"too many files":     {Size{Files: 11}, Size{Free: gib, Inodes: 10}, ErrRoom},
		"nobody counts them": {Size{Files: 11}, Size{Free: gib}, nil},
	} {
		if err := Fits(c.from, c.to); !errors.Is(err, c.want) {
			t.Error(name, err)
		}
	}
}

func TestTheEndOfRsync(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		k    kind
		code int
		said string
		want error
	}{
		{part, 0, "", nil},
		{part, 24, "", nil},
		{part, 23, "", nil},
		{whole, 23, "", ErrPartial},
		{whole, 24, "", ErrPartial},
		{part, 11, "write failed: No space left on device (28)", ErrRoom},
		{part, 23, "mkdir failed: No space left on device (28)", ErrRoom},
		{whole, 12, "", errCut},
		{whole, 30, "", errCut},
		{whole, -1, "", errCut},
		{part, 11, "[sender] write error: Broken pipe (32)", errCut},
		{part, 11, "read errors mapping: Input/output error (5)", ErrBroken},
		{part, 23, "write failed on \"/x\": Input/output error (5)", ErrBroken},
		{part, 23, "mkstemp failed: Read-only file system (30)", ErrBroken},
		{whole, 12, otherOptions, ErrFailed},
		{whole, 2, "", ErrFailed},
	} {
		if err := meaning(c.k, c.code, []byte(c.said)); !errors.Is(err, c.want) {
			t.Error(c, err)
		}
	}
}

func tcp(t *testing.T) (net.Listener, Dial) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp4", l.Addr().String())
	}
}

func TestOnlyAMachineOfTheJobLendsConnections(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	here := netip.MustParseAddr("127.0.0.1")
	h := &Hub{}
	l, main := tcp(t)
	go func() { _ = h.Serve(ctx, l) }()

	echo, socket := tcp(t)
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()

	if h.Expects(here) {
		t.Fatal("a machine without a job is expected")
	}
	stranger, _ := main(ctx)
	if _, err := stranger.Read(make([]byte, 1)); err == nil {
		t.Fatal("a machine without a job got an answer")
	}

	_, endOther := h.Open("other", netip.MustParseAddr("127.0.0.9"))
	defer endOther()
	dial, end := h.Open("one", here)
	if err := Lend(ctx, "other", main, socket); !errors.Is(err, ErrEnded) {
		t.Fatal("a machine lent connections to the job of another", err)
	}

	over := make(chan error, 1)
	go func() { over <- Lend(ctx, "one", main, socket) }()
	for i := range 3 * ready {
		c, err := dial(ctx)
		if err != nil {
			t.Fatal(i, err)
		}
		_, _ = io.WriteString(c, "hello")
		halfClose(c)
		if b, err := io.ReadAll(c); err != nil || string(b) != "hello" {
			t.Fatal(i, string(b), err)
		}
		_ = c.Close()
	}
	end()
	if err := <-over; !errors.Is(err, ErrEnded) {
		t.Fatal(err)
	}
	if _, err := dial(ctx); !errors.Is(err, ErrEnded) {
		t.Fatal(err)
	}
}
