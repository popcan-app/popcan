package sources

import (
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAForkShowsItsPublicKeyAlone(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(Fork{Source: "s1", Address: "git@git.example.org:ann/packs", Login: "ann", PublicKey: "ssh-ed25519 AAAA"})
	if want := `{"source":"s1","address":"git@git.example.org:ann/packs","login":"ann","publicKey":"ssh-ed25519 AAAA"}`; err != nil || string(b) != want {
		t.Fatalf("%s %v", b, err)
	}
}

func TestReadsOverHTTPSAtDepthOne(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	big := strings.Repeat("0123456789abcdef\n", 4000)
	r.commit(join(pack("one", 1, "takes/one/run.1.json", big), pack("two", 1)))
	head := r.commit(join(pack("one", 2, "takes/one/run.1.json", big+"x"), pack("two", 1)))
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	if s.Commit != head || s.Packs != 2 || s.Error != "" || s.ReadAt != b.now.Load() || b.told.Load() != 1 {
		t.Fatalf("%+v, told %d", s, b.told.Load())
	}
	same(t, b.ids(t, s.ID), []string{"one@2", "two@1"})
	p, err := b.Pack(t.Context(), s.ID, "one")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"pack.yaml": "format: 1\nversion: 2\nname: one\n", "files/workflows/one/index.ts": "export const v = 1\n", "takes/one/run.1.json": big + "x"}
	if !maps.Equal(texts(p.Files), want) {
		t.Fatalf("%d files", len(p.Files))
	}
	pile, done, err := openPile(filepath.Join(b.o.Folder, s.ID, head), packLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	commits := 0
	for _, o := range pile.list {
		if o.Kind == 1 {
			commits++
		}
	}
	if commits != 1 {
		t.Fatalf("%d commits came, want the newest alone", commits)
	}
	if _, err := b.Pack(t.Context(), s.ID, "three"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestReadsOverSSHWithItsKey(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "team/packs.git")
	r.commit(pack("one", 1))
	h := overSSH(t, root)
	b := newBench(t, nil)
	s := b.addKey(t, h, "team/packs.git")
	if !strings.HasPrefix(s.PublicKey, "ssh-ed25519 ") || !strings.HasSuffix(s.PublicKey, " popcan-packs") || s.Packs != 0 {
		t.Fatalf("%+v", s)
	}
	if s = b.look(t, s.ID); s.Error != "denied" {
		t.Fatalf("a key nobody let in: %+v", s)
	}
	h.let(s.PublicKey)
	if s = b.look(t, s.ID); s.Error != "" || s.Packs != 1 {
		t.Fatalf("%+v", s)
	}
	if _, err := b.Pack(t.Context(), s.ID, "one"); err != nil {
		t.Fatal(err)
	}
	r.commit(pack("one", 2))
	if s = b.look(t, s.ID); s.Error != "" {
		t.Fatalf("%+v", s)
	}
	same(t, b.ids(t, s.ID), []string{"one@2"})
	if err := b.Delete(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.o.Folder, s.ID)); b.secrets.Len() != 0 || !os.IsNotExist(err) {
		t.Fatal("something of the source is left", b.secrets.Len(), err)
	}
}

func TestAChangedHostKeyStopsReadingUntilItIsAccepted(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	h := overSSH(t, root)
	b := newBench(t, nil)
	s := b.addKey(t, h, "packs.git")
	h.let(s.PublicKey)
	b.look(t, s.ID)
	r.commit(pack("one", 2))
	h.show(newSigner(t))
	for range 2 {
		if s = b.look(t, s.ID); s.Error != "host-key" {
			t.Fatalf("%+v", s)
		}
		same(t, b.ids(t, s.ID), []string{"one@1"})
	}
	h.show(newSigner(t))
	if err := b.AcceptHost(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if s = b.look(t, s.ID); s.Error != "host-key" {
		t.Fatalf("a third key was taken for the accepted one: %+v", s)
	}
	if err := b.AcceptHost(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if s = b.look(t, s.ID); s.Error != "" {
		t.Fatalf("%+v", s)
	}
	same(t, b.ids(t, s.ID), []string{"one@2"})
}

func TestNoAccessAndNoRepository(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	newRepo(t, root, "empty.git")
	r := newRepo(t, root, "other.git")
	r.commit(map[string]string{"README.md": "hello"})
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	add := func(name string) error {
		_, err := b.Add(t.Context(), Add{Name: "Mine", Address: w.URL + "/" + name, Access: Public})
		return err
	}
	if err := add("none.git"); !errors.Is(err, ErrNoPacks) || !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
	for _, name := range []string{"other.git", "empty.git"} {
		if err := add(name); !errors.Is(err, ErrNoPacks) || errors.Is(err, ErrMissing) {
			t.Fatal(name, err)
		}
	}
	for status, want := range map[int]error{401: ErrDenied, 403: ErrDenied, 404: ErrMissing, 410: ErrMissing, 429: ErrUnavailable, 503: ErrUnavailable} {
		w.answer(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(status) })
		if err := add("other.git"); !errors.Is(err, want) {
			t.Fatal(status, err)
		}
	}
	w.answer(func(rw http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(rw, "<html>hello</html>") })
	if err := add("other.git"); !errors.Is(err, ErrNoPacks) {
		t.Fatal(err)
	}
	list, err := b.List(t.Context())
	if err != nil || len(list) != 1 || !list[0].Community {
		t.Fatalf("%+v %v", list, err)
	}
	left, _ := os.ReadDir(b.o.Folder)
	if len(left) != 0 {
		t.Fatal("folders are left", left)
	}
	h := overSSH(t, root)
	s := b.addKey(t, h, "none.git")
	h.let(s.PublicKey)
	if s = b.look(t, s.ID); s.Error != "missing" {
		t.Fatalf("%+v", s)
	}
}

func TestAnAddressIsFollowedToThePublicInternetAlone(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	w := overHTTPS(t, root)
	other := overHTTPS(t, root)
	pool := w.roots()
	pool.AddCert(other.Certificate())
	b := newBench(t, func(o *Options) { o.net.roots = pool })
	w.answer(func(rw http.ResponseWriter, r *http.Request) {
		http.Redirect(rw, r, other.URL+r.URL.String(), http.StatusFound)
	})
	if _, err := b.Add(t.Context(), Add{Name: "Mine", Address: w.URL + "/packs.git", Access: Public}); !errors.Is(err, ErrUnavailable) || other.asked.Load() != 0 {
		t.Fatal("a redirect reached the home network", err, other.asked.Load())
	}
	open := newBench(t, func(o *Options) {
		o.net.roots = pool
		o.net.allow = func(bool, netip.Addr) bool { return true }
	})
	if s, err := open.Add(t.Context(), Add{Name: "Mine", Address: w.URL + "/packs.git", Access: Public}); err != nil || s.Packs != 1 {
		t.Fatal("a repository that moved", err)
	}
	for a, want := range map[string][2]bool{"192.168.1.5": {true, false}, "127.0.0.1": {false, false}, "169.254.169.254": {false, false}, "9.9.9.9": {true, true}, "fd00::1": {true, false}} {
		if got := [2]bool{allowed(true, netip.MustParseAddr(a)), allowed(false, netip.MustParseAddr(a))}; got != want {
			t.Errorf("%s: %v", a, got)
		}
	}
}

func TestAChangeIsReadOnceADay(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(join(pack("one", 1), pack("two", 1)))
	w := overHTTPS(t, root)
	reads := map[string]int{}
	b := newBench(t, func(o *Options) {
		o.net.roots = w.roots()
		o.read = func(id string, files map[string][]byte, c bool) (packfile.Pack, []packfile.Problem) {
			reads[id]++
			return fakeRead(id, files, c)
		}
	})
	s := b.addWeb(t, w, "packs.git")
	first := s.ReadAt
	b.tick(t.Context())
	if w.asked.Load() != 1 {
		t.Fatal("asked before its time")
	}
	r.commit(pack("two", 2))
	b.later(askEvery)
	b.tick(t.Context())
	if w.asked.Load() != 2 || w.fetched.Load() != 1 {
		t.Fatal("asked", w.asked.Load(), "fetched", w.fetched.Load())
	}
	list, err := b.List(t.Context())
	if err != nil || list[1].ReadAt != first || list[1].Error != "" {
		t.Fatalf("%+v %v", list, err)
	}
	b.later(fetchEvery)
	b.tick(t.Context())
	same(t, b.ids(t, s.ID), []string{"one@1", "two@2"})
	if reads["one"] != 1 || reads["two"] != 2 {
		t.Fatal("packs that did not change were read again", reads)
	}
	r.commit(pack("two", 3))
	b.look(t, s.ID)
	same(t, b.ids(t, s.ID), []string{"one@1", "two@3"})
	if n := w.fetched.Load(); n != 3 {
		t.Fatal("fetched", n)
	}
	b.look(t, s.ID)
	if n := w.fetched.Load(); n != 3 {
		t.Fatal("the same commit was fetched again", n)
	}
}

func TestWithdrawnPacks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	why := func() string {
		t.Helper()
		list, err := b.Withdrawn(t.Context(), s.ID)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(list))
		for _, l := range list {
			out = append(out, l.Why)
		}
		return strings.Join(out, " ")
	}
	if why() != "" {
		t.Fatal("a source without the branch withdraws nothing")
	}
	r.withdraw("- pack: one\n  versions: [1]\n  why: bad\n")
	b.told.Store(0)
	b.later(askEvery)
	b.tick(t.Context())
	if why() != "bad" || b.told.Load() != 1 {
		t.Fatal(why(), b.told.Load())
	}
	b.restart()
	if why() != "bad" {
		t.Fatal("a restart lost the list")
	}
	r.git("branch", "-D", "withdrawn")
	r.withdraw("- pack: [")
	if s := b.look(t, s.ID); s.Error != "" || why() != "bad" {
		t.Fatal("a broken list changed something", s, why())
	}
	r.git("branch", "-D", "withdrawn")
	r.git("checkout", "-q", "--orphan", "withdrawn")
	r.commit(map[string]string{"packs/one/pack.yaml": "x"})
	r.git("checkout", "-q", "main")
	if s := b.look(t, s.ID); s.Error != "" || why() != "bad" {
		t.Fatal("a branch without the list changed something", s, why())
	}
	r.git("branch", "-D", "withdrawn")
	if s := b.look(t, s.ID); s.Error != "" || why() != "bad" {
		t.Fatal("a branch that is gone changed something", s, why())
	}
	if l, err := b.Withdrawn(t.Context(), Community); err != nil || len(l) != 0 {
		t.Fatal("another source has the list", l, err)
	}
}

