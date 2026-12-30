package doors

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
	"github.com/popcan-app/popcan/internal/backup/clouds/onedrive"
	"github.com/popcan-app/popcan/internal/backup/clouds/onedrive/onedrivetest"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/backup/rest"
	"github.com/popcan-app/popcan/internal/backup/webdav/webdavtest"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type rig struct {
	*Doors
	w    *cloudtest.World
	kept []string
	no   error
}

func rigged(t *testing.T) *rig {
	t.Helper()
	r := &rig{w: onedrivetest.New(t)}
	door := rest.New(time.Now)
	t.Cleanup(door.Close)
	r.Doors = New(Options{
		Door: door, Cloud: r.w.Client(), Now: time.Now, Providers: map[clouds.Cloud]clouds.Provider{clouds.OneDrive: onedrive.New(r.w.Client())},
		Clients: map[clouds.Cloud]clouds.Client{clouds.OneDrive: {ID: "id"}},
		Renew: func(id string, was, now engine.Secret) error {
			if r.no == nil {
				r.kept = append(r.kept, id+" "+was.Open()+" "+now.Open())
			}
			return r.no
		},
	})
	return r
}

func place(id, grant string) places.Place {
	return places.Place{ID: id, Kind: places.KindOneDrive, Account: onedrivetest.Account, Grant: engine.NewSecret(grant), Server: "aaaaaaaa"}
}

func TestARenewedSignInServesEveryPieceOfWork(t *testing.T) {
	r, ctx := rigged(t), t.Context()
	first := r.w.Auth.Grant()
	must(t, r.Knock(ctx, place("p", first)))
	if len(r.kept) != 1 || !strings.HasPrefix(r.kept[0], "p "+first+" ") {
		t.Fatalf("kept %q", r.kept)
	}
	asked := r.w.Auth.Asked()
	must(t, r.Knock(ctx, place("p", first)))
	_, _, now := cut3(r.kept[0])
	must(t, r.Knock(ctx, place("p", now)))
	if r.w.Auth.Asked() != asked || len(r.at) != 1 {
		t.Errorf("tokens were asked for %d more times by %d drives", r.w.Auth.Asked()-asked, len(r.at))
	}
	if used, total := r.Room(place("p", now)); total == 0 || used > total {
		t.Errorf("room %d of %d", used, total)
	}
	r.w.Auth.TakeBack()
	if err := r.Knock(ctx, place("p", now)); !errors.Is(err, engine.ErrSignedOut) {
		t.Fatalf("after it was taken back: %v", err)
	}
	again := r.w.Auth.Grant()
	r.w.Auth.Allow()
	if err := r.Knock(ctx, place("p", now)); !errors.Is(err, engine.ErrSignedOut) {
		t.Errorf("the old sign-in works again: %v", err)
	}
	if h, err := r.held(place("p", again)); err != nil || !h.was[of(engine.NewSecret(first))] {
		t.Errorf("work that began before the new sign-in would open another drive: %v", err)
	}
}

func cut3(s string) (a, b, c string) {
	f := strings.Fields(s)
	return f[0], f[1], f[2]
}

func TestASignInThatCannotBeKeptIsNotUsed(t *testing.T) {
	r := rigged(t)
	r.no = errors.New("the disk is full")
	p := place("p", r.w.Auth.Grant())
	if err := r.Knock(t.Context(), p); err == nil {
		t.Fatal("it was used")
	}
	r.no = nil
	must(t, r.Knock(t.Context(), p))
	if len(r.kept) != 1 {
		t.Errorf("kept %q", r.kept)
	}
}

func TestANoteSaysWhatTheFoldersAre(t *testing.T) {
	r, ctx := rigged(t), t.Context()
	p := place("p", r.w.Auth.Grant())
	reach, err := r.Reach(ctx, p, "popcan")
	must(t, err)
	if reach.Pack != 64 || reach.Why() != nil || !strings.HasPrefix(reach.URL, "rest:http://"+rest.Host+":8000/") || len(reach.Ends) != 1 || len(reach.Files)+len(reach.Env) != 0 {
		t.Errorf("%+v", reach)
	}
	if _, total := r.Room(p); total == 0 {
		t.Error("work on a place does not ask for its room")
	}
	h, err := r.held(p)
	must(t, err)
	files, err := h.drive.Area(ctx, "popcan-aaaaaaaa/popcan")
	must(t, err)
	must(t, way{Files: files, drive: h.drive}.Put(ctx, "config", 4, strings.NewReader("true")))
	if !slices.ContainsFunc(r.w.Paths(), func(s string) bool { return strings.HasSuffix(s, readme) }) {
		t.Errorf("%q", r.w.Paths())
	}
}

func TestWhereAPasswordGoes(t *testing.T) {
	w := webdavtest.New(t, true)
	home := func(address string) places.Place {
		return places.Place{ID: "w", Kind: places.KindWebDAV, Address: address, User: webdavtest.User, Password: engine.NewSecret("wrong"), Server: "aaaaaaaa"}
	}
	d := New(Options{WebDAV: func(string) *http.Client { return w.Client() }, Now: time.Now})
	if err := d.Knock(t.Context(), home("https://cloud.example.com")); !errors.Is(err, places.ErrSignIn) || !errors.Is(err, engine.ErrRefused) {
		t.Errorf("a wrong password: %v", err)
	}
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	srv.Config.ErrorLog = nil
	open := func(address string, allow func(netip.Addr) bool) error {
		ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
		defer stop()
		return New(Options{Allow: allow, Now: time.Now}).Knock(ctx, home(address))
	}
	all := func(netip.Addr) bool { return true }
	if err := open(srv.URL, all); !errors.Is(err, places.ErrCertificate) {
		t.Errorf("a certificate nobody vouches for: %v", err)
	}
	if err := open(srv.URL, func(netip.Addr) bool { return false }); !errors.Is(err, places.ErrAddress) {
		t.Errorf("an address that is not allowed: %v", err)
	}
	for _, a := range []string{"1.1.1.1", "[64:ff9b::101:101]", "[2002:101:101::1]", "[2606:4700::5efe:101:101]"} {
		if err := open("http://"+a, all); !errors.Is(err, places.ErrAddress) {
			t.Errorf("a password in plain words to the internet at %s: %v", a, err)
		}
	}
	if _, err := PublicClient().Get(srv.URL); !errors.Is(err, places.ErrAddress) {
		t.Errorf("a cloud at home: %v", err)
	}
	if c, ok := client(all).Transport.(guarded).RoundTripper.(*http.Transport); !ok || c.TLSClientConfig.MinVersion < tls.VersionTLS12 {
		t.Error("an old TLS is taken")
	}
}
