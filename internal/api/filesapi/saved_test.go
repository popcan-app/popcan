package filesapi

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/savedfiles"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store"
)

type shelf struct{ got map[string]string }

func (s *shelf) Takers(context.Context) ([]serverapps.ServerAppTaker, error) {
	return []serverapps.ServerAppTaker{{App: "archive", Title: "Archive"}}, nil
}

func (s *shelf) Give(_ context.Context, app, name string, size int64, body io.Reader, wait time.Duration) (serverapps.ServerAppGiven, error) {
	switch app {
	case "archive":
	case "busy":
		return serverapps.ServerAppGiven{}, serverapps.ErrBusy
	case "far":
		return serverapps.ServerAppGiven{}, serverapps.ErrElsewhere
	default:
		return serverapps.ServerAppGiven{}, serverapps.ErrTakesNone
	}
	b, err := io.ReadAll(body)
	if err != nil || int64(len(b)) != size {
		return serverapps.ServerAppGiven{}, io.ErrUnexpectedEOF
	}
	s.got[name] = string(b)
	return serverapps.ServerAppGiven{Name: name, Taken: wait > 0}, nil
}

func savedEnv(t *testing.T) (*env, *deviceapitest.Server, *savedfiles.Store, *shelf) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	saved, apps := savedfiles.New(st, time.Now), &shelf{got: map[string]string{}}
	e := newEnv(t, Options{Saved: saved, ServerApps: apps, Now: time.Now})
	_, dev := e.device()
	old := time.Now().Add(-time.Hour).UnixMilli()
	for _, f := range []deviceapi.SavedFile{
		{Path: "/Download/bill.pdf", Package: "com.example.bank", Kind: "download", Type: "application/pdf"},
		{Path: "/Documents/print.pdf", Package: "com.example.bank", Kind: "print", Type: "application/pdf"},
		{Path: "/Download/cat.jpg", Package: "com.example.chat", Kind: "saved", Type: "image/jpeg"},
		{Path: "/Download/bill.pdf", Package: "com.example.bank", Kind: "download", User: 10},
	} {
		f.Time = old
		dev.RecordFile(f, []byte("data of "+f.Path))
	}
	hear(t, e, saved)
	return e, dev, saved, apps
}

func hear(t *testing.T, e *env, saved *savedfiles.Store) (news []string) {
	t.Helper()
	err := e.m.Do(t.Context(), func(c *deviceapi.Client) error {
		return saved.Hear(t.Context(), nil, c.FilesRecent, func(f savedfiles.File) { news = append(news, f.Path) })
	})
	if err != nil {
		t.Fatal(err)
	}
	return news
}

func names(l Listing) []string {
	var out []string
	for _, e := range l.Entries {
		out = append(out, e.Name)
	}
	return out
}

