package gitssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"

	"github.com/popcan-app/popcan/internal/gitssh/gitpack"
)

var (
	head  = plumbing.NewHash(strings.Repeat("a", 40))
	other = plumbing.NewHash(strings.Repeat("b", 40))
)

type repo struct {
	sent  []plumbing.Hash
	takes int
	err   error
	lines []string
}

func (r *repo) Head(context.Context) (plumbing.Hash, error) { return head, nil }
func (r *repo) Has(h plumbing.Hash) bool                    { return h == head }
func (r *repo) Object(plumbing.Hash) (gitpack.Object, error) {
	return gitpack.Object{}, errors.New("none")
}

func (r *repo) Send(_ context.Context, w io.Writer, _ plumbing.Hash, haves []plumbing.Hash) error {
	r.sent = haves
	_, err := io.WriteString(w, "PACKDATA")
	return err
}

func (r *repo) Take(_ context.Context, _ string, _, _ plumbing.Hash, _ *gitpack.Pack, say func(string)) error {
	r.takes++
	for _, l := range r.lines {
		say(l)
	}
	return r.err
}

type refusal struct{ lines []string }

func (refusal) Error() string                 { return "refused" }
func (r refusal) Refusal() (string, []string) { return "not\ngood", r.lines }

type pipe struct {
	io.Reader
	bytes.Buffer
}

func (p *pipe) Read(b []byte) (int, error) { return p.Reader.Read(b) }

func pkt(lines ...string) string {
	var b bytes.Buffer
	e := pktline.NewEncoder(&b)
	for _, l := range lines {
		if l == "" {
			_ = e.Flush()
			continue
		}
		_ = e.EncodeString(l)
	}
	return b.String()
}

func TestParseCommand(t *testing.T) {
	t.Parallel()
	for s, push := range map[string]bool{
		"git-upload-pack '/workspace.git'": false, "git-receive-pack '/workspace.git'": true, "git upload-pack 'workspace.git'": false, "git-receive-pack /workspace.git": true,
	} {
		if got, err := parseCommand(s); err != nil || got != push {
			t.Errorf("%s: %v %v", s, got, err)
		}
	}
	for _, s := range []string{
		"", "ls", "git-upload-pack", "git-upload-pack '/workspace.git' extra", "git-upload-pack '/workspace.git'; ls", "git-upload-pack --strict '/workspace.git'",
		"git-upload-pack '/../workspace.git'", "git-upload-pack '/other.git'", "git-upload-archive '/workspace.git'", "git-upload-pack '/workspace.git'\n", "sh -c 'git-upload-pack'",
	} {
		if _, err := parseCommand(s); err == nil {
			t.Errorf("%q was taken", s)
		}
	}
}

func fetchWith(t *testing.T, in string) (*repo, string, error) {
	t.Helper()
	r, p := &repo{}, &pipe{Reader: strings.NewReader(in)}
	err := serveFetch(t.Context(), p, r)
	return r, p.String(), err
}

func TestFetch(t *testing.T) {
	t.Parallel()
	want := "want " + head.String()
	r, out, err := fetchWith(t, pkt(want+" side-band-64k ofs-delta\n", "", "have "+other.String()+"\n", "", "have "+head.String()+"\n", "have "+head.String()+"\n", "", "done\n"))
	if err != nil || !slices.Equal(r.sent, []plumbing.Hash{head, head}) {
		t.Fatal(r.sent, err)
	}
	if i, j := strings.Index(out, "NAK\n"), strings.Index(out, "ACK "+head.String()+"\n"); i < 0 || j < i || strings.Count(out, "NAK") != 1 || strings.Count(out, "ACK ") != 1 || !strings.HasSuffix(out, "\x01PACKDATA0000") {
		t.Errorf("%q", out)
	}
	if r, out, err := fetchWith(t, pkt(want+"\n", "", "done\n")); err != nil || len(r.sent) != 0 || !strings.HasSuffix(out, "0008NAK\nPACKDATA") {
		t.Errorf("%q %v", out, err)
	}
	if _, out, err := fetchWith(t, pkt("")); err != nil || strings.Contains(out, "PACK") || !strings.Contains(out, "symref=HEAD:refs/heads/main") {
		t.Errorf("%q %v", out, err)
	}
	for name, in := range map[string]string{
		"another commit": pkt("want "+other.String()+"\n", "", "done\n"),
		"shallow":        pkt(want+"\n", "deepen 1\n", "", "done\n"),
		"cut short":      pkt(want+"\n", ""),
		"nonsense":       "zzzz",
		"bad id":         pkt("want abc\n", ""),
	} {
		if _, out, err := fetchWith(t, in); err == nil || strings.Contains(out, "PACKDATA") {
			t.Errorf("%s: %q %v", name, out, err)
		}
	}
	many := []string{want + "\n", ""}
	for range maxHaves + 1 {
		many = append(many, "have "+other.String()+"\n")
	}
	if _, _, err := fetchWith(t, pkt(many...)); err == nil {
		t.Error("haves have no limit")
	}
}

