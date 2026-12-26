package serverlog

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func open(t *testing.T, dir string) (*Log, *slog.Logger) {
	t.Helper()
	l, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, slog.New(l.Handler(slog.DiscardHandler))
}

func TestPagesSearchAndRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	l, log := open(t, dir)
	log.Debug("not kept")
	log.Info("listening", "addr", ":8080")
	log.Warn("tunnel: the helper ended", "err", errors.New("exit 1"))
	_ = l.Close()
	if err := os.WriteFile(filepath.Join(dir, dirLogs, fileOld), []byte("{\"n\":1,\"text\":\"cut"), 0o600); err != nil {
		t.Fatal(err)
	}
	l, log = open(t, dir)
	log.With("device", "phone").WithGroup("g").Error("the phone stopped", "n", 2)
	p, err := l.Page(t.Context(), Filter{Limit: 2})
	if err != nil || len(p.Lines) != 2 || p.Lines[0].Text != "the phone stopped device=phone g.n=2" || p.Lines[0].N != 3 || p.Lines[0].Level != "error" || p.Lines[1].From != "tunnel" || p.Lines[1].Text != "the helper ended err=exit 1" {
		t.Fatalf("%+v %v", p, err)
	}
	rest, _ := l.Page(t.Context(), Filter{Limit: 2, Before: p.Next})
	if p.Next != 2 || len(rest.Lines) != 1 || rest.Lines[0].Text != "listening addr=:8080" || rest.Lines[0].From != "server" || rest.Next != 0 {
		t.Fatalf("%d %+v", p.Next, rest)
	}
	if p, _ := l.Page(t.Context(), Filter{Text: " HELPER "}); len(p.Lines) != 1 {
		t.Fatalf("search: %+v", p)
	}
	if p, _ := l.Page(t.Context(), Filter{Problems: true}); len(p.Lines) != 2 {
		t.Fatalf("problems: %+v", p)
	}
	if st, err := os.Stat(filepath.Join(dir, dirLogs, fileNow)); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatal("the log can be read by others")
	}
}

func TestNoSecretIsKept(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	l, log := open(t, dir)
	l.SetHide(func(s string) string { return strings.ReplaceAll(s, "correct horse", "[typed]") })
	bad := []string{
		"pc_abcdefghijklmnop1234", "pcs_abcdefghijklmnop1234", "PCBK2-K7QMD-3FXTR-VB4ZC-6HNRW-5JPEA-QWERT-2MZKD", "eyJ0dW5uZWwiOiJrZXkifQabc",
		"sk-abcdefghijklmnop", "Zm9vYmFyMTIzNDU2Nzg5MGFiY2RlZmdoaWprbG1ub3A", "hunter2", "alex:pw", "code=99887766", "correct horse",
	}
	log.Error("failed "+bad[0]+" and "+bad[1], "err", errors.New(bad[2]+" "+bad[3]+" "+bad[4]+" "+bad[5]), "password", bad[6], slog.Group("login", "apiKey", bad[6]))
	log.With("Authorization", bad[6]).Warn("get https://" + bad[7] + "@example.com/a?" + bad[8] + " typed " + bad[9] + " Bearer abcdefgh12")
	log.Warn("refused", "err", errors.New(`answer {"access_token":"plain-one"} password=plain-two, api_key: plain-three`))
	log.Info("image", "id", "sha256:"+strings.Repeat("0a", 32))
	b, err := l.Text(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range append(bad, "abcdefgh12", "plain-") {
		if strings.Contains(string(b), x) {
			t.Errorf("%q is in the log", x)
		}
	}
	for _, x := range []string{"https://example.com/a", strings.Repeat("0a", 32)} {
		if !strings.Contains(string(b), x) {
			t.Errorf("%q is gone", x)
		}
	}
}

func TestTheLogStaysSmall(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	l, log := open(t, dir)
	l.max = 16 << 10
	text := strings.Repeat("a b ", 400)
	for i := range 100 {
		log.Info(strconv.Itoa(i) + " " + text)
	}
	var size int64
	files, _ := os.ReadDir(filepath.Join(dir, dirLogs))
	for _, f := range files {
		st, _ := f.Info()
		size += st.Size()
	}
	if len(files) != 2 || size > 2*l.max {
		t.Fatalf("%d files, %d bytes", len(files), size)
	}
	if p, err := l.Page(t.Context(), Filter{Limit: 1}); err != nil || !strings.HasPrefix(p.Lines[0].Text, "99 ") {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestAResetEmptiesTheLog(t *testing.T) {
	t.Parallel()
	l, log := open(t, t.TempDir())
	log.Info("before")
	if err := l.Forget(); err != nil {
		t.Fatal(err)
	}
	log.Info("after")
	if p, err := l.Page(t.Context(), Filter{}); err != nil || len(p.Lines) != 1 || p.Lines[0].Text != "after" {
		t.Fatalf("%+v %v", p, err)
	}
	if err := (*Log)(nil).Forget(); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyTheOwnerReadsTheLog(t *testing.T) {
	t.Parallel()
	l, log := open(t, t.TempDir())
	log.Info("<script>one\ntwo")
	e := apitest.New(t)
	Register(e.API, l)
	e.Start()
	if code, _ := e.Do(http.MethodGet, "/api/v1/system/log", ""); code != http.StatusUnauthorized {
		t.Fatalf("a stranger got %d", code)
	}
	e.Owner()
	if code, body := e.Do(http.MethodGet, "/api/v1/system/log?q=TWO", ""); code != http.StatusOK || !strings.Contains(body, "one two") {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := e.Do(http.MethodGet, "/api/v1/system/log/file", ""); code != http.StatusOK || strings.Count(body, "\n") != 1 {
		t.Fatalf("%d %q", code, body)
	}
}

func FuzzRedact(f *testing.F) {
	f.Add("https://a:b@c/d?e#f pc_abcdefghijklmnop")
	f.Fuzz(func(t *testing.T, s string) {
		const token = "pc_abcdefghijklmnopqrstuvwx"
		if strings.Contains(redact(s+" "+token+" "+s), token) {
			t.Fatal("a token is still there")
		}
	})
}
