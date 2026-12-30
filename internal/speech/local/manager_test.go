package local_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/speech/local"
	"github.com/popcan-app/popcan/internal/speech/local/engine"
	"github.com/popcan-app/popcan/internal/speech/local/engine/enginetest"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	oldImage = "ghcr.io/popcan-app/voice@sha256:old"
	newImage = "ghcr.io/popcan-app/voice@sha256:new"
)

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// world is the internet, the disk, the engine and the database around a Manager.
type world struct {
	t     *testing.T
	srv   *httptest.Server
	dir   string
	st    *store.Store
	box   *enginetest.Containers
	eng   *engine.Engine
	fixed bool
	rel   release

	mu    sync.Mutex
	files map[string][]byte
	asked map[string]int
	odd   func(w http.ResponseWriter, r *http.Request, b []byte) bool
	m     *local.Manager
	end   func()
}

type release struct {
	version, image string
	err            error
}

func (r release) Newest(context.Context) (string, string, error) { return r.version, r.image, r.err }

func (w *world) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	b, ok := w.files[r.URL.Path]
	w.asked[r.URL.Path]++
	odd := w.odd
	w.mu.Unlock()
	if odd != nil && odd(rw, r, b) {
		return
	}
	if !ok {
		http.NotFound(rw, r)
		return
	}
	http.ServeContent(rw, r, "", time.Time{}, bytes.NewReader(b))
}

func (w *world) on(odd func(http.ResponseWriter, *http.Request, []byte) bool) {
	w.mu.Lock()
	w.odd = odd
	w.mu.Unlock()
}

func (w *world) times(path string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.asked[path]
}

func (w *world) put(name string, b []byte) string {
	w.mu.Lock()
	w.files["/"+name] = b
	w.mu.Unlock()
	return w.srv.URL + "/" + name
}

type obj = map[string]any

func (w *world) model(name, kind, terms string, body []byte) obj {
	var z bytes.Buffer
	g := gzip.NewWriter(&z)
	_, _ = g.Write(body)
	_ = g.Close()
	f := obj{"file": name + ".bin", "bytes": len(body), "sha256": sum(body), "urls": []string{w.put(name+".gz", z.Bytes())}, "packed": obj{"encoding": "gzip", "bytes": z.Len(), "sha256": sum(z.Bytes())}}
	m := obj{"name": name, "kind": kind, "licence": "MIT", "author": "Maker of " + name, "link": "https://example.com/" + name, "files": []obj{f}}
	if terms != "" {
		m["terms"] = terms
	}
	return m
}

func (w *world) voice(id, model string) obj {
	s := []byte("sample " + id)
	w.put("samples/"+id+".opus", s)
	return obj{"id": id, "name": strings.ToUpper(id), "model": model, "card": obj{"voice": id}, "sample": obj{"file": id + ".opus", "bytes": len(s), "sha256": sum(s)}}
}

// list has English and German with one model for both, and Lithuanian, which only the maker with terms speaks.
func (w *world) list(version string, change func(l obj)) []byte {
	terms := []byte("Be kind.")
	big := bytes.Repeat([]byte("0123456789abcdef"), 40<<10)
	for i := range big {
		big[i] ^= byte(i * 7 >> 3)
	}
	l := obj{
		"format": 1, "version": version, "samples": w.srv.URL + "/samples/", "always": []string{"vad"},
		"terms": obj{"kind": obj{"title": "Kindness", "url": w.put("terms.txt", terms), "bytes": len(terms), "sha256": sum(terms)}},
		"models": []obj{
			w.model("vad", "always", "", []byte("vad")), w.model("en-de", "recognizer", "", big), w.model("lt", "recognizer", "", []byte("lt hears")),
			w.model("amy", "voice", "", []byte("amy speaks")), w.model("bob", "voice", "", []byte("bob speaks")), w.model("many", "voice", "kind", []byte("many speak")),
		},
		"languages": []obj{
			{"code": "en", "name": "English", "native": "English", "understood": obj{"models": []string{"en-de"}}, "voices": []obj{w.voice("en-amy", "amy"), w.voice("en-bob", "bob"), w.voice("en-many", "many")}},
			{"code": "de", "name": "German", "native": "Deutsch", "understood": obj{"models": []string{"en-de"}}, "voices": []obj{w.voice("de-many", "many")}},
			{"code": "lt", "name": "Lithuanian", "native": "Lietuviu", "understood": obj{"models": []string{"lt"}}, "voices": []obj{w.voice("lt-many", "many")}},
		},
	}
	if change != nil {
		change(l)
	}
	b, err := json.Marshal(l)
	if err != nil {
		w.t.Fatal(err)
	}
	return b
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, files: map[string][]byte{}, asked: map[string]int{}}
	w.srv = httptest.NewTLSServer(w)
	t.Cleanup(w.srv.Close)
	// Sockets have short names.
	dir, err := os.MkdirTemp("", "sp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	w.dir = dir
	if w.st, err = store.Open(t.Context(), ":memory:"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.st.Close() })
	first := w.list("1.0.0", nil)
	w.box = &enginetest.Containers{Remote: map[string][]byte{oldImage: first}, Text: "a word about the weather"}
	restore := local.Ship(oldImage, first)
	t.Cleanup(restore)
	w.start()
	t.Cleanup(func() { w.end() })
	return w
}