func TestOneBadPackRefusesItselfAlone(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.write(join(pack("good", 1), pack("link", 1), pack("sub", 1), pack("many", 1), pack("big", 1), pack("form", 1, "pack.yaml", "version: ["), pack("Upper", 1), pack("colon", 1, "a:b", "x")))
	if err := os.Symlink("/etc/passwd", filepath.Join(r.dir(), "packs/link/files/passwd")); err != nil {
		t.Fatal(err)
	}
	for i := range maxFiles {
		r.write(map[string]string{"packs/many/files/" + strconv.Itoa(i): "x"})
	}
	for i := range 5 {
		r.write(map[string]string{"packs/big/files/" + strconv.Itoa(i): strings.Repeat(strconv.Itoa(i), 1<<20)})
	}
	r.git("add", "-A")
	r.git("update-index", "--add", "--cacheinfo", "160000,1111111111111111111111111111111111111111,packs/sub/files/other")
	r.git("commit", "-q", "-m", "all")
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	same(t, b.ids(t, s.ID), []string{"Upper@0 bad-path", "big@0 too-big", "colon@0 bad-path", "form@0 form", "good@1", "link@0 link", "many@0 too-many-files", "sub@0 submodule"})
	if s.Packs != 1 {
		t.Fatal(s.Packs)
	}
	if _, err := b.Pack(t.Context(), s.ID, "link"); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
}

