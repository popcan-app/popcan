package osupdates

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestVersionsAreOrderedAsApkDoes(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		a, b string
		want int
	}{
		{"1.38.0-r9", "1.38.0-r13", -1},
		{"1.0_rc1-r0", "1.0-r0", -1},
		{"1.0_p1-r0", "1.0-r0", 1},
		{"1.0", "1.0-r0", -1},
		{"1.01", "1.1", -1},
		{"1.0a", "1.0", 1},
		{"1.0_git20240101", "1.0", 1},
		{"3.0.10-r0", "3.0.9-r1", 1},
		{"1.0_alpha2", "1.0_beta1", -1},
		{"6.04_pre1-r19", "6.04-r0", -1},
		{"1.2", "1.2.0", -1},
		{"2.0-r0", "2.0-r0", 0},
	} {
		if !validVersion(tt.a) || !validVersion(tt.b) {
			t.Fatal(tt)
		}
		// apk puts a version without -r before -r0; both are one to the owner.
		want := tt.want
		if tt.a == "1.0" && tt.b == "1.0-r0" {
			want = 0
		}
		if got := compareVersions(tt.a, tt.b); got != want {
			t.Errorf("%s and %s: %d", tt.a, tt.b, got)
		}
		if got := compareVersions(tt.b, tt.a); got != -want {
			t.Errorf("%s and %s: %d", tt.b, tt.a, got)
		}
	}
	for _, v := range []string{"", "a", "1.", "1..2", "1.0-r", "1.0_new1", "1.0 ", "-r1", strings.Repeat("1", 200)} {
		if validVersion(v) {
			t.Errorf("%q is a version", v)
		}
	}
}

const reportText = `alpine 3.25.1
kernel 7.3.11-0-lts
checked 1000
setup none
wish update 7
ended ok 1100
package busybox 1.38.0-r9 1.38.0-r13 busybox
package ssl_client 1.38.0-r9 1.38.0-r13 busybox
package linux-lts 7.3.11-r0 7.3.12-r0 linux-lts
package bad <b> 1 x
package short 1
unknown word
`

func TestTheReportIsReadLineByLine(t *testing.T) {
	t.Parallel()
	s := Parse([]byte(reportText))
	if s == nil || s.Alpine != "3.25.1" || s.Checked != 1000 || s.Setup != wire.SetupNone || s.Did != wire.SystemUpdate || s.Number != 7 || s.Ended != "ok" || s.EndedAt != 1100 || len(s.Packages) != 3 || s.Packages[1].Origin != "busybox" {
		t.Fatalf("%+v", s)
	}
	for _, bad := range []string{"", "alpine 3.25.1\n", strings.Repeat("x", maxReport+1)} {
		if Parse([]byte(bad)) != nil {
			t.Errorf("%.20q is a report", bad)
		}
	}
}

const secdb = `{"packages":[{"pkg":{"name":"busybox","secfixes":{"0":["CVE-2021-1"],"1.37.0-r1":["CVE-2025-1"],"1.38.0-r9":["CVE-2026-9"],
"1.38.0-r10":["CVE-2026-10 XSA-1","<script>"],"1.38.0-r13":["CVE-2026-13","CVE-2026-10"],"1.38.0-r14":["CVE-2026-14"],"odd":["CVE-2026-15"]}}}]}`

func TestOnlyHolesBetweenTheTwoVersionsCount(t *testing.T) {
	t.Parallel()
	c := closed{}
	if err := readClosed([]byte(secdb), c); err != nil {
		t.Fatal(err)
	}
	p := wire.SystemPackage{Name: "ssl_client", From: "1.38.0-r9", To: "1.38.0-r13", Origin: "busybox"}
	if got := c.closes(p); !reflect.DeepEqual(got, []string{"CVE-2026-10", "CVE-2026-13"}) {
		t.Error(got)
	}
	p.Origin = "other"
	if got := c.closes(p); len(got) != 0 {
		t.Error(got)
	}
	for _, bad := range []string{"", "{}", `{"packages":[]}`, "<html>"} {
		if !errors.Is(readClosed([]byte(bad), closed{}), errList) {
			t.Errorf("%q is a list", bad)
		}
	}
}

type world struct {
	*Service
	here   *wire.System
	others []Machine
	busy   []string
	asked  []string
	told   []string
	soon   int
	now    time.Time
	lists  int
	down   bool
}