// start is a start of Popcan; the one before has to be ended.
func (w *world) start() {
	w.t.Helper()
	used, trial := local.Sockets(w.dir)
	w.eng = engine.New(engine.Options{Containers: w.box, Sockets: used, Trial: trial, Wait: 5 * time.Second})
	m, err := local.Open(w.t.Context(), local.Options{
		Q: w.st.Q, Dir: w.dir, Programs: w.eng, Releases: &w.rel, Client: w.srv.Client(), Fixed: func(context.Context) bool { return w.fixed },
		Retry: func(int) time.Duration { return 5 * time.Millisecond }, GiveUp: 300 * time.Millisecond,
	})
	if err != nil {
		w.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx) }()
	w.m, w.end = m, func() { cancel(); <-done; m.Close() }
}

func (w *world) restart() {
	w.end()
	w.start()
}

func (w *world) ended(id string) local.Job {
	w.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if j, err := w.m.Job(w.t.Context(), id); err != nil {
			w.t.Fatal(err)
		} else if j.Ended != 0 && j.Status != local.Running {
			return j
		}
	}
	w.t.Fatal("the job does not end")
	return local.Job{}
}

func (w *world) add(terms []string, codes ...string) local.Job {
	w.t.Helper()
	a := local.Add{Terms: terms}
	for _, c := range codes {
		a.Choices = append(a.Choices, local.Choice{Language: c})
	}
	j, err := w.m.Add(w.t.Context(), a)
	if err != nil {
		w.t.Fatal(err)
	}
	return w.ended(j.ID)
}

func (w *world) mustAdd(terms []string, codes ...string) {
	w.t.Helper()
	if j := w.add(terms, codes...); j.Status != local.Done {
		w.t.Fatalf("%+v", j)
	}
}

// set is what the program sees, by name.
func (w *world) set(version string) []string {
	found, _ := os.ReadDir(filepath.Join(w.dir, "sets", version))
	out := []string{}
	for _, e := range found {
		out = append(out, e.Name())
	}
	return out
}

func (w *world) kept(sub string) int {
	found, err := os.ReadDir(filepath.Join(w.dir, sub))
	if err != nil {
		w.t.Fatal(err)
	}
	return len(found)
}

func TestTheListOfThisReleaseIsGood(t *testing.T) {
	b, err := os.ReadFile("languages.json")
	if err != nil {
		t.Fatal(err)
	}
	l, err := local.ParseList(b)
	if err != nil || len(l.Languages) < 70 {
		t.Fatal(err)
	}
}