func TestAFileShowsItsAppAndTheListIsNarrowedByIt(t *testing.T) {
	t.Parallel()
	e, dev, saved, _ := savedEnv(t)
	const base = "/api/v1/files"
	var l Listing
	e.json(http.MethodGet, base+"?path=/Download", "", http.StatusOK, &l)
	for _, x := range l.Entries {
		want := map[string]string{"bill.pdf": "com.example.bank", "cat.jpg": "com.example.chat"}[x.Name]
		if (x.Saved != nil) != (want != "") || x.Saved != nil && x.Saved.App != want {
			t.Errorf("%s: %+v", x.Name, x.Saved)
		}
	}
	for q, want := range map[string][]string{
		"&app=com.example.bank": {"bill.pdf"}, "&kind=saved": {"cat.jpg"}, "&app=com.example.bank&kind=saved": nil, "&app=com.example.bank@10": nil,
		"&app=com.example.bank@10&profile=10": {"bill.pdf"},
	} {
		var l Listing
		e.json(http.MethodGet, base+"?path=/Download"+q, "", http.StatusOK, &l)
		if !slices.Equal(names(l), want) || l.Total != len(want) {
			t.Errorf("%s: %v of %d", q, names(l), l.Total)
		}
	}
	e.json(http.MethodGet, base+"?path=/Download&app=no+app", "", http.StatusUnprocessableEntity, nil)

	e.json(http.MethodPost, base+"/rename", `{"path":"/Download/bill.pdf","name":"May.pdf"}`, http.StatusOK, nil)
	e.json(http.MethodPost, base+"/move", `{"from":"/Download/May.pdf","to":"/Documents/May.pdf"}`, http.StatusOK, nil)
	var i Info
	e.json(http.MethodGet, base+"/stat?path=/Documents/May.pdf", "", http.StatusOK, &i)
	if i.Saved == nil || i.Saved.App != "com.example.bank" || i.Saved.Kind != "download" {
		t.Errorf("a moved file is of %+v", i.Saved)
	}
	var all SavedList
	e.json(http.MethodGet, base+"/saved?app=com.example.bank", "", http.StatusOK, &all)
	if len(all.Files) != 2 || len(all.Apps) != 3 {
		t.Errorf("%+v", all)
	}
	e.json(http.MethodDelete, base+"?path=/Documents/May.pdf", "", http.StatusOK, nil)
	if _, ok := saved.Get(t.Context(), 0, "/Documents/May.pdf"); ok {
		t.Error("a deleted file is remembered")
	}
	if err := e.m.Do(t.Context(), func(c *deviceapi.Client) error {
		_, err := c.DeleteFile(t.Context(), "/Download/cat.jpg", false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.json(http.MethodGet, base+"?path=/Download", "", http.StatusOK, &l)
	if _, ok := saved.Get(t.Context(), 0, "/Download/cat.jpg"); ok {
		t.Error("a file its app deleted is remembered")
	}
	if news := hear(t, e, saved); len(news) != 0 {
		t.Errorf("what the panel did is news: %v", news)
	}
	dev.RecordFile(deviceapi.SavedFile{Path: "/Download/new.pdf", Kind: "print"}, []byte("x"))
	if news := hear(t, e, saved); !slices.Equal(news, []string{"/Download/new.pdf"}) {
		t.Errorf("%v", news)
	}
}

func TestAnUploadIsNoNews(t *testing.T) {
	t.Parallel()
	e, _, saved, _ := savedEnv(t)
	if code, _, b := e.raw(http.MethodPut, "/api/v1/files/content?path=/Download/up.pdf", strings.NewReader("mine"), 4); code != http.StatusOK && code != http.StatusCreated {
		t.Fatal(code, string(b))
	}
	if news := hear(t, e, saved); len(news) != 0 {
		t.Error(news)
	}
}

func TestAFileGoesToAServerApp(t *testing.T) {
	t.Parallel()
	e, _, _, apps := savedEnv(t)
	const to = "/api/v1/files/send"
	var got Sent
	e.json(http.MethodPost, to, `{"path":"/Documents/print.pdf","app":"archive","waitSeconds":5}`, http.StatusOK, &got)
	if got.Name != "print.pdf" || !got.Taken || apps.got["print.pdf"] != "data of /Documents/print.pdf" {
		t.Errorf("%+v %v", got, apps.got)
	}
	for body, want := range map[string]int{
		`{"path":"/Documents","app":"archive"}`: http.StatusUnprocessableEntity, `{"path":"/Documents/none","app":"archive"}`: http.StatusNotFound,
		`{"path":"/../etc/passwd","app":"archive"}`: http.StatusUnprocessableEntity, `{"path":"/Documents/print.pdf","app":"far"}`: http.StatusConflict,
		`{"path":"/Documents/print.pdf","app":"busy"}`: http.StatusConflict, `{"path":"/Documents/print.pdf","app":"wiki"}`: http.StatusConflict,
	} {
		if code, b := e.Do(http.MethodPost, to, body); code != want {
			t.Errorf("%s: %d %s", body, code, b)
		}
	}
	_, b := e.Do(http.MethodGet, "/api/v1/files/takers", "")
	if !strings.Contains(b, `"archive"`) {
		t.Error(b)
	}
}

func TestAProfileThatStoppedKeepsWhatIsKnownOfItsFiles(t *testing.T) {
	t.Parallel()
	e, dev, saved, _ := savedEnv(t)
	dev.StopUser(10)
	const at = "/api/v1/files?path=/Download/bill.pdf&profile=10"
	e.json(http.MethodGet, strings.Replace(at, "files?", "files/stat?", 1), "", http.StatusNotFound, nil)
	e.Do(http.MethodDelete, at, "")
	if _, ok := saved.Get(t.Context(), 10, "/Download/bill.pdf"); !ok {
		t.Error("the app of a file is forgotten with the stop of its profile")
	}
}