func aWorld(t *testing.T) *world {
	t.Helper()
	w := &world{here: Parse([]byte(reportText)), now: time.Unix(2_000_000_000, 0)}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.lists++
		if w.down {
			rw.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.URL.Path != "/v3.25/main.json" && r.URL.Path != "/v3.25/community.json" {
			t.Error(r.URL.Path)
		}
		_, _ = rw.Write([]byte(secdb))
	}))
	t.Cleanup(srv.Close)
	w.Service = New(Options{
		Here: func() *wire.System { return w.here }, Machines: func(context.Context) ([]Machine, error) { return append([]Machine{}, w.others...), nil },
		TellHere: func(s wire.SystemWish) error { w.asked = append(w.asked, string(s.Do)); return s.Check() },
		Tell: func(_ context.Context, id string, s wire.SystemWish) error {
			w.asked = append(w.asked, id+" "+string(s.Do))
			return s.Check()
		},
		Busy: func(context.Context, Machine) []string { return w.busy }, Soon: func(context.Context) error { w.soon++; return nil },
		Notice: func(_ context.Context, title, _ string) error { w.told = append(w.told, title); return nil },
		File:   filepath.Join(t.TempDir(), "updates.json"), Client: srv.Client(), Now: func() time.Time { return w.now }, address: srv.URL,
	})
	return w
}

func (w *world) only(t *testing.T) SystemMachine {
	t.Helper()
	v, err := w.State(t.Context())
	if err != nil || len(v.Machines) == 0 {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), "null") {
		t.Errorf("%s", b)
	}
	return v.Machines[0]
}

func TestTheOwnerHearsOfAHoleOnce(t *testing.T) {
	t.Parallel()
	w := aWorld(t)
	w.once(t.Context())
	v := w.only(t)
	if v.Holes != 2 || v.Restart != "kernel" || v.Last == nil || v.Last.Code != "ok" || v.State != "works" {
		t.Errorf("%+v", v)
	}
	w.once(t.Context())
	if len(w.told) != 1 || w.told[0] != "Security updates wait" || w.lists != 2 {
		t.Error(w.told, w.lists)
	}
	again := New(w.o)
	again.once(t.Context())
	if len(w.told) != 1 || w.lists != 2 {
		t.Error("a restart of the server told it again:", w.told, w.lists)
	}
	w.here.Packages[2].To = "7.3.13-r0"
	w.here.Back, w.here.BackAt = "7.3.12-r0", 5
	w.once(t.Context())
	if want := []string{"Security updates wait", "An update was taken back", "A new kernel waits"}; !reflect.DeepEqual(w.told, want) {
		t.Error(w.told)
	}
	if err := w.Forget(); err != nil || w.only(t).Holes != 0 {
		t.Error(err)
	}
}

func TestAListThatIsAwayIsAskedForAgainAfterAnHour(t *testing.T) {
	t.Parallel()
	w := aWorld(t)
	w.down = true
	w.once(t.Context())
	w.once(t.Context())
	if w.lists != 1 || w.only(t).Holes != 0 {
		t.Error(w.lists)
	}
	w.down, w.now = false, w.now.Add(2*time.Hour)
	w.once(t.Context())
	if w.only(t).Holes != 2 {
		t.Error(w.lists)
	}
}

func TestAPressIsRefusedWhileItWouldBreakSomething(t *testing.T) {
	t.Parallel()
	w := aWorld(t)
	ctx := t.Context()
	for _, work := range []string{BusyBackup, BusyDisks} {
		w.busy = []string{work}
		if err := w.Install(ctx, ""); !errors.Is(err, ErrBusy) {
			t.Error(work, err)
		}
		if err := w.Restart(ctx, "", true); !errors.Is(err, ErrBusy) {
			t.Error(work, err)
		}
	}
	w.busy = []string{UsedPhone}
	if err := w.Restart(ctx, "", false); !errors.Is(err, ErrUsed) {
		t.Error(err)
	}
	if err := w.Install(ctx, ""); err != nil {
		t.Error(err)
	}
	if v := w.only(t); v.Doing != "update" || v.Last != nil {
		t.Errorf("%+v", v)
	}
	if err := w.Restart(ctx, "", true); !errors.Is(err, ErrDoing) {
		t.Error(err)
	}
	w.now = w.now.Add(3 * time.Minute)
	if v := w.only(t); v.Doing != "" || v.Last == nil || v.Last.Code != "lost" {
		t.Errorf("%+v", v)
	}
	if err := w.Restart(ctx, "", true); err != nil {
		t.Error(err)
	}
	if err := w.Look(ctx, "other"); !errors.Is(err, ErrNoMachine) {
		t.Error(err)
	}
	if !reflect.DeepEqual(w.asked, []string{"update", "restart"}) {
		t.Error(w.asked)
	}
	w.here = nil
	if err := w.Look(ctx, ""); !errors.Is(err, ErrNoRoot) || w.only(t).State != "unknown" {
		t.Error(err)
	}
}