func TestAnEvilListIsRefused(t *testing.T) {
	w := newWorld(t)
	file := func(l obj) obj { return l["models"].([]obj)[1]["files"].([]obj)[0] }
	for name, change := range map[string]func(l obj){
		"a way out":        func(l obj) { file(l)["file"] = "../../popcan.db" },
		"an absolute path": func(l obj) { file(l)["file"] = "/etc/passwd" },
		"a card":           func(l obj) { file(l)["file"] = "x.voice.json" },
		"http":             func(l obj) { file(l)["urls"] = []string{"http://example.com/x"} },
		"a file address":   func(l obj) { file(l)["urls"] = []string{"file:///etc/passwd"} },
		"a password":       func(l obj) { file(l)["urls"] = []string{"https://a:b@example.com/x"} },
		"no checksum":      func(l obj) { file(l)["sha256"] = "" },
		"too large":        func(l obj) { file(l)["bytes"] = int64(1) << 40 },
		"no size":          func(l obj) { file(l)["bytes"] = 0 },
		"a bad page":       func(l obj) { l["models"].([]obj)[1]["link"] = "javascript:alert(1)" },
		"unknown terms":    func(l obj) { l["models"].([]obj)[1]["terms"] = "none" },
		"unknown model":    func(l obj) { l["always"] = []string{"none"} },
		"a bad version":    func(l obj) { l["version"] = "../1" },
		"another format":   func(l obj) { l["format"] = 2 },
		"the same file":    func(l obj) { file(l)["file"] = "vad.bin" },
		"a bad voice":      func(l obj) { l["languages"].([]obj)[0]["voices"].([]obj)[0]["id"] = "../x" },
		"a bad sample":     func(l obj) { l["languages"].([]obj)[0]["voices"].([]obj)[0]["sample"].(obj)["file"] = "../x" },
	} {
		if _, err := local.ParseList(w.list("1.0.0", change)); !errors.Is(err, local.ErrInvalid) {
			t.Error(name, err)
		}
	}
	if _, err := local.ParseList(w.list("1.0.0", nil)); err != nil {
		t.Fatal(err)
	}
}

func FuzzParseList(f *testing.F) {
	f.Add([]byte(`{"format":1,"version":"1.0.0","samples":"https://a/","always":[],"models":[],"languages":[{"code":"en","name":"E","native":"E","voices":[]}]}`))
	f.Fuzz(func(_ *testing.T, b []byte) { _, _ = local.ParseList(b) })
}