func TestABranchNamedLikeTheCommitDoesNotWin(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	head := r.commit(pack("one", 1))
	r.git("checkout", "-q", "-b", "side")
	bad := r.commit(pack("one", 9))
	r.git("update-ref", "refs/heads/"+head, bad)
	r.git("checkout", "-q", "main")
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	if s.Commit != head {
		t.Fatal(s.Commit)
	}
	same(t, b.ids(t, s.ID), []string{"one@1"})
}

func TestVersionsGoUpAlone(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(join(pack("one", 3), pack("two", 1)))
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	r.commit(join(pack("one", 3, "README.md", "new words"), pack("two", 1)))
	b.look(t, s.ID)
	same(t, b.ids(t, s.ID), []string{"one@3 same-version", "two@1"})
	if _, err := b.Pack(t.Context(), s.ID, "one"); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
	r.commit(pack("one", 2))
	b.look(t, s.ID)
	same(t, b.ids(t, s.ID), []string{"one@2 lower-version", "two@1"})
	r.commit(pack("one", 4))
	b.look(t, s.ID)
	b.restart()
	same(t, b.ids(t, s.ID), []string{"one@4", "two@1"})
}

func TestAHostThatIsAwayKeepsTheLastCopy(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	w := overHTTPS(t, root)
	b := newBench(t, func(o *Options) { o.net.roots = w.roots(); o.net.idle = 300 * time.Millisecond })
	s := b.addWeb(t, w, "packs.git")
	at := s.ReadAt
	b.later(time.Hour)
	release := make(chan struct{})
	w.answer(func(http.ResponseWriter, *http.Request) { <-release })
	s = b.look(t, s.ID)
	close(release)
	if s.Error != "unavailable" || s.ReadAt != at || s.Packs != 1 {
		t.Fatalf("a silent host: %+v", s)
	}
	w.answer(nil)
	if s = b.look(t, s.ID); s.Error != "" {
		t.Fatalf("%+v", s)
	}
	w.Close()
	if s = b.look(t, s.ID); s.Error != "unavailable" || s.Packs != 1 {
		t.Fatalf("a host that is gone: %+v", s)
	}
	if _, err := b.Pack(t.Context(), s.ID, "one"); err != nil {
		t.Fatal(err)
	}
}