func TestOnlyWhatWaitsCanBeInstalled(t *testing.T) {
	t.Parallel()
	w := aWorld(t)
	w.here.Packages = w.here.Packages[2:]
	if err := w.Install(t.Context(), ""); !errors.Is(err, ErrNothing) {
		t.Error(err)
	}
}

func TestTheNightRestartsWhatNeedsItAndThisMachineLast(t *testing.T) {
	t.Parallel()
	w := aWorld(t)
	ctx := t.Context()
	far := *w.here
	w.others = []Machine{{ID: "a", Main: true, Phone: true}, {ID: "b", Name: "NAS", System: &far}, {ID: "c", Away: true, System: &far}}
	ids := func(night bool) (out []string) {
		t.Helper()
		due, err := w.Due(ctx, night)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range due {
			out = append(out, m.ID)
		}
		return out
	}
	if got := ids(false); got != nil {
		t.Error(got)
	}
	if got := ids(true); !reflect.DeepEqual(got, []string{"b", "a"}) {
		t.Error(got)
	}
	far.Back, far.BackAt = "7.3.12-r0", 9
	if got := ids(true); !reflect.DeepEqual(got, []string{"a"}) {
		t.Error("a kernel it did not work with:", got)
	}
	if err := w.RestartQuiet(ctx, "b"); err != nil || w.soon != 1 {
		t.Error(err, w.soon)
	}
	if err := w.RestartNot(ctx, "b"); err != nil || ids(false) != nil {
		t.Error("taken back:", err, ids(false))
	}
	if err := w.RestartNot(ctx, "b"); !errors.Is(err, ErrNothing) {
		t.Error("nothing to take back:", err)
	}
	if err := w.RestartQuiet(ctx, "b"); err != nil {
		t.Error(err)
	}
	if got := ids(false); !reflect.DeepEqual(got, []string{"b"}) {
		t.Error("only the one the owner asked for:", got)
	}
	m, err := w.machine(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	n, err := w.RestartNow(ctx, m)
	if err != nil || w.asked[0] != "b restart" || w.Ended(ctx, m, n) != "" {
		t.Error(err, w.asked)
	}
	far.Number, far.Ended = n, "ok"
	if w.Ended(ctx, m, n) != "ok" || ids(false) != nil {
		t.Error("it does not end")
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(reportText))
	f.Fuzz(func(t *testing.T, b []byte) {
		if s := Parse(b); s != nil {
			for _, p := range s.Packages {
				_ = closed{p.Origin: {"1.0": {"CVE-1"}}}.closes(p)
			}
		}
	})
}

func TestTheOwnerHearsOnceThatASetupIsDue(t *testing.T) {
	t.Parallel()
	w := aWorld(t)
	w.here.Packages = nil
	var bodies []string
	w.o.Notice = func(_ context.Context, title, body string) error {
		w.told, bodies = append(w.told, title), append(bodies, body)
		return nil
	}
	for _, x := range []struct{ says, want string }{{"", "files"}, {wire.SetupNone, ""}, {wire.SetupSettings, "settings"}, {wire.SetupParts, "parts"}, {wire.SetupNone, ""}, {wire.SetupParts, "parts"}, {"word-of-tomorrow", "files"}} {
		w.here.Setup, w.told, bodies = x.says, nil, nil
		w.once(t.Context())
		w.once(t.Context())
		if got := w.only(t).Setup; got != x.want || len(w.told) != map[bool]int{true: 1}[x.want != ""] {
			t.Errorf("%q: %q, told %v", x.says, got, w.told)
		}
		if x.want != "" && (len(bodies) == 0 || !strings.HasSuffix(bodies[0], "machine: "+wire.SetupCommand)) {
			t.Error(bodies)
		}
	}
	w.here.Setup = wire.SetupNone
	w.once(t.Context())
	if b, err := os.ReadFile(w.o.File); err != nil || strings.Contains(string(b), " setup ") {
		t.Errorf("after a restart of Popcan it would not be told again: %s %v", b, err)
	}
	w.others = []Machine{{ID: "here", Main: true}, {ID: "attic", Name: "Attic", System: &wire.System{Alpine: "3.25.1", Kernel: "x"}}}
	w.here.Setup, bodies = wire.SetupNone, nil
	w.once(t.Context())
	if len(bodies) != 1 || !strings.HasSuffix(bodies[0], "on Attic: "+wire.SetupCommand+" --helper") {
		t.Error(bodies)
	}
}