func TestALanguageComesWithItsVoiceAndOnlyOnce(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	p, err := w.m.Plan(ctx, local.Wish{Browser: []string{"en-US", "xx", "de_DE", "en"}})
	if err != nil || len(p.Choices) != 2 || p.Choices[0].Code != "en" || p.Choices[1].Code != "de" || p.Program == 0 || !p.Fits {
		t.Fatalf("%+v %v", p, err)
	}
	one, err := w.m.Plan(ctx, local.Wish{Choices: []local.Choice{{Language: "en"}}})
	if err != nil || one.Hearing != p.Hearing || one.Voices >= p.Voices || len(one.Terms) != 0 || len(p.Terms) != 1 || p.Terms[0].ID != "kind" {
		t.Fatalf("a shared model does not count once: %+v %v", one, err)
	}
	if none, err := w.m.Plan(ctx, local.Wish{Choices: []local.Choice{}, Browser: []string{"en"}}); err != nil || len(none.Choices) != 0 || none.Bytes != 0 {
		t.Fatalf("an empty choice became a proposal: %+v %v", none, err)
	}
	w.mustAdd(nil, "en")
	if got := w.m.Understood(); !slices.Equal(got, []string{"en"}) || w.m.Voices()["en"] != "en-amy" {
		t.Fatal(got, w.m.Voices())
	}
	if got := w.set("1.0.0"); !slices.Equal(got, []string{"amy.bin", "en-amy.voice.json", "en-de.bin", "vad.bin"}) {
		t.Fatal(got)
	}
	if n := w.kept("parts"); n != 0 {
		t.Fatal("something is left of the downloads", n)
	}
	if d, err := w.m.Language(ctx, "de"); err != nil || d.Own != nil || !d.Hearing.Here || d.Hearing.Bytes != 0 {
		t.Fatalf("%+v %v", d, err)
	}
	c, err := w.m.Components(ctx)
	if err != nil || c.State != "ready" || c.Version != "1.0.0" || len(c.Credits) != 3 || !slices.Contains(w.box.Starts(), local.TrialRole) {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestTermsAreShownAndAcceptedFirst(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	lt := []local.Choice{{Language: "lt"}}
	if _, err := w.m.Add(ctx, local.Add{Choices: lt}); !errors.Is(err, local.ErrTerms) || w.times("/many.gz") != 0 {
		t.Fatal(err)
	}
	if got, err := w.m.Terms(ctx, "kind"); err != nil || got.Text != "Be kind." || got.Title != "Kindness" {
		t.Fatalf("%+v %v", got, err)
	}
	w.mustAdd([]string{"kind"}, "lt")
	if d, _ := w.m.Language(ctx, "de"); d.Voices[0].Terms != "" || !d.Voices[0].Here {
		t.Fatalf("accepted terms are asked for again: %+v", d.Voices[0])
	}
	w.mustAdd(nil, "de")
}

func TestAMakerLeavesWithItsEntriesInTheList(t *testing.T) {
	w := newWorld(t)
	w.mustAdd([]string{"kind"}, "en", "lt")
	if _, err := w.m.Change(t.Context(), "en", local.Change{Voice: new("en-bob")}); !errors.Is(err, local.ErrMissing) {
		t.Fatal(err)
	}
	w.rel = release{version: "1.1.0", image: newImage}
	w.box.Set(func(c *enginetest.Containers) {
		c.Remote[newImage] = w.list("1.1.0", func(l obj) {
			l["terms"] = obj{}
			l["models"] = l["models"].([]obj)[:5]
			g := l["languages"].([]obj)
			g[0]["voices"] = g[0]["voices"].([]obj)[:2]
			g[1]["voices"], g[2]["voices"] = []obj{}, []obj{}
		})
	})
	w.update(local.Done)
	if got := w.m.Voices(); !maps.Equal(got, map[string]string{"en": "en-amy"}) || !slices.Equal(w.m.Understood(), []string{"en", "lt"}) {
		t.Fatal(got, w.m.Understood())
	}
	if got := w.set("1.1.0"); slices.Contains(got, "many.bin") || len(w.set("1.0.0")) != 0 {
		t.Fatal(got)
	}
	if p, err := w.m.Plan(t.Context(), local.Wish{Browser: []string{"de"}}); err != nil || len(p.Terms) != 0 || p.Choices[0].Voice != nil {
		t.Fatalf("%+v %v", p, err)
	}
}

func (w *world) update(want local.JobStatus) local.Job {
	w.t.Helper()
	c, err := w.m.Look(w.t.Context())
	if err != nil || !c.Newer {
		w.t.Fatalf("%+v %v", c, err)
	}
	j, err := w.m.Update(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	if j = w.ended(j.ID); j.Status != want {
		w.t.Fatalf("%+v", j)
	}
	return j
}

func TestAWrongFileIsNeverUsed(t *testing.T) {
	w := newWorld(t)
	w.on(func(rw http.ResponseWriter, r *http.Request, b []byte) bool {
		if r.URL.Path != "/en-de.gz" {
			return false
		}
		b = bytes.Clone(b)
		b[len(b)/2] ^= 1
		_, _ = rw.Write(b)
		return true
	})
	if j := w.add(nil, "en"); j.Status != local.Failed || j.Code != "changed" {
		t.Fatalf("%+v", j)
	}
	if len(w.m.Understood()) != 0 || len(w.box.Runs()) != 0 || len(w.set("1.0.0")) != 0 {
		t.Fatal("something of it is used")
	}
	w.on(func(rw http.ResponseWriter, r *http.Request, b []byte) bool {
		if r.URL.Path == "/en-de.gz" {
			_, _ = rw.Write(append(bytes.Clone(b), 'x'))
			return true
		}
		return false
	})
	if j := w.add(nil, "en"); j.Status != local.Failed || j.Code != "changed" {
		t.Fatalf("a file that is too long: %+v", j)
	}
	w.on(nil)
	w.mustAdd(nil, "en")
}

func TestADownloadGoesOnWhereItWasCut(t *testing.T) {
	w := newWorld(t)
	var ranges []string
	cuts := 3
	w.on(func(rw http.ResponseWriter, r *http.Request, b []byte) bool {
		if r.URL.Path != "/en-de.gz" {
			return false
		}
		ranges = append(ranges, r.Header.Get("Range"))
		if cuts--; cuts < 0 {
			return false
		}
		from := 0
		_, _ = fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from)
		rw.Header().Set("Content-Length", strconv.Itoa(len(b)-from))
		if from > 0 {
			rw.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(b)-1, len(b)))
			rw.WriteHeader(http.StatusPartialContent)
		}
		_, _ = rw.Write(b[from : from+100])
		_ = http.NewResponseController(rw).Flush()
		panic(http.ErrAbortHandler)
	})
	w.mustAdd(nil, "en")
	if !slices.Equal(ranges, []string{"", "bytes=100-", "bytes=200-", "bytes=300-"}) {
		t.Fatal(ranges)
	}
}

