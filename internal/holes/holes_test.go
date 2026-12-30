package holes_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/holes"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

type entry struct {
	modified string
	doc      map[string]any
}

// database is OSV and CISA's list on loopback.
type database struct {
	srv     *httptest.Server
	mu      sync.Mutex
	has     map[string][]string
	docs    map[string]entry
	attacks []string
	paged   bool
	down    bool
	noList  bool
	asked   []string
	texts   []string
	heads   []http.Header
}

func newDatabase(t *testing.T) *database {
	d := &database{has: map[string][]string{}, docs: map[string]entry{}}
	d.srv = httptest.NewServer(http.HandlerFunc(d.serve))
	t.Cleanup(d.srv.Close)
	return d
}

func (d *database) serve(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.heads = append(d.heads, r.Header.Clone())
	if d.down {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	switch r.URL.Path {
	case "/attacks":
		if d.noList {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		list := []map[string]string{{"cveID": "CVE-2000-1"}, {"cveID": "CVE-2001-0001"}}
		for _, id := range d.attacks {
			list = append(list, map[string]string{"cveID": id})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"vulnerabilities": list})
	case "/v1/querybatch":
		b, _ := io.ReadAll(r.Body)
		var in struct {
			Queries []struct {
				Package struct{ Name, Ecosystem string }
				Version string
				Token   string `json:"page_token"`
			}
		}
		if json.Unmarshal(b, &in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		results := []map[string]any{}
		for _, q := range in.Queries {
			at := q.Package.Ecosystem + " " + q.Package.Name + " " + q.Version
			d.asked = append(d.asked, at)
			res, vulns := map[string]any{}, []map[string]string{}
			ids := d.has[at]
			if d.paged && len(ids) > 1 && q.Token == "" {
				ids, res["next_page_token"] = ids[:1], "more"
			} else if q.Token != "" {
				ids = ids[1:]
			}
			for _, id := range ids {
				vulns = append(vulns, map[string]string{"id": id, "modified": d.docs[id].modified})
			}
			if len(vulns) > 0 {
				res["vulns"] = vulns
			}
			results = append(results, res)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
	default:
		id := strings.TrimPrefix(r.URL.Path, "/v1/vulns/")
		d.texts = append(d.texts, id)
		e, ok := d.docs[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(e.doc)
	}
}

func (d *database) set(f func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f()
}

func (d *database) taken() (asked, texts []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	asked, texts = d.asked, d.texts
	d.asked, d.texts = nil, nil
	return asked, texts
}

// hole adds one to the database: at says "npm name version", severity and fixed may be empty.
func (d *database) hole(id, at, severity, fixed string, aliases ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f := strings.Fields(at)
	events := []map[string]string{{"introduced": "0"}}
	if fixed != "" {
		events = append(events, map[string]string{"fixed": fixed})
	}
	doc := map[string]any{
		"id": id, "aliases": aliases, "summary": "About \u202e" + id, "affected": []map[string]any{{
			"package": map[string]string{"ecosystem": f[0], "name": f[1]}, "ranges": []map[string]any{{"type": "SEMVER", "events": events}},
		}},
	}
	if severity != "" {
		doc["database_specific"] = map[string]any{"severity": severity}
	}
	d.docs[id] = entry{"2026-12-01T00:00:00Z", doc}
	d.has[at] = append(d.has[at], id)
}

type hands struct {
	told    []holes.HoleThing
	cleared []string
	given   []holes.HoleThing
	allow   bool
	err     error
}

func (h *hands) Tell(_ context.Context, t holes.HoleThing) error {
	h.told = append(h.told, t)
	return nil
}

func (h *hands) Clear(_ context.Context, kind, id string) error {
	h.cleared = append(h.cleared, kind+" "+id)
	return nil
}

func (h *hands) Give(_ context.Context, t holes.HoleThing, byOwner bool) (string, error) {
	if h.err != nil {
		return "", h.err
	}
	if !h.allow && !byOwner {
		return "", holes.ErrNoAgent
	}
	h.given = append(h.given, t)
	return fmt.Sprintf("chat_%d", len(h.given)), nil
}

type env struct {
	t      *testing.T
	db     *database
	hands  *hands
	svc    *holes.Service
	now    time.Time
	things []holes.Thing
	broken error
	off    bool
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{t: t, db: newDatabase(t), hands: &hands{}, now: time.Unix(1_800_000_000, 0)}
	e.svc = holes.New(holes.Options{
		Q: st.Q, Hands: e.hands, Client: e.db.srv.Client(), OSV: e.db.srv.URL, Attacks: e.db.srv.URL + "/attacks",
		Now: func() time.Time { return e.now }, On: func(context.Context) bool { return !e.off },
		Sources: []holes.Source{holes.SourceFunc(func(context.Context) ([]holes.Thing, error) { return e.things, e.broken })},
	})
	return e
}

func (e *env) tick(after time.Duration) {
	e.t.Helper()
	e.now = e.now.Add(after)
	if err := e.svc.Tick(e.t.Context()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) report() holes.HolesReport {
	e.t.Helper()
	r, err := e.svc.Report(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) only() holes.HoleThing {
	e.t.Helper()
	r := e.report()
	if len(r.Things) != 1 {
		e.t.Fatalf("%+v", r.Things)
	}
	return r.Things[0]
}

func npm(at ...string) []holes.Package {
	var out []holes.Package
	for _, x := range at {
		name, version, _ := strings.Cut(x, " ")
		out = append(out, holes.Package{Ecosystem: holes.NPM, Name: name, Version: version, Pinned: true})
	}
	return out
}

func widget(id string, at ...string) holes.Thing {
	return holes.Thing{Kind: holes.KindWidget, ID: id, Name: "The " + id, Packages: npm(at...)}
}

func TestOnlyNamesAndVersionsAreSent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.things = []holes.Thing{widget("secret-slug", "a 1.0.0", "a 1.0.0"), widget("other", "a 1.0.0")}
	e.things[0].Packages = append(e.things[0].Packages, holes.Package{Ecosystem: holes.NPM, Name: "@home/own", Version: "1.0.0", Private: true})
	e.tick(0)
	asked, _ := e.db.taken()
	if want := []string{"npm a 1.0.0"}; !slices.Equal(asked, want) {
		t.Fatalf("asked %v", asked)
	}
	for _, h := range e.db.heads {
		for name, v := range h {
			if text := strings.ToLower(name + strings.Join(v, "")); strings.Contains(text, "popcan") || strings.Contains(text, "cookie") || strings.Contains(text, "authorization") || strings.Contains(text, "referer") {
				t.Errorf("a head says who asks: %s", text)
			}
		}
	}
	if x := e.report().Things; x[0].Private+x[1].Private != 1 || x[0].State != holes.StateUnchecked {
		t.Fatalf("%+v", x)
	}
}

func TestWhatIsKnownIsSaidPlainly(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.db.paged = true
	e.db.hole("GHSA-crit-0001", "npm a 1.0.0", "CRITICAL", "1.0.2", "CVE-2026-0001")
	e.db.hole("GHSA-high-0001", "npm a 1.0.0", "HIGH", "1.0.1")
	e.db.hole("GHSA-crit-0002", "npm b 1.0.0", "CRITICAL", "")
	e.things = []holes.Thing{widget("open", "a 1.0.0"), widget("quiet", "b 1.0.0"), widget("none", "c 1.0.0"), widget("part", "c 1.0.0")}
	e.things[3].NotRead = []string{"native parts"}
	before := e.report()
	if before.Checked != 0 || !slices.ContainsFunc(before.Things, func(x holes.HoleThing) bool { return x.State == holes.StateUnchecked && x.Unchecked == 1 }) {
		t.Fatalf("before the first look: %+v", before)
	}
	e.tick(0)
	r := e.report()
	states := map[string]string{}
	for _, x := range r.Things {
		states[x.ID] = x.State + " " + x.Do
	}
	if want := map[string]string{"open": "open version", "quiet": "quiet wait", "none": "none ", "part": "unchecked "}; fmt.Sprint(states) != fmt.Sprint(want) {
		t.Fatalf("%v", states)
	}
	a := r.Things[0]
	if len(a.Holes) != 2 || a.Holes[0].ID != "GHSA-crit-0001" || a.Holes[0].Fixed != "1.0.2" || !a.Holes[0].Urgent || a.Holes[1].Urgent {
		t.Fatalf("%+v", a.Holes)
	}
	if strings.ContainsRune(a.Holes[0].Title, '\u202e') {
		t.Error("the words of the database are not cleaned")
	}
	if r.Checked != e.now.Unix() || r.Problem != "" || len(e.hands.told) != 1 || e.hands.told[0].ID != "open" {
		t.Fatalf("%+v, told %+v", r, e.hands.told)
	}
}

func TestOneHoleUnderTwoNamesIsOne(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.db.hole("GO-2026-0001", "Go example.com/m 1.1.0", "", "1.2.0", "CVE-2026-0002")
	e.db.hole("GHSA-same-0001", "Go example.com/m 1.1.0", "CRITICAL", "1.2.1", "CVE-2026-0002")
	e.things = []holes.Thing{{Kind: holes.KindPopcan, ID: holes.KindPopcan, Name: "Popcan", Packages: []holes.Package{{Ecosystem: holes.Go, Name: "example.com/m", Version: "1.1.0"}}}}
	e.hands.allow = true
	e.tick(0)
	x := e.only()
	if len(x.Holes) != 1 || x.Holes[0].ID != "GHSA-same-0001" || x.Holes[0].Fixed != "1.2.1" || !slices.Equal(x.Holes[0].Aliases, []string{"CVE-2026-0002", "GO-2026-0001"}) || x.Do != holes.DoUpdate {
		t.Fatalf("%+v", x)
	}
	if len(e.hands.given) != 0 || len(e.hands.told) != 1 {
		t.Fatal("Popcan's own hole went to an agent")
	}
	if _, err := e.svc.Give(t.Context(), holes.KindPopcan, holes.KindPopcan); !errors.Is(err, holes.ErrNothing) {
		t.Fatal(err)
	}
}

func TestADayWithoutTheNetworkKeepsWhatIsKnown(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.db.hole("GHSA-crit-0001", "npm a 1.0.0", "CRITICAL", "1.0.2")
	e.things = []holes.Thing{widget("w", "a 1.0.0")}
	e.tick(0)
	first := e.report().Checked
	e.db.taken()
	e.tick(time.Hour)
	if asked, _ := e.db.taken(); len(asked) != 0 {
		t.Fatalf("asked twice a day: %v", asked)
	}
	e.db.set(func() { e.db.down = true })
	e.now = e.now.Add(24 * time.Hour)
	if e.svc.Tick(t.Context()) == nil {
		t.Fatal("a failed look says nothing")
	}
	if r := e.report(); r.Checked != first || r.Problem != holes.ProblemAway || r.Things[0].State != holes.StateOpen || r.Things[0].Checked != first {
		t.Fatalf("%+v", r)
	}
	e.db.set(func() { e.db.down = false })
	e.tick(10 * time.Minute)
	if asked, _ := e.db.taken(); len(asked) != 0 {
		t.Fatal("asked again before an hour")
	}
	e.tick(time.Hour)
	if r := e.report(); r.Checked != e.now.Unix() || r.Problem != "" {
		t.Fatalf("%+v", r)
	}
	if len(e.hands.told) != 1 {
		t.Fatalf("told %d times", len(e.hands.told))
	}
}

func TestATextIsReadAgainOnlyWhenItChanged(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.db.hole("GHSA-high-0001", "npm a 1.0.0", "HIGH", "")
	e.things = []holes.Thing{widget("w", "a 1.0.0")}
	e.tick(0)
	e.db.taken()
	e.tick(25 * time.Hour)
	if asked, texts := e.db.taken(); len(asked) != 1 || len(texts) != 0 {
		t.Fatalf("%v %v", asked, texts)
	}
	e.db.set(func() {
		x := e.db.docs["GHSA-high-0001"]
		x.modified, x.doc["withdrawn"] = "2026-12-02T00:00:00Z", "2026-12-02T00:00:00Z"
		e.db.docs["GHSA-high-0001"] = x
	})
	e.tick(25 * time.Hour)
	if x := e.only(); x.State != holes.StateNone {
		t.Fatalf("a withdrawn hole stays: %+v", x)
	}
}

func TestNewPackagesAreAskedAboutAlone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.things = []holes.Thing{widget("w", "a 1.0.0")}
	e.tick(0)
	e.db.taken()
	e.things = append(e.things, widget("x", "b 1.0.0"))
	e.tick(10 * time.Minute)
	if asked, _ := e.db.taken(); !slices.Equal(asked, []string{"npm b 1.0.0"}) {
		t.Fatalf("asked %v", asked)
	}
	if err := e.svc.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !e.report().Looking {
		t.Error("the owner's wish is not shown")
	}
	e.tick(10 * time.Minute)
	if asked, _ := e.db.taken(); len(asked) != 2 || e.report().Looking {
		t.Fatalf("asked %v", asked)
	}
}

func TestOffAsksNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.off = true
	e.things = []holes.Thing{widget("w", "a 1.0.0")}
	e.tick(0)
	if err := e.svc.Look(t.Context()); !errors.Is(err, holes.ErrOff) {
		t.Fatal(err)
	}
	if e.svc.Closes(t.Context(), "a", "1.0.1") || len(e.db.heads) != 0 || e.report().On {
		t.Fatal("the network was asked")
	}
}

func TestAHoleUsedInAttacksIsUrgent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.db.noList = true
	e.db.hole("GHSA-low0-0001", "npm a 1.0.0", "LOW", "", "CVE-2026-0003")
	e.things = []holes.Thing{widget("w", "a 1.0.0")}
	e.tick(0)
	if r := e.report(); r.Problem != "" || r.Checked == 0 || r.Attacks != 0 || r.Things[0].State != holes.StateQuiet {
		t.Fatalf("without the list: %+v", r)
	}
	e.db.set(func() { e.db.noList, e.db.attacks = false, []string{"CVE-2026-0003"} })
	e.tick(2 * time.Hour)
	if x := e.only(); x.State != holes.StateOpen || !x.Holes[0].Attacked || x.Do != holes.DoWait || len(e.hands.told) != 1 {
		t.Fatalf("%+v", x)
	}
}

func TestPutAwayComesBackForANewHoleOnly(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.db.hole("GHSA-crit-0001", "npm a 1.0.0", "CRITICAL", "1.0.2", "CVE-2026-0001")
	e.things = []holes.Thing{widget("w", "a 1.0.0")}
	e.tick(0)
	if err := e.svc.PutAway(t.Context(), holes.KindWidget, "w"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.PutAway(t.Context(), holes.KindWidget, "nobody"); !errors.Is(err, holes.ErrNotFound) {
		t.Fatal(err)
	}
	e.tick(25 * time.Hour)
	if x := e.only(); !x.Away || len(x.Holes) != 1 || len(e.hands.told) != 1 || len(e.hands.cleared) != 1 {
		t.Fatalf("%+v %+v", x, e.hands)
	}
	e.db.set(func() { e.db.attacks = []string{"CVE-2026-0001"} })
	e.tick(25 * time.Hour)
	if x := e.only(); x.Away || len(e.hands.told) != 2 {
		t.Fatalf("used in attacks since then: %+v", x)
	}
	e.things = []holes.Thing{widget("w", "a 1.0.2")}
	e.tick(10 * time.Minute)
	if x := e.only(); x.State != holes.StateNone || len(e.hands.cleared) != 2 {
		t.Fatalf("closed: %+v %v", x, e.hands.cleared)
	}
}

func TestAnAgentGetsTheTaskOnceAndTheOwnerHearsWhenItFails(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.hands.allow = true
	e.db.hole("GHSA-crit-0001", "npm a 1.0.0", "CRITICAL", "1.0.2")
	e.things = []holes.Thing{widget("w", "a 1.0.0"), widget("x", "a 1.0.0")}
	e.hands.err = holes.ErrLater
	e.tick(0)
	if len(e.hands.told)+len(e.hands.given) != 0 {
		t.Fatal("a thing somebody edits was not left alone")
	}
	e.hands.err = nil
	e.tick(10 * time.Minute)
	if len(e.hands.given) != 1 {
		t.Fatalf("%d agents at once", len(e.hands.given))
	}
	e.tick(10 * time.Minute)
	e.tick(10 * time.Minute)
	if len(e.hands.given) != 2 || len(e.hands.told) != 0 || e.report().Things[0].Chat == "" {
		t.Fatalf("%+v", e.hands)
	}
	e.tick(holes.Given)
	if len(e.hands.given) != 2 || len(e.hands.told) != 2 || e.hands.told[0].Chat == "" {
		t.Fatalf("%+v", e.hands)
	}
	e.tick(holes.Given)
	if len(e.hands.told) != 2 {
		t.Fatal("told again and again")
	}
}

func TestTheOwnerGivesAlsoAQuietHole(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.db.hole("GHSA-high-0001", "npm a 1.0.0", "HIGH", "1.0.1")
	e.things = []holes.Thing{widget("w", "a 1.0.0")}
	e.tick(0)
	chat, err := e.svc.Give(t.Context(), holes.KindWidget, "w")
	if err != nil || chat != "chat_1" || e.only().Chat != chat {
		t.Fatalf("%q %v", chat, err)
	}
}

func TestOnlyTheNamedVersionClosesAHole(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.db.hole("GHSA-crit-0001", "npm a 1.0.0", "CRITICAL", "1.0.2", "CVE-2026-0001")
	e.db.hole("MAL-2026-1", "npm bad 1.0.0", "", "1.0.1")
	e.db.hole("GHSA-crit-0003", "npm c 1.0.0", "CRITICAL", "1.0.1")
	e.db.hole("MAL-2026-2", "npm c 1.0.1", "", "")
	e.db.hole("GHSA-crit-0004", "npm d 1.0.0", "CRITICAL", "1.0.1")
	e.db.set(func() { e.db.has["npm d 1.0.1"] = []string{"GHSA-crit-0004"} })
	e.things = []holes.Thing{widget("w", "a 1.0.0", "bad 1.0.0", "c 1.0.0", "d 1.0.0", "e 1.0.0")}
	e.tick(0)
	for at, want := range map[string]bool{
		"a 1.0.2": true, "a 1.0.3": false, "a 1.0.1": false, "bad 1.0.1": false, "c 1.0.1": false, "d 1.0.1": false, "e 1.0.1": false, "unknown 1.0.0": false,
	} {
		name, version, _ := strings.Cut(at, " ")
		if got := e.svc.Closes(t.Context(), name, version); got != want {
			t.Errorf("%s closes: %v", at, got)
		}
	}
	e.db.set(func() { e.db.down = true })
	if e.svc.Closes(t.Context(), "a", "1.0.2") {
		t.Error("without an answer the version is taken")
	}
}

func TestAListThatCannotBeReadForgetsNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.db.hole("GHSA-crit-0001", "npm a 1.0.0", "CRITICAL", "1.0.2")
	e.things = []holes.Thing{widget("w", "a 1.0.0")}
	e.tick(0)
	e.broken = io.ErrUnexpectedEOF
	e.now = e.now.Add(25 * time.Hour)
	if e.svc.Tick(t.Context()) == nil {
		t.Fatal("nothing said")
	}
	e.broken = nil
	if r := e.report(); r.Problem != holes.ProblemThings || r.Things[0].State != holes.StateOpen || len(e.hands.cleared) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestOneTextThatMakesNoSenseStopsNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.db.set(func() { e.db.has["npm a 1.0.0"] = []string{"GHSA-gone-0001"} })
	e.things = []holes.Thing{widget("w", "a 1.0.0")}
	e.tick(0)
	if x := e.only(); e.report().Problem != "" || len(x.Holes) != 1 || x.Holes[0].Severity != holes.SeverityUnknown || x.State != holes.StateQuiet {
		t.Fatalf("%+v", x)
	}
}