func TestAnEmptiedSourceKeepsTheLastCopy(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	r.git("rm", "-rq", "packs")
	r.commit(map[string]string{"README.md": "moved"})
	if s = b.look(t, s.ID); s.Error != "empty" || s.Packs != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestAStopInTheMiddleOfASwap(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	old := r.commit(pack("one", 1))
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	at := filepath.Join(b.o.Folder, s.ID)
	half := filepath.Join(at, "tmp_before")
	next := filepath.Join(at, strings.Repeat("a", 40))
	for _, d := range []string{half, next} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	b.restart()
	same(t, b.ids(t, s.ID), []string{"one@1"})
	for _, d := range []string{half, next} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Fatal("left behind", d)
		}
	}

	if err := os.WriteFile(filepath.Join(at, old, listName), []byte("\x00\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	b.restart()
	same(t, b.ids(t, s.ID), []string{})
	b.later(askEvery)
	b.tick(t.Context())
	same(t, b.ids(t, s.ID), []string{"one@1"})

	if err := os.Truncate(filepath.Join(at, old, packName), 100); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Pack(t.Context(), s.ID, "one"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	b.look(t, s.ID)
	if _, err := b.Pack(t.Context(), s.ID, "one"); err != nil {
		t.Fatal(err)
	}
}

func TestAnotherPopcanReadsTheCopyAgain(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	w.Close()
	b.o.Version = "2.0.0"
	b.o.read = func(id string, _ map[string][]byte, _ bool) (packfile.Pack, []packfile.Problem) {
		return packfile.Pack{Version: 1}, refuse(packfile.File, "stricter", "bad")
	}
	b.restart()
	same(t, b.ids(t, s.ID), []string{"one@1 stricter"})
}

func TestARepositoryThatIsOnePack(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "My.Shop.git")
	r.commit(map[string]string{"pack.yaml": "version: 1\napp:\n  package: com.example.shop\n", "LICENSE": "MIT", ".github/x.yml": "x", "files/apps/com.example.shop/index.ts": "x"})
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "My.Shop.git")
	same(t, b.ids(t, s.ID), []string{"com-example-shop@1"})
	p, err := b.Pack(t.Context(), s.ID, "com-example-shop")
	if err != nil || len(p.Files) != 2 {
		t.Fatal(len(p.Files), err)
	}
	r.commit(map[string]string{"pack.yaml": "version: 2\n"})
	b.look(t, s.ID)
	same(t, b.ids(t, s.ID), []string{"my-shop@2"})
	r.commit(map[string]string{"pack.yaml": "version: 3\n", "files/server/notes/compose.yaml": "x"})
	b.look(t, s.ID)
	same(t, b.ids(t, s.ID), []string{"notes@3"})
}