func TestWithoutANetworkAJobSaysSoAndLeavesWhatWorks(t *testing.T) {
	w := newWorld(t)
	w.mustAdd(nil, "en")
	w.on(func(http.ResponseWriter, *http.Request, []byte) bool { panic(http.ErrAbortHandler) })
	if j := w.add([]string{"kind"}, "lt"); j.Status != local.Failed || j.Code != "network" {
		t.Fatalf("%+v", j)
	}
	if !slices.Equal(w.m.Understood(), []string{"en"}) {
		t.Fatal(w.m.Understood())
	}
	if _, err := w.m.Sample(t.Context(), "en-bob"); !errors.Is(err, local.ErrSource) {
		t.Fatal(err)
	}
	w.on(nil)
	if s, err := w.m.Sample(t.Context(), "en-bob"); err != nil || string(s.Data) != "sample en-bob" {
		t.Fatal(s, err)
	}
}

func TestACancelledDownloadLeavesNothing(t *testing.T) {
	w := newWorld(t)
	w.mustAdd(nil, "en")
	files := w.kept("files")
	held := make(chan struct{})
	w.on(func(rw http.ResponseWriter, r *http.Request, b []byte) bool {
		if r.URL.Path != "/many.gz" {
			return false
		}
		rw.Header().Set("Content-Length", strconv.Itoa(len(b)))
		_, _ = rw.Write(b[:5])
		_ = http.NewResponseController(rw).Flush()
		close(held)
		<-r.Context().Done()
		return true
	})
	j, err := w.m.Add(t.Context(), local.Add{Choices: []local.Choice{{Language: "lt"}}, Terms: []string{"kind"}})
	if err != nil {
		t.Fatal(err)
	}
	<-held
	if err := w.m.RemoveLanguage(t.Context(), "lt"); !errors.Is(err, local.ErrBusy) {
		t.Fatal(err)
	}
	if err := w.m.Remove(t.Context()); !errors.Is(err, local.ErrBusy) {
		t.Fatal(err)
	}
	if j, err = w.m.StopJob(t.Context(), j.ID); err != nil || j.Status != local.Stopped {
		t.Fatalf("%+v %v", j, err)
	}
	for end := time.Now().Add(5 * time.Second); w.kept("files") != files || w.kept("parts") != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("what was cancelled stays", w.kept("files"), files, w.kept("parts"))
		}
	}
	w.on(nil)
	w.mustAdd(nil, "lt")
}

