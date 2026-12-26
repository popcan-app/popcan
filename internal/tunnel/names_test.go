package tunnel

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	ownApps   = "https://apps.example.net"
	zoneApps  = "https://example.com"
	wildRoute = `{"hostname":"*.example.com","service":"http://127.0.0.1:8082"}`
)

type labels struct {
	mu  sync.Mutex
	m   map[string]string
	err error
}

func (l *labels) all(context.Context) (map[string]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.m, l.err
}

// withApps is a connected tunnel with two apps whose names are not made yet.
func withApps(t *testing.T) (*rig, *labels) {
	t.Helper()
	r := setUp(t)
	l := &labels{m: map[string]string{"notes": "notes", "photos": "gallery"}}
	r.d.Names = l.all
	_ = r.settings.Set(t.Context(), appsOrigin, ownApps)
	if err := r.Connect(t.Context(), choice); err != nil {
		t.Fatal(err)
	}
	return r, l
}

func (r *rig) hosts() []string {
	out := []string{}
	r.cloud.see(func() {
		for _, e := range r.cloud.records {
			out = append(out, e.Name)
		}
	})
	slices.Sort(out)
	return out
}

func (r *rig) names(t *testing.T) AppNames {
	t.Helper()
	n, err := r.AppNames(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *rig) open(t *testing.T, on bool) {
	t.Helper()
	if err := r.OpenApps(t.Context(), on); err != nil {
		t.Fatal(err)
	}
	r.keepNames(t.Context())
}

func TestEveryAppHasARecordAsLongAsItIsThere(t *testing.T) {
	t.Parallel()
	r, l := withApps(t)
	r.keepNames(t.Context())
	if got := r.hosts(); !slices.Equal(got, []string{"pages.example.com", "popcan.example.com"}) || strings.Contains(r.cloud.ingress, "8082") {
		t.Fatal("apps have names before the owner wants it", got, r.cloud.ingress)
	}
	r.open(t, true)
	if got := r.hosts(); !slices.Equal(got, []string{"notes.example.com", "pages.example.com", "photos.example.com", "popcan.example.com"}) {
		t.Fatal(got)
	}
	if !strings.Contains(r.cloud.ingress, `{"hostname":"pages.example.com","service":"http://127.0.0.1:8081"},`+wildRoute+`,{"service":"http_status:404"}`) {
		t.Fatal(r.cloud.ingress)
	}
	if n := r.names(t); !n.On || n.Problem != "" || len(n.Names) != 2 || !n.Names[1].Made || n.Names[1].App != "gallery" || r.settings.Get(t.Context(), appsOrigin) != zoneApps {
		t.Fatalf("%+v", n)
	}
	n := len(r.cloud.calls)
	r.keepNames(t.Context())
	if len(r.cloud.calls) != n {
		t.Fatal("asks Cloudflare although nothing changed", r.cloud.calls[n:])
	}
	l.m = map[string]string{"photos": "gallery", "wiki": "wiki"}
	r.keepNames(t.Context())
	if got := r.hosts(); !slices.Equal(got, []string{"pages.example.com", "photos.example.com", "popcan.example.com", "wiki.example.com"}) {
		t.Fatal(got)
	}
	l.err = errors.New("the database is busy")
	r.keepNames(t.Context())
	if got := r.hosts(); len(got) != 4 {
		t.Fatal("an app nobody could read lost its name", got)
	}
	l.err = nil
	r.open(t, false)
	if got := r.hosts(); !slices.Equal(got, []string{"pages.example.com", "popcan.example.com"}) || strings.Contains(r.cloud.ingress, "8082") {
		t.Fatal(got, r.cloud.ingress)
	}
	if n := r.names(t); n.On || n.Leaving || len(n.Names) != 0 || r.settings.Get(t.Context(), appsOrigin) != ownApps {
		t.Fatalf("%+v %v", n, r.settings.m)
	}
}

func TestANameTheOwnerUsesStaysTheirs(t *testing.T) {
	t.Parallel()
	r, _ := withApps(t)
	theirs := entry{ID: strings.Repeat("9", 32), Type: "A", Name: "photos.example.com", Content: "192.0.2.1"}
	r.cloud.see(func() { r.cloud.records = append(r.cloud.records, theirs) })
	r.open(t, true)
	if !r.NameTaken(t.Context(), theirs.Name) || r.NameLeads(t.Context(), theirs.Name) || !r.NameLeads(t.Context(), "notes.example.com") || r.NameTaken(t.Context(), "notes.example.com") {
		t.Fatalf("%+v", r.names(t))
	}
	r.open(t, false)
	if !slices.Contains(r.cloud.records, theirs) || r.NameTaken(t.Context(), theirs.Name) {
		t.Fatal(r.cloud.records)
	}
	r.open(t, true)
	if err := r.Disconnect(t.Context(), "", false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.cloud.records, []entry{theirs}) || r.settings.Get(t.Context(), appsOrigin) != ownApps {
		t.Fatal(r.cloud.records, r.settings.m)
	}
	if rows, err := r.d.Q.TunnelNames(t.Context()); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}

	r, _ = withApps(t)
	r.cloud.see(func() { r.cloud.records = append(r.cloud.records, theirs) })
	r.open(t, true)
	r.cloud.see(func() {
		r.cloud.records = slices.DeleteFunc(r.cloud.records, func(e entry) bool { return e.ID == theirs.ID || e.Name == "notes.example.com" })
	})
	r.keepNames(t.Context())
	if got := r.hosts(); len(got) != 2 {
		t.Fatal(got)
	}
	if err := r.LookAgain(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	r.keepNames(t.Context())
	if got := r.hosts(); len(got) != 4 || r.NameTaken(t.Context(), theirs.Name) {
		t.Fatal("what the owner deleted does not come back", got)
	}
}

func TestANameIsMadeOnceThoughTheServerStopped(t *testing.T) {
	t.Parallel()
	r, _ := withApps(t)
	r.open(t, true)
	for _, host := range []string{"notes.example.com", "photos.example.com"} {
		if err := r.d.Q.TunnelNamePut(t.Context(), db.TunnelNamePutParams{Host: host, App: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if r.NameLeads(t.Context(), "notes.example.com") {
		t.Fatal("a name without a record leads here")
	}
	r.keepNames(t.Context())
	if got := r.hosts(); len(got) != 4 || !r.NameLeads(t.Context(), "notes.example.com") {
		t.Fatal(got)
	}
}

func TestWhatCloudflareRefusesIsSaidAndTriedAgain(t *testing.T) {
	t.Parallel()
	r, _ := withApps(t)
	now := time.Now()
	r.d.Now = func() time.Time { return now }
	r.cloud.see(func() { r.cloud.breaks = "PUT /accounts/" })
	if err := r.OpenApps(t.Context(), true); !errors.Is(err, ErrUnreachable) || r.names(t).On || r.settings.Get(t.Context(), appsOrigin) != ownApps {
		t.Fatal(err)
	}
	r.cloud.see(func() { r.cloud.breaks = "POST /zones/" })
	r.open(t, true)
	if n := r.names(t); n.Problem != "unreachable" || !n.On {
		t.Fatalf("%+v", n)
	}
	r.cloud.see(func() { r.cloud.breaks = "" })
	r.keepNames(t.Context())
	if len(r.hosts()) != 2 {
		t.Fatal("tried again at once")
	}
	now = now.Add(againFirst)
	r.keepNames(t.Context())
	if n := r.names(t); n.Problem != "" || len(r.hosts()) != 4 {
		t.Fatalf("%+v", n)
	}
	r.cloud.see(func() { r.cloud.breaks = "DELETE /zones/" })
	r.open(t, false)
	if n := r.names(t); n.On || !n.Leaving || n.Problem != "unreachable" {
		t.Fatalf("%+v", n)
	}
	r.cloud.see(func() { r.cloud.breaks = "" })
	now = now.Add(againMost)
	r.keepNames(t.Context())
	if n := r.names(t); n.Leaving || len(r.hosts()) != 2 {
		t.Fatalf("%+v", n)
	}
	if strings.Contains(r.log.String(), goodToken) {
		t.Error("the token is in the log")
	}
}

func TestANewTokenForTheNames(t *testing.T) {
	t.Parallel()
	r, _ := withApps(t)
	if err := r.LookAgain(t.Context(), ""); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
	r.open(t, true)
	was, _, _ := r.row(t.Context())
	for token, want := range map[string]error{strangeToken: ErrZone, "short": ErrToken, "unknown_token-for-the-tests": ErrToken} {
		if err := r.LookAgain(t.Context(), token); !errors.Is(err, want) {
			t.Errorf("%s: %v", token, err)
		}
	}
	if now, _, _ := r.row(t.Context()); now.TokenSecret != was.TokenSecret {
		t.Fatal("a token that does not work is kept")
	}
	if err := r.LookAgain(t.Context(), goodToken); err != nil {
		t.Fatal(err)
	}
	if now, _, _ := r.row(t.Context()); now.TokenSecret == was.TokenSecret {
		t.Fatal("the new token is not kept")
	}
	if _, err := r.d.Secrets.Value(t.Context(), was.TokenSecret, reader); err == nil {
		t.Error("the old token is still there")
	}
}

func TestTheOwnersWishGoesBeforeNames(t *testing.T) {
	t.Parallel()
	r, _ := withApps(t)
	r.open(t, true)
	inside, waits := make(chan struct{}), make(chan error, 1)
	r.d.Names = func(ctx context.Context) (map[string]string, error) {
		close(inside)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	go r.keepNames(t.Context())
	<-inside
	go func() { waits <- r.Disconnect(t.Context(), "", false) }()
	if err := <-waits; err != nil || len(r.hosts()) != 0 {
		t.Fatal(err, r.hosts())
	}
}

func TestAnAppIsNeverShownWithoutTLS(t *testing.T) {
	t.Parallel()
	r, _ := withApps(t)
	r.open(t, true)
	h := r.HTTPS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for host, want := range map[string]int{"notes.example.com": http.StatusPermanentRedirect, "wiki.example.com": http.StatusNoContent} {
		req := httptest.NewRequest(http.MethodGet, "http://"+host+"/", nil)
		req.RemoteAddr = "127.0.0.1:5"
		req.Header.Set("X-Forwarded-Proto", "http")
		req.Header.Set("Cf-Ray", "1")
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, req); w.Code != want {
			t.Errorf("%s: %d", host, w.Code)
		}
	}
}

func TestWhileThePartIsOffCloudflareIsLeftAlone(t *testing.T) {
	t.Parallel()
	r, l := withApps(t)
	r.open(t, true)
	r.d.AppsOn = func(context.Context) bool { return false }
	l.m = nil
	n := len(r.cloud.calls)
	r.keepNames(t.Context())
	if got := r.hosts(); len(got) != 4 || len(r.cloud.calls) != n {
		t.Fatal("a server with a restored backup takes the names of the first one away", got, r.cloud.calls[n:])
	}
	if err := r.Disconnect(t.Context(), "", false); err != nil || len(r.hosts()) != 0 {
		t.Fatal(err, r.hosts())
	}
}

func TestTheNameOfThePanelIsNeverAnApps(t *testing.T) {
	t.Parallel()
	r, _ := withApps(t)
	_ = r.settings.Set(t.Context(), "server.origin", "https://elsewhere.example.net")
	for host, want := range map[string]bool{"popcan.example.com": true, "pages.example.com": true, "notes.example.com": false, "": false} {
		if got := r.NameTaken(t.Context(), host); got != want {
			t.Errorf("%q: %v", host, got)
		}
	}
}

func TestLookingAgainTakesNoNameAway(t *testing.T) {
	t.Parallel()
	r, _ := withApps(t)
	theirs := entry{ID: strings.Repeat("9", 32), Type: "A", Name: "photos.example.com", Content: "192.0.2.1"}
	r.cloud.see(func() { r.cloud.records = append(r.cloud.records, theirs) })
	r.open(t, true)
	r.cloud.see(func() { r.cloud.breaks = "GET /zones/" })
	if err := r.LookAgain(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	r.keepNames(t.Context())
	if n := r.names(t); n.Problem != "unreachable" || !r.NameLeads(t.Context(), "notes.example.com") || !r.NameTaken(t.Context(), theirs.Name) {
		t.Fatalf("%+v", n)
	}
	r.cloud.see(func() { r.cloud.breaks = "" })
	if err := r.LookAgain(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	r.keepNames(t.Context())
	if n := r.names(t); n.Problem != "" || len(r.hosts()) != 4 || !r.NameLeads(t.Context(), "notes.example.com") || !r.NameTaken(t.Context(), theirs.Name) {
		t.Fatalf("%+v %v", n, r.hosts())
	}
}

func TestARecordWhoseIdIsAnOldOneGoesWithItsApp(t *testing.T) {
	t.Parallel()
	r, l := withApps(t)
	r.open(t, true)
	if err := r.d.Q.TunnelNamePut(t.Context(), db.TunnelNamePutParams{Host: "notes.example.com", App: "notes", Record: strings.Repeat("7", 32)}); err != nil {
		t.Fatal(err)
	}
	l.m = map[string]string{"photos": "gallery"}
	r.keepNames(t.Context())
	if got := r.hosts(); slices.Contains(got, "notes.example.com") {
		t.Fatal("after a restore the record of a removed app stays for good", got)
	}
}