const emptyPack = "PACK\x00\x00\x00\x02\x00\x00\x00\x00\x02\x9d\x08\x82\x3b\xd8\xa8\xea\xb5\x10\xad\x6a\xc7\x5c\x82\x3c\xfd\x3e\xd3\x1e"

func pushWith(t *testing.T, r *repo, in string) (string, error) {
	t.Helper()
	p := &pipe{Reader: strings.NewReader(in)}
	err := servePush(t.Context(), p, r, "Git (laptop)", gitpack.Limits{})
	return p.String(), err
}

func command(from, to plumbing.Hash, ref string) string {
	return fmt.Sprintf("%s %s %s", from, to, ref)
}

func TestPush(t *testing.T) {
	t.Parallel()
	const caps = "\x00report-status side-band-64k"
	good := pkt(command(head, other, "refs/heads/main")+caps, "") + emptyPack
	r := &repo{lines: []string{"hi \x1b[31mred\u202e"}}
	out, err := pushWith(t, r, good)
	if err != nil || r.takes != 1 || !strings.Contains(out, "ok refs/heads/main") || !strings.Contains(out, "hi ?[31mred?\n") {
		t.Errorf("%q %v", out, err)
	}
	if strings.Contains(out, "delete-refs") {
		t.Error("the server offers to delete")
	}

	r = &repo{err: refusal{lines: make([]string, maxLines+5)}}
	if out, err = pushWith(t, r, good); err != nil || !strings.Contains(out, "ng refs/heads/main not?good") || !strings.Contains(out, "and 5 more") {
		t.Errorf("%q %v", out, err)
	}
	r = &repo{err: errors.New("the path /data/x")}
	if out, err = pushWith(t, r, good); err == nil || strings.Contains(out, "/data") || !strings.Contains(out, "look at its log") {
		t.Errorf("%q %v", out, err)
	}

	zero := plumbing.ZeroHash
	for name, c := range map[string]struct{ in, want string }{
		"delete":       {pkt(command(head, zero, "refs/heads/main")+caps, ""), "main cannot be deleted"},
		"other branch": {pkt(command(zero, other, "refs/heads/x")+caps, "") + emptyPack, onlyMain},
		"tag":          {pkt(command(zero, other, "refs/tags/x")+caps, "") + emptyPack, onlyMain},
		"stale":        {pkt(command(other, head, "refs/heads/main")+caps, "") + emptyPack, "fetch first"},
		"two":          {pkt(command(head, other, "refs/heads/main")+caps, command(head, other, "refs/heads/main"), "") + emptyPack, onlyMain},
		"bad pack":     {pkt(command(head, other, "refs/heads/main")+caps, "") + "PACKxxxxxxxxxxxxxxxxxxxxxxxxxxxx", "the pack was refused"},
	} {
		r := &repo{}
		if out, err := pushWith(t, r, c.in); err != nil || r.takes != 0 || !strings.Contains(out, c.want) {
			t.Errorf("%s: %q %v", name, out, err)
		}
	}
	if _, err := pushWith(t, &repo{}, "zzzz"); err == nil {
		t.Error("nonsense was taken")
	}
	for _, in := range []string{"", pkt("")} {
		if _, err := pushWith(t, &repo{}, in); err != nil {
			t.Error("nothing to push is an error:", err)
		}
	}
}

func TestPatience(t *testing.T) {
	t.Parallel()
	said := make(chan string, 1)
	stop := patience(func(s string) {
		select {
		case said <- s:
		default:
		}
	}, time.Millisecond)
	<-said
	stop()
}

func FuzzCommand(f *testing.F) {
	f.Add("git-upload-pack '/workspace.git'")
	f.Add("git receive-pack 'x'; ls")
	f.Fuzz(func(t *testing.T, s string) {
		if _, err := parseCommand(s); err == nil && (strings.ContainsAny(s, ";|&$`\\\n") || !strings.Contains(s, "workspace.git")) {
			t.Fatalf("%q was taken", s)
		}
	})
}

func FuzzFetch(f *testing.F) {
	f.Add(pkt("want "+head.String()+" side-band-64k\n", "", "have "+head.String()+"\n", "done\n"))
	f.Fuzz(func(_ *testing.T, in string) {
		_ = serveFetch(context.Background(), &pipe{Reader: strings.NewReader(in)}, &repo{})
	})
}

func FuzzPush(f *testing.F) {
	f.Add(pkt(command(head, other, "refs/heads/main")+"\x00report-status side-band-64k", "") + emptyPack)
	f.Add(pkt(command(head, other, "refs/heads/x"), ""))
	f.Fuzz(func(t *testing.T, in string) {
		r := &repo{}
		_ = servePush(context.Background(), &pipe{Reader: strings.NewReader(in)}, r, "x", gitpack.Limits{Wire: 1 << 16, Kept: 1 << 16, Inflated: 1 << 18, Objects: 64})
		if r.takes > 0 && !strings.Contains(strings.ToLower(in), head.String()+" ") {
			t.Fatal("a push on something else was taken")
		}
	})
}