func TestAResetTakesEverythingAwayDuringADownload(t *testing.T) {
	w := newWorld(t)
	w.mustAdd(nil, "en")
	held := make(chan struct{})
	w.on(func(rw http.ResponseWriter, r *http.Request, b []byte) bool {
		if r.URL.Path != "/many.gz" {
			return false
		}
		rw.Header().Set("Content-Length", strconv.Itoa(len(b)))
		_, _ = rw.Write(b[:5])
		_ = http.NewResponseController(rw).Flush()
		close(held)
		<-r.Context().Done()
		return true
	})
	if _, err := w.m.Add(t.Context(), local.Add{Choices: []local.Choice{{Language: "lt"}}, Terms: []string{"kind"}}); err != nil {
		t.Fatal(err)
	}
	<-held
	for _, table := range []string{"speech_languages", "speech_terms", "speech_jobs"} {
		if _, err := w.st.DB.ExecContext(t.Context(), "DELETE FROM "+table); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.m.Forget(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.on(nil)
	if j := w.add([]string{"kind"}, "lt"); j.Status != local.Done {
		t.Fatalf("%+v", j)
	}
	if got := w.m.Understood(); !slices.Equal(got, []string{"lt"}) || slices.Contains(w.set("1.0.0"), "amy.bin") || w.kept("parts") != 0 {
		t.Fatal(got, w.set("1.0.0"), w.kept("parts"))
	}
	if jobs, err := w.st.Q.SpeechJobs(t.Context()); err != nil || len(jobs) != 1 {
		t.Fatal(jobs, err)
	}
}

func TestARestartGoesOnWithTheDownload(t *testing.T) {
	w := newWorld(t)
	held := make(chan struct{}, 1)
	w.on(func(rw http.ResponseWriter, r *http.Request, b []byte) bool {
		if r.URL.Path != "/en-de.gz" {
			return false
		}
		rw.Header().Set("Content-Length", strconv.Itoa(len(b)))
		_, _ = rw.Write(b[:200])
		_ = http.NewResponseController(rw).Flush()
		held <- struct{}{}
		<-r.Context().Done()
		return true
	})
	j, err := w.m.Add(t.Context(), local.Add{Choices: []local.Choice{{Language: "en"}}})
	if err != nil {
		t.Fatal(err)
	}
	<-held
	part := func() bool {
		found, _ := filepath.Glob(filepath.Join(w.dir, "parts", "*"))
		return slices.ContainsFunc(found, func(p string) bool { st, err := os.Stat(p); return err == nil && st.Size() == 200 })
	}
	for end := time.Now().Add(5 * time.Second); !part(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("nothing arrived")
		}
	}
	w.end()
	from := ""
	w.on(func(_ http.ResponseWriter, r *http.Request, _ []byte) bool {
		if r.URL.Path == "/en-de.gz" {
			from = r.Header.Get("Range")
		}
		return false
	})
	w.start()
	if j = w.ended(j.ID); j.Status != local.Done || from == "" {
		t.Fatalf("%+v %q", j, from)
	}
	w.restart()
	if !slices.Equal(w.m.Understood(), []string{"en"}) || w.m.Voices()["en"] != "en-amy" {
		t.Fatal(w.m.Understood(), w.m.Voices())
	}
}

func TestModelsThatAreGoneAfterARestoreComeBack(t *testing.T) {
	w := newWorld(t)
	w.mustAdd(nil, "en")
	w.end()
	if err := errors.Join(os.RemoveAll(filepath.Join(w.dir, "files")), os.RemoveAll(filepath.Join(w.dir, "sets"))); err != nil {
		t.Fatal(err)
	}
	w.box.Set(func(c *enginetest.Containers) { c.Images = nil })
	w.start()
	for end := time.Now().Add(20 * time.Second); len(w.m.Understood()) != 1 || len(w.m.Voices()) != 1; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("they do not come back")
		}
	}
}