func TestNamesAndAddresses(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	add := func(name, at string, a Access) error {
		_, err := b.Add(t.Context(), Add{Name: name, Address: at, Access: a})
		return err
	}
	for _, name := range []string{"", " ", "Popcan", "POPCAN packs", "P0pcan", "Рорсап", "Pop-can", "Community", "Соmmunity", "Cornrnunity", "ｃommunity", "Comm\u200bunity", "a\nb", strings.Repeat("a", 41)} {
		if err := add(name, "git@git.example.org:a/b", Key); !errors.Is(err, ErrInvalid) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	for _, at := range []string{"", "http://git.example.org/a/b", "https://ann:pw@git.example.org/a", "https://git.example.org", "https://git.example.org/a?b=c", "https://git.example.org/a/../b", "https://git.example.org/a%20b", "file:///etc", "ext::sh", "/srv/git", "https://git.example.org/-x", "git://git.example.org/a"} {
		for _, a := range []Access{Public, Key} {
			if err := add("Mine", at, a); !errors.Is(err, ErrInvalid) {
				t.Errorf("address %q: %v", at, err)
			}
		}
	}
	if err := add("Mine", "git@git.example.org:a/b", Public); !errors.Is(err, ErrInvalid) {
		t.Error("a public source over SSH", err)
	}
	if err := add("Mine", "https://Git.example.org/ann/packs/", Key); err != nil {
		t.Fatal(err)
	}
	list, err := b.List(t.Context())
	if err != nil || list[1].Address != "git@git.example.org:ann/packs" {
		t.Fatalf("%+v %v", list, err)
	}
	for name, at := range map[string]string{"Other": "ssh://git@git.example.org/ann/packs.git", "mine": "git@git.example.org:bob/packs"} {
		if err := add(name, at, Key); !errors.Is(err, ErrInvalid) {
			t.Errorf("twice: %q %q %v", name, at, err)
		}
	}
	for i := range MaxSources - 2 {
		if err := add("Number "+strconv.Itoa(100+i)+strings.Repeat("x", i), "git@git.example.org:ann/p"+strconv.Itoa(i), Key); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := add("One more", "git@git.example.org:ann/more", Key); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

func TestCommunity(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "community")
	r.commit(pack("one", 2))
	w := overHTTPS(t, root)
	inside := fstest.MapFS{}
	for at, text := range pack("one", 1) {
		inside[at] = &fstest.MapFile{Data: []byte(text)}
	}
	b := newBench(t, func(o *Options) {
		o.net.roots, o.community, o.first = w.roots(), w.URL+"/community", inside
	})
	same(t, b.ids(t, Community), []string{"one@1"})
	if p, err := b.Pack(t.Context(), Community, "one"); err != nil || len(p.Files) != 2 {
		t.Fatal(err)
	}
	if err := b.Delete(t.Context(), Community); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	b.tick(t.Context())
	same(t, b.ids(t, Community), []string{"one@2"})
	if err := b.SetOff(t.Context(), Community, true); err != nil {
		t.Fatal(err)
	}
	same(t, b.ids(t, Community), []string{})
	asked := w.asked.Load()
	b.later(48 * time.Hour)
	b.tick(t.Context())
	if s := b.look(t, Community); !s.Off || w.asked.Load() != asked {
		t.Fatalf("a source that is off was asked: %+v", s)
	}
	if err := b.SetOff(t.Context(), Community, false); err != nil {
		t.Fatal(err)
	}
	same(t, b.ids(t, Community), []string{"one@2"})
	if err := b.SetOff(t.Context(), "ps_none", true); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestOldCopiesOfGoneSourcesAreRemoved(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	at := filepath.Join(b.o.Folder, "ps_gone")
	if err := os.MkdirAll(at, 0o700); err != nil {
		t.Fatal(err)
	}
	b.tidy(t.Context())
	if _, err := os.Stat(at); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestSendsOneCommitToTheOwnersCopy(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "team/packs")
	head := r.commit(join(pack("one", 1, "takes/one/old.json", "x"), pack("two", 1), map[string]string{"README.md": "hello", "cla/ada.md": "yes"}))
	r.git("clone", "-q", "--bare", r.dir(), filepath.Join(root, "ann-packs"))
	fork := &repo{t: t, root: root, name: "ann-packs"}
	h := overSSH(t, root)
	b := newBench(t, nil)
	s := b.addKey(t, h, "team/packs")
	h.let(s.PublicKey)
	b.look(t, s.ID)
	next, _ := fakeRead("one", map[string][]byte{"pack.yaml": []byte("version: 2\nname: One\n"), "files/workflows/one/index.ts": []byte("export const v = 2\n"), "takes/one/new.json": []byte("y")}, false)
	extra := map[string][]byte{"cla/ann.md": []byte("I agree\n")}
	send := func() (string, error) { return b.Send(t.Context(), Fork{Source: s.ID}, next, extra) }
	if _, err := send(); !errors.Is(err, ErrNotFound) {
		t.Fatal("without a fork", err)
	}
	f, err := b.SetFork(t.Context(), s.ID, h.address("ann-packs"), "ann")
	if err != nil || f.PublicKey == s.PublicKey {
		t.Fatal(f, err)
	}
	if _, err := send(); !errors.Is(err, ErrDenied) {
		t.Fatal("a key nobody let in", err)
	}
	h.let(f.PublicKey)
	page, err := send()
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://127.0.0.1/team/packs/compare/main...ann-packs:pack/one-2"; page != want {
		t.Fatal(page)
	}
	fork.git("fsck", "--full", "--strict")
	branch := "pack/one-2"
	if got := fork.git("log", "-1", "--format=%P|%an|%ae|%s", branch); got != head+"|ann|ann@users.noreply.github.com|One 2" {
		t.Fatal(got)
	}
	want := "A\tcla/ann.md\nM\tpacks/one/files/workflows/one/index.ts\nM\tpacks/one/pack.yaml\nA\tpacks/one/takes/one/new.json\nD\tpacks/one/takes/one/old.json"
	if got := fork.git("diff", "--name-status", "--no-renames", "main", branch); got != want {
		t.Fatal(got)
	}
	if got := fork.git("show", branch+":packs/one/files/workflows/one/index.ts"); got != "export const v = 2" {
		t.Fatal(got)
	}
	next.Files["README.md"] = []byte("again")
	if _, err := send(); err != nil {
		t.Fatal("a second try", err)
	}
	if got := fork.git("rev-list", "--count", "main.."+branch); got != "1" {
		t.Fatal(got)
	}

	r.commit(pack("two", 2))
	if _, err := send(); err != nil {
		t.Fatal("another pack changed at the source", err)
	}
	r.commit(pack("one", 2))
	if _, err := send(); !errors.Is(err, ErrBehind) {
		t.Fatal("this pack changed at the source", err)
	}
	for _, bad := range []map[string][]byte{{"../x": nil}, {".github/workflows/x.yml": nil}, {"packs/two/pack.yaml": nil}, {"a/.git/config": nil}} {
		if _, err := b.Send(t.Context(), Fork{Source: s.ID}, next, bad); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
	}

	again, err := b.SetFork(t.Context(), s.ID, h.address("ann-packs"), "ann2")
	if err != nil || again.PublicKey != f.PublicKey || b.secrets.Len() != 2 {
		t.Fatal("the same address got another key", err)
	}
	moved, err := b.SetFork(t.Context(), s.ID, h.address("elsewhere"), "ann2")
	if err != nil || moved.PublicKey == f.PublicKey || b.secrets.Len() != 2 {
		t.Fatal(err, b.secrets.Len())
	}
	if err := b.Delete(t.Context(), s.ID); err != nil || b.secrets.Len() != 0 {
		t.Fatal(err, b.secrets.Len())
	}
	if _, err := b.o.Store.Q.PackForkGet(t.Context(), s.ID); err == nil {
		t.Fatal("the copy is still known")
	}
	if _, err := b.o.Store.Q.PackSeenNewest(t.Context(), db.PackSeenNewestParams{Source: s.ID, Pack: "one"}); err == nil {
		t.Fatal("what was seen is still known")
	}
}

func TestComparePages(t *testing.T) {
	t.Parallel()
	at := func(s string) address {
		a, err := parseAddress(s)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	for _, c := range [][4]string{
		{"https://github.com/popcan-app/community", "git@github.com:ann/community.git", "", "https://github.com/popcan-app/community/compare/main...ann:pack/one-2"},
		{"git@github.com:ann/packs.git", "git@github.com:ann/packs.git", "trunk", "https://github.com/ann/packs/compare/trunk...pack/one-2"},
		{"https://gitlab.com/team/packs", "git@gitlab.com:ann/packs.git", "main", "https://gitlab.com/ann/packs/-/merge_requests/new?merge_request%5Bsource_branch%5D=pack%2Fone-2"},
		{"https://bitbucket.org/team/packs", "git@bitbucket.org:ann/packs.git", "main", "https://bitbucket.org/ann/packs/pull-requests/new?source=pack%2Fone-2"},
	} {
		if got := comparePage(at(c[0]), at(c[1]), c[2], "pack/one-2"); got != c[3] {
			t.Errorf("%s, want %s", got, c[3])
		}
	}
}

func TestWhatWasTakenBackOnceStaysSo(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	r.withdraw("- pack: [")
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	if !s.ListBroken {
		t.Fatal("nobody is told that the list cannot be read")
	}
	r.git("branch", "-D", "withdrawn")
	r.withdraw("[]")
	old := r.git("rev-parse", "withdrawn")
	if s = b.look(t, s.ID); s.ListBroken {
		t.Fatal("a good list is still called broken")
	}
	r.git("checkout", "-q", "withdrawn")
	r.commit(map[string]string{packfile.WithdrawnFile: "- pack: one\n  versions: [1]\n  why: bad\n"})
	r.git("checkout", "-q", "main")
	b.look(t, s.ID)
	r.git("branch", "-f", "withdrawn", old)
	b.look(t, s.ID)
	if err := os.RemoveAll(b.o.Folder); err != nil {
		t.Fatal(err)
	}
	b.restart()
	if l, err := b.Withdrawn(t.Context(), s.ID); err != nil || len(l) != 1 || l[0].Pack != "one" || !slices.Equal(l[0].Versions, []int{1}) || l[0].Why != "bad" {
		t.Fatal("an older list brought the version back", l, err)
	}
	if err := b.Delete(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	if l, err := b.o.Store.Q.PackWithdrawnList(t.Context(), s.ID); err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
}

func TestAKeyThatChangesDuringAVisit(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	r.withdraw("- pack: one\n  versions: [1]\n  why: bad\n")
	h := overSSH(t, root)
	b := newBench(t, func(o *Options) {
		o.withdrawn = func(x []byte) ([]packfile.Withdrawal, []packfile.Problem) {
			h.show(newSigner(t))
			return fakeWithdrawn(x)
		}
	})
	s := b.addKey(t, h, "packs.git")
	h.let(s.PublicKey)
	if s = b.look(t, s.ID); s.Error != "host-key" {
		t.Fatalf("%+v", s)
	}
	if err := b.AcceptHost(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	h.show(newSigner(t))
	if s = b.look(t, s.ID); s.Error != "host-key" || s.Packs != 0 {
		t.Fatalf("a third key was trusted: %+v", s)
	}
}

func TestTheHostOfTheCopyHasAnotherKey(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "team/packs")
	r.commit(pack("one", 1))
	r.git("clone", "-q", "--bare", r.dir(), filepath.Join(root, "ann"))
	h, g := overSSH(t, root), overSSH(t, root)
	b := newBench(t, nil)
	s := b.addKey(t, h, "team/packs")
	h.let(s.PublicKey)
	b.look(t, s.ID)
	next, _ := fakeRead("one", map[string][]byte{"pack.yaml": []byte("version: 2\nname: One\n"), "files/workflows/one/index.ts": []byte("export const v = 2\n")}, false)
	f, err := b.SetFork(t.Context(), s.ID, g.address("ann"), "ann")
	if err != nil {
		t.Fatal(err)
	}
	g.let(f.PublicKey)
	send := func() error {
		_, err := b.Send(t.Context(), Fork{Source: s.ID}, next, nil)
		return err
	}
	if err := send(); err != nil {
		t.Fatal(err)
	}
	second := newSigner(t)
	g.show(second)
	if err := send(); !errors.Is(err, ErrHostKey) {
		t.Fatal(err)
	}
	if f, err = b.Fork(t.Context(), s.ID); err != nil || !f.OtherHostKey {
		t.Fatalf("%+v %v", f, err)
	}
	if err := b.AcceptForkHost(t.Context(), s.ID); err != nil {
		t.Fatal(err)
	}
	g.show(newSigner(t))
	if err := send(); !errors.Is(err, ErrHostKey) {
		t.Fatal("a third key was trusted", err)
	}
	g.show(second)
	if err := send(); err != nil {
		t.Fatal(err)
	}
	if f, err = b.Fork(t.Context(), s.ID); err != nil || f.OtherHostKey {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestAFetchThatFailedIsTriedAgainAndSaid(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	r := newRepo(t, root, "packs.git")
	r.commit(pack("one", 1))
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	s := b.addWeb(t, w, "packs.git")
	var failing http.HandlerFunc
	failing = func(rw http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodPost {
			rw.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.answer(nil)
		w.Config.Handler.ServeHTTP(rw, q)
		w.answer(failing)
	}
	w.answer(failing)
	r.commit(pack("one", 2))
	word := func() string {
		t.Helper()
		row, err := b.row(t.Context(), s.ID)
		if err != nil {
			t.Fatal(err)
		}
		return row.Error
	}
	b.later(fetchEvery)
	b.tick(t.Context())
	if word() != "unavailable" {
		t.Fatal(word())
	}
	w.answer(nil)
	b.later(askEvery)
	b.tick(t.Context())
	if word() != "" {
		t.Fatal(word())
	}
	same(t, b.ids(t, s.ID), []string{"one@2"})
	r.commit(pack("one", 3))
	small := packLimits
	small.wire = 10
	b.o.limits = small
	b.restart()
	b.later(fetchEvery)
	for range 3 {
		b.tick(t.Context())
		if word() != "too-big" {
			t.Fatal(word())
		}
		b.later(askEvery)
	}
}

func TestCommunityBeforeItExists(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusNotFound, http.StatusUnauthorized} {
		w := overHTTPS(t, t.TempDir())
		w.answer(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(status) })
		inside := fstest.MapFS{}
		for at, text := range pack("one", 1) {
			inside[at] = &fstest.MapFile{Data: []byte(text)}
		}
		var log strings.Builder
		b := newBench(t, func(o *Options) {
			o.net.roots, o.community, o.first = w.roots(), w.URL+"/community", inside
			o.Log = slog.New(slog.NewTextHandler(&log, nil))
		})
		for range 5 {
			b.tick(t.Context())
			b.later(askEvery)
		}
		if s := b.look(t, Community); s.Error != "" || s.Packs != 1 || log.Len() > 0 {
			t.Fatalf("%+v %s", s, log.String())
		}
	}
}

func TestALogNeverSaysWhereAPrivateSourceIs(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	h, w := overSSH(t, root), overHTTPS(t, root)
	newRepo(t, root, "secret-team/packs.git").commit(pack("one", 1))
	newRepo(t, root, "secret-team/others.git").commit(pack("one", 1))
	var log strings.Builder
	b := newBench(t, func(o *Options) {
		o.net.roots = w.roots()
		o.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	private := b.addKey(t, h, "secret-team/packs.git")
	h.let(private.PublicKey)
	if s := b.look(t, private.ID); s.Error != "" {
		t.Fatalf("%+v", s)
	}
	public, err := b.Add(t.Context(), Add{Name: "Other", Address: w.URL + "/secret-team/others.git", Access: Public})
	if err != nil {
		t.Fatal(err)
	}
	for _, broken := range []func(){
		func() { b.Service.o.net.roots = x509.NewCertPool() },
		func() { _ = h.ln.Close(); w.CloseClientConnections(); w.Close() },
	} {
		broken()
		for _, id := range []string{private.ID, public.ID} {
			b.look(t, id)
		}
	}
	if s := b.look(t, private.ID); s.Error != "unavailable" || log.Len() == 0 {
		t.Fatalf("%+v %q", s, log.String())
	}
	for _, part := range []string{"secret-team", "127.0.0.1", "ssh-ed25519", "PRIVATE KEY"} {
		if strings.Contains(log.String(), part) {
			t.Errorf("%q is in the log: %s", part, log.String())
		}
	}
}

func TestASlowSourceHoldsUpNoOther(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	names := []string{"a.git", "b.git", "c.git", "d.git", "e.git"}
	for _, n := range names {
		newRepo(t, root, n).commit(pack("one", 1))
	}
	w := overHTTPS(t, root)
	b := newBench(t, trusting(w))
	for _, n := range names {
		if _, err := b.Add(t.Context(), Add{Name: n, Address: w.URL + "/" + n, Access: Public}); err != nil {
			t.Fatal(err)
		}
	}
	var now, most atomic.Int64
	together := make(chan struct{})
	w.answer(func(rw http.ResponseWriter, _ *http.Request) {
		n := now.Add(1)
		defer now.Add(-1)
		for old := most.Load(); n > old && !most.CompareAndSwap(old, n); old = most.Load() {
		}
		if n == maxVisits {
			select {
			case <-together:
			default:
				close(together)
			}
		}
		select {
		case <-together:
		case <-time.After(3 * time.Second):
		}
		rw.WriteHeader(http.StatusInternalServerError)
	})
	b.later(askEvery)
	b.tick(t.Context())
	if most.Load() != maxVisits {
		t.Fatalf("%d at a time", most.Load())
	}
	list, err := b.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		if !s.Community && s.Error != "unavailable" {
			t.Errorf("%+v", s)
		}
	}
}