func TestWithoutRoomNothingIsFetched(t *testing.T) {
	w := newWorld(t)
	w.mustAdd(nil, "en")
	w.end()
	t.Cleanup(local.Spare(1 << 61))
	w.start()
	ctx := t.Context()
	p, err := w.m.Plan(ctx, local.Wish{Choices: []local.Choice{{Language: "de"}}})
	if err != nil || p.Fits {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := w.m.Add(ctx, local.Add{Terms: []string{"kind"}, Choices: []local.Choice{{Language: "de"}}}); !errors.Is(err, local.ErrSpace) {
		t.Fatal(err)
	}
	if n := w.kept("parts"); n != 0 || !slices.Equal(w.m.Understood(), []string{"en"}) || w.m.Voices()["en"] != "en-amy" {
		t.Fatal(n, w.m.Understood(), w.m.Voices())
	}
	w.rel = release{version: "1.1.0", image: newImage}
	w.box.Set(func(c *enginetest.Containers) {
		c.Remote[newImage] = w.list("1.1.0", func(l obj) {
			l["models"].([]obj)[3] = w.model("amy", "voice", "", []byte("another amy"))
		})
	})
	if j := w.update(local.Failed); j.Code != local.CodeSpace {
		t.Fatalf("%+v", j)
	}
	if got := w.m.Understood(); !slices.Equal(got, []string{"en"}) {
		t.Fatal(got)
	}
}

func TestAListThatCannotBeReadIsReplaced(t *testing.T) {
	w := newWorld(t)
	w.mustAdd(nil, "en")
	w.end()
	if err := w.st.Q.UseSpeechProgram(t.Context(), db.UseSpeechProgramParams{Image: oldImage, List: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	w.start()
	for end := time.Now().Add(20 * time.Second); len(w.m.Understood()) != 1; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it does not come back")
		}
	}
}

func TestRemovingInUseLeavesNoCardWithoutItsVoice(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	w.mustAdd([]string{"kind"}, "en", "lt")
	w.mustAdd(nil, "de")
	if err := w.m.RemoveVoice(ctx, "de-many"); !errors.Is(err, local.ErrUsed) {
		t.Fatal(err)
	}
	if err := w.m.RemoveLanguage(ctx, "en"); err != nil {
		t.Fatal(err)
	}
	if got := w.set("1.0.0"); !slices.Contains(got, "en-de.bin") || slices.Contains(got, "amy.bin") || slices.Contains(got, "en-amy.voice.json") {
		t.Fatal("German needs the model and nobody the voice", got)
	}
	if err := errors.Join(w.m.RemoveLanguage(ctx, "de"), w.m.RemoveLanguage(ctx, "lt")); err != nil {
		t.Fatal(err)
	}
	if got := w.set("1.0.0"); len(got) != 0 || w.kept("files") != 0 {
		t.Fatal(got)
	}
	if err := w.m.Remove(ctx); err != nil {
		t.Fatal(err)
	}
	if c, _ := w.m.Components(ctx); c.State != "none" || len(w.box.Removed()) != 1 {
		t.Fatalf("%+v", c)
	}
}

func TestAVersionThatFailsItsTrialLeavesTheOldOne(t *testing.T) {
	w := newWorld(t)
	w.mustAdd(nil, "en")
	w.rel = release{version: "1.1.0", image: newImage}
	w.box.Set(func(c *enginetest.Containers) { c.Remote[newImage], c.Bad = w.list("1.1.0", nil), newImage })
	if j := w.update(local.Back); j.Code != "trial" || j.From != "1.0.0" || j.To != "1.1.0" {
		t.Fatalf("%+v", j)
	}
	c, _ := w.m.Components(t.Context())
	if c.Version != "1.0.0" || c.Update == nil || !slices.Equal(w.m.Understood(), []string{"en"}) || !slices.Equal(w.box.Removed(), []string{newImage}) || len(w.set("1.1.0")) != 0 || len(w.set("1.0.0")) == 0 {
		t.Fatalf("%+v %v", c, w.box.Removed())
	}
	if began, err := w.m.Night(t.Context()); err != nil || began {
		t.Fatal("a version that failed is tried again at night", err)
	}
	w.box.Set(func(c *enginetest.Containers) { c.Bad = "" })
	w.update(local.Done)
	if c, _ := w.m.Components(t.Context()); c.Version != "1.1.0" || c.Newer || c.Update != nil || len(w.set("1.0.0")) != 0 {
		t.Fatalf("%+v", c)
	}
	w.restart()
	if c, _ := w.m.Components(t.Context()); c.Version != "1.1.0" || c.State != "ready" {
		t.Fatalf("%+v", c)
	}
}

func TestTheNightKeepsAFixedVersion(t *testing.T) {
	w := newWorld(t)
	w.rel = release{version: "1.1.0", image: newImage}
	w.box.Set(func(c *enginetest.Containers) { c.Remote[newImage] = w.list("1.1.0", nil) })
	if began, err := w.m.Night(t.Context()); began || err != nil {
		t.Fatal("something is looked for before anything is here", err)
	}
	w.mustAdd(nil, "en")
	w.fixed = true
	if began, err := w.m.Night(t.Context()); began || err != nil {
		t.Fatal(err)
	}
	w.fixed = false
	if began, err := w.m.Night(t.Context()); !began || err != nil {
		t.Fatal(err)
	}
}

func TestWithoutAnEngineNothingIsPromised(t *testing.T) {
	w := newWorld(t)
	w.box.Set(func(c *enginetest.Containers) { c.Dead = true })
	if _, err := w.m.Add(t.Context(), local.Add{Choices: []local.Choice{{Language: "en"}}}); !errors.Is(err, local.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := w.m.Plan(t.Context(), local.Wish{Browser: []string{"en"}}); err != nil {
		t.Fatal(err)
	}
}

func TestTheLanguageOfATag(t *testing.T) {
	for tag, want := range map[string]string{"pt-BR": "pt", "nb": "no", "nn_NO": "no", "zh-HK": "yue", "iw": "he", "EN": "en", "": ""} {
		if got := local.Code(tag); got != want {
			t.Error(tag, got)
		}
	}
	if !local.Newer("1.10.0", "1.9.9") || local.Newer("1.0.0", "1.0.0") {
		t.Fatal("versions")
	}
}
