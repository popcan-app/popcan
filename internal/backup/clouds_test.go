package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
	"github.com/popcan-app/popcan/internal/backup/clouds/dropbox"
	"github.com/popcan-app/popcan/internal/backup/clouds/dropbox/dropboxtest"
	"github.com/popcan-app/popcan/internal/backup/clouds/google"
	"github.com/popcan-app/popcan/internal/backup/clouds/google/googletest"
	"github.com/popcan-app/popcan/internal/backup/clouds/onedrive"
	"github.com/popcan-app/popcan/internal/backup/clouds/onedrive/onedrivetest"
	"github.com/popcan-app/popcan/internal/backup/doors"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
	way "github.com/popcan-app/popcan/internal/backup/rest"
	"github.com/popcan-app/popcan/internal/backup/webdav/webdavtest"
	"github.com/popcan-app/popcan/internal/machines/shelf"
)

var skyClients = map[clouds.Cloud]clouds.Client{clouds.Google: {ID: "g", Secret: engine.NewSecret("s")}, clouds.Dropbox: {ID: "d"}, clouds.OneDrive: {ID: "o"}}

// sky are the accounts of one owner. They outlive every server.
type sky struct {
	at    map[clouds.Cloud]*cloudtest.World
	dav   *cloudtest.World
	known map[clouds.Cloud]clouds.Provider
	cache string
	// shelf is another machine of the same Popcan.
	shelf *shelf.Server
	// quick is without the program.
	quick bool
}

type byHost map[string]http.RoundTripper

func (all byHost) RoundTrip(r *http.Request) (*http.Response, error) {
	if to := all[r.URL.Host]; to != nil {
		return to.RoundTrip(r)
	}
	return nil, fmt.Errorf("no cloud has %s", r.URL.Host)
}

func newSky(t *testing.T) *sky {
	s := &sky{at: map[clouds.Cloud]*cloudtest.World{clouds.Google: googletest.New(t), clouds.Dropbox: dropboxtest.New(t), clouds.OneDrive: onedrivetest.New(t)}, dav: webdavtest.New(t, true), cache: t.TempDir()}
	s.shelf = shelf.New(filepath.Join(t.TempDir(), "shelf"), func(string) (int64, int64, error) { return 1 << 40, 1 << 40, nil }, time.Now, slog.New(slog.DiscardHandler))
	s.known = map[clouds.Cloud]clouds.Provider{
		clouds.Google: google.New(s.at[clouds.Google].Client()), clouds.Dropbox: dropbox.New(s.at[clouds.Dropbox].Client()), clouds.OneDrive: onedrive.New(s.at[clouds.OneDrive].Client()),
	}
	for c, p := range s.known {
		s.known[c] = brisk{p}
	}
	return s
}

// brisk is asked more often than a real cloud would like.
type brisk struct{ clouds.Provider }

func (b brisk) Ask(ctx context.Context, c clouds.Client) (clouds.Asked, error) {
	a, err := b.Provider.Ask(ctx, c)
	a.Every /= 100
	return a, err
}

// proxied is what the fence does for a run without a container.
type proxied struct {
	engine.Runner
	way engine.Var
}

func (p proxied) Run(ctx context.Context, c engine.Command) (int, error) {
	if slices.ContainsFunc(c.Ends, func(e engine.End) bool { return e.Host == way.Host }) {
		c.Env = append(slices.Clone(c.Env), p.way)
	}
	return p.Runner.Run(ctx, c)
}

// steady gives an area the same address each time, by which the engine in memory knows it.
type steady struct{ places.Doors }

func (s steady) Reach(ctx context.Context, p places.Place, thing string) (engine.Reach, error) {
	r, err := s.Doors.Reach(ctx, p, thing)
	r.URL = "rest:http://" + way.Host + "/" + p.Server + "/" + thing
	return r, err
}

func (s *sky) open(t *testing.T, renew func(string, engine.Secret, engine.Secret) error) (places.Doors, engine.Engine) {
	door := way.New(time.Now)
	t.Cleanup(door.Close)
	all := byHost{}
	for _, w := range s.at {
		c := w.Client().Transport
		for _, h := range w.Hosts {
			all[h] = c
		}
	}
	far := httptest.NewServer(s.shelf)
	t.Cleanup(far.Close)
	ways := doors.New(doors.Options{
		Machine: shelf.Through(func(ctx context.Context, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", far.Listener.Addr().String())
		}).Open,
		Door: door, Providers: s.known, Clients: skyClients, Cloud: &http.Client{Transport: all, CheckRedirect: s.at[clouds.Google].Client().CheckRedirect},
		WebDAV: func(string) *http.Client { return s.dav.Client() }, Allow: func(netip.Addr) bool { return true }, Renew: renew, Now: time.Now,
	})
	if s.quick {
		return steady{ways}, nil
	}
	return ways, restic.New(proxied{enginetest.Local{Program: enginetest.Program(t, restic.Version), Cache: s.cache}, cloudtest.Way(t, door)})
}

func skyRig(t *testing.T) *rig { return underSky(t, newSky(t)) }

func underSky(t *testing.T, s *sky) *rig {
	t.Helper()
	r := rigged(t)
	r.sky, r.c.t = s, time.Now()
	r.wire()
	put(t, filepath.Join(r.data, nameKey), strings.Repeat("k", 32))
	put(t, filepath.Join(r.data, dirSkills, "shop", "SKILL.md"), "words")
	r.number("before")
	return r
}

func (r *rig) signedIn(in BackupSignInStart) string {
	r.t.Helper()
	w := r.sky.at[clouds.Cloud(in.Cloud)]
	s, err := r.StartSignIn(r.t.Context(), in)
	if err != nil || s.State != signWaiting || !strings.HasPrefix(s.Page, "https://") {
		r.t.Fatalf("%+v %v", s, err)
	}
	if s.Paste {
		if x, err := r.SignInCode(r.t.Context(), s.ID, "wrong"); err != nil || !x.Wrong || x.State != signWaiting {
			r.t.Fatalf("a wrong code: %+v %v", x, err)
		}
		if _, err := r.SignInCode(r.t.Context(), s.ID, " "+w.Auth.Code+"\n"); err != nil {
			r.t.Fatal(err)
		}
	} else if w.Auth.Allow(); s.Code != w.Auth.Code {
		r.t.Fatalf("%+v", s)
	}
	r.within(time.Minute, func() bool { s, err = r.SignIn(r.t.Context(), s.ID); return err != nil || s.State != signWaiting })
	if err != nil || s.State != signReady || s.Account == "" {
		r.t.Fatalf("%+v %v", s, err)
	}
	return s.ID
}

// cloud adds a place at a cloud, or in WebDAV.
func (r *rig) cloud(kind string) string {
	r.t.Helper()
	x, err := r.SavePlace(r.t.Context(), "", r.cloudInput(kind))
	if err != nil || x.Place == nil {
		r.t.Fatalf("%+v %v", x, err)
	}
	return x.Place.ID
}

func (r *rig) cloudInput(kind string) BackupPlaceInput {
	if kind == "webdav" {
		return BackupPlaceInput{Kind: kind, Name: "far", Address: "https://cloud.example.com", User: webdavtest.User, Password: webdavtest.Password}
	}
	if kind == "machine" {
		return BackupPlaceInput{Kind: kind, Name: "far", Machine: "m_aaaaaaaaaaaaaaaa"}
	}
	return BackupPlaceInput{Kind: kind, Name: "far", SignIn: r.signedIn(BackupSignInStart{Cloud: kind})}
}

func (r *rig) trouble(place string) BackupTrouble {
	r.t.Helper()
	x, err := r.placeNow(r.t.Context(), place)
	if err != nil {
		r.t.Fatal(err)
	}
	return x.Error
}

func (r *rig) toldOf(want ...BackupTrouble) {
	r.t.Helper()
	got := []BackupTrouble{}
	for _, n := range r.told.take() {
		got = append(got, n.Why)
	}
	if !slices.Equal(got, want) {
		r.t.Errorf("the owner heard of %q, want %q", got, want)
	}
}

// TestBackupsAtAPlaceBehindTheDoor goes from the sign-in to a new server that finds everything there.
func TestBackupsAtAPlaceBehindTheDoor(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"google", "dropbox", "onedrive", "webdav", "machine"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			r := skyRig(t)
			far := r.cloud(kind)
			first := r.firstReal()
			r.pumped()
			if r.state(first.ID, far) != spotDone {
				t.Fatalf("%+v %s", r.items(), r.trouble(far))
			}
			if err := r.Check(t.Context(), far, true); err != nil {
				t.Fatal(err)
			}
			r.within(time.Minute, func() bool {
				x, err := r.placeNow(t.Context(), far)
				return err == nil && x.Whole != 0 && x.Work == nil
			})
			if _, err := r.ChangeKey(t.Context()); err != nil {
				t.Fatal(err)
			}
			r.pumped()
			if len(r.keyNow().Old) != 0 {
				t.Fatal("the change of the key did not end")
			}
			r.toldOf()

			n := rigged(t)
			n.sky, n.c.t = r.sky, r.c.t
			n.wire()
			n.number("fresh")
			if _, err := n.UsePlace(t.Context(), n.cloudInput(kind)); err != nil {
				t.Fatal(err)
			}
			n.wants("locked")
			if x := n.opened(r.keyText()); len(x.Found) != 1 || x.Found[0].ID != first.ID {
				t.Fatalf("%+v", x)
			}
			if _, err := n.TakeArrival(t.Context(), first.ID, false); err != nil {
				t.Fatal(err)
			}
			n.wants("ready")
			n.restart()
			if n.numbered() != "before" {
				t.Fatal(n.numbered())
			}
			pl, err := n.Places(t.Context())
			if err != nil || len(pl.Suggested) != 1 {
				t.Fatalf("%+v %v", pl, err)
			}
			if x, err := n.AcceptPlace(t.Context(), pl.Suggested[0].ID, places.OffUnsaid); err != nil || x.Place == nil {
				t.Fatalf("%+v %v", x, err)
			}
			second := n.firstReal()
			n.pumped()
			if n.state(second.ID, pl.Suggested[0].ID) != spotDone {
				t.Fatalf("%+v", n.items())
			}
		})
	}
}

func TestASignInLostInTheMiddleOfARun(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"google", "dropbox", "onedrive"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			r := skyRig(t)
			far, usb := r.cloud(kind), r.disk("usb")
			w := r.sky.at[clouds.Cloud(kind)]
			first := r.firstReal()
			var n atomic.Int32
			w.Fault(func(_ http.ResponseWriter, q *http.Request) bool {
				if n.Add(1) == 25 {
					w.Auth.TakeBack()
				}
				return false
			})
			r.pumped()
			if n.Load() < 25 {
				t.Fatalf("only %d requests", n.Load())
			}
			if r.state(first.ID, far) != spotWaiting || r.state(first.ID, usb) != spotDone || r.trouble(far) != TroubleSignedOut {
				t.Fatalf("%s %s %q", r.state(first.ID, far), r.state(first.ID, usb), r.trouble(far))
			}
			r.toldOf(TroubleSignedOut)
			w.Fault(nil)
			in := BackupPlaceInput{Kind: kind, Name: "far", SignIn: r.signedIn(BackupSignInStart{Cloud: kind, Place: far})}
			if x, err := r.SavePlace(t.Context(), far, in); err != nil || x.Place == nil || x.Place.Error != "" {
				t.Fatalf("%+v %v", x, err)
			}
			r.pumped()
			if r.state(first.ID, far) != spotDone {
				t.Fatalf("%+v %s", r.items(), r.trouble(far))
			}
		})
	}
}

func TestAFullAccountAndALimit(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"google", "dropbox", "onedrive", "webdav"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			r := skyRig(t)
			far := r.cloud(kind)
			w := r.sky.dav
			if kind != "webdav" {
				w = r.sky.at[clouds.Cloud(kind)]
			}
			first := r.firstReal()
			w.Fault(func(rw http.ResponseWriter, _ *http.Request) bool {
				rw.Header().Set("Retry-After", "3600")
				rw.WriteHeader(http.StatusTooManyRequests)
				return true
			})
			r.pumped()
			if r.state(first.ID, far) != spotWaiting || r.trouble(far) != TroubleLimited {
				t.Fatalf("%s %q", r.state(first.ID, far), r.trouble(far))
			}
			r.toldOf()
			w.Fault(nil)
			w.Fill()
			r.pumped()
			if r.state(first.ID, far) != spotWaiting || r.trouble(far) != TroubleNoSpace {
				t.Fatalf("%s %q", r.state(first.ID, far), r.trouble(far))
			}
			r.toldOf(TroubleNoSpace)
			w.Room(1 << 40)
			r.pumped()
			if r.state(first.ID, far) != spotDone || r.trouble(far) != "" {
				t.Fatalf("%s %q", r.state(first.ID, far), r.trouble(far))
			}
		})
	}
}

func TestASlowCloudBesideAFastOne(t *testing.T) {
	t.Parallel()
	r := skyRig(t)
	slow, fast := r.cloud("google"), r.cloud("dropbox")
	first := r.firstReal()
	held := make(chan struct{})
	r.sky.at[clouds.Google].Fault(func(_ http.ResponseWriter, q *http.Request) bool {
		select {
		case <-held:
		case <-q.Context().Done():
		}
		return false
	})
	r.round(t.Context())
	r.within(time.Minute, func() bool { return r.laneWork(slow) != nil || r.trouble(slow) != "" })
	r.within(time.Minute, func() bool { return r.state(first.ID, fast) == spotDone })
	if r.state(first.ID, slow) != spotWaiting {
		t.Errorf("the slow cloud: %s", r.state(first.ID, slow))
	}
	r.firstReal()
	close(held)
	r.svc.Wait()
	r.pumped()
	if r.state(first.ID, slow) != spotDone {
		t.Errorf("%+v", r.items())
	}
}

func TestAServerThatStopsAnywhereGoesOnAtACloud(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"google", "dropbox", "onedrive", "webdav", "machine"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			seen := 0
			for n := 1; ; n++ {
				up := newSky(t)
				// The suite of the engine stops the program itself at each kind of place.
				up.quick = true
				r := underSky(t, up)
				far := r.cloud(kind)
				first := r.firstReal()
				r.pumped()
				at := r.cutAt(n, func(old *rig) {
					if _, err := old.CreateNow(t.Context()); err == nil {
						old.pumped()
						_, _ = old.ChangeKey(t.Context())
						old.pumped()
					}
				})
				r.restart()
				r.pumped()
				r.pumped()
				last := r.firstReal()
				r.pumped()
				for _, id := range []string{first.ID, last.ID} {
					if r.state(id, far) != spotDone {
						t.Errorf("%d %s: %+v, %q", n, at, r.items()[id], r.trouble(far))
					}
				}
				if len(r.keyNow().Old) != 0 {
					t.Errorf("%d %s: the change of the key did not end", n, at)
				}
				if at == "" || t.Failed() {
					break
				}
				seen++
			}
			if !t.Failed() && seen < 8 {
				t.Errorf("only %d stops", seen)
			}
		})
	}
}

func TestSignInsAtAPlace(t *testing.T) {
	t.Parallel()
	r := skyRig(t)
	ctx := t.Context()
	if x, err := r.Clouds(ctx); err != nil || !slices.Equal(x.Items, []string{"google", "dropbox", "onedrive"}) || !x.Own {
		t.Errorf("%+v %v", x, err)
	}
	var field *places.Wrong
	if _, err := r.SavePlace(ctx, "", BackupPlaceInput{Kind: "dropbox", Name: "far"}); !errors.As(err, &field) {
		t.Errorf("without a sign-in: %v", err)
	}
	waiting, err := r.StartSignIn(ctx, BackupSignInStart{Cloud: "dropbox"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.SavePlace(ctx, "", BackupPlaceInput{Kind: "dropbox", Name: "far", SignIn: waiting.ID}); !errors.As(err, &field) || field.Field != "signIn" {
		t.Errorf("a sign-in that waits: %v", err)
	}
	for range mostSignIns {
		if _, err := r.StartSignIn(ctx, BackupSignInStart{Cloud: "dropbox"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.SignIn(ctx, waiting.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the oldest one stays: %v", err)
	}
	ready := r.signedIn(BackupSignInStart{Cloud: "dropbox"})
	if _, err := r.SavePlace(ctx, "", BackupPlaceInput{Kind: "google", Name: "far", SignIn: ready}); !errors.As(err, &field) {
		t.Errorf("that of another cloud: %v", err)
	}
	if err := r.DropSignIn(ctx, ready); err != nil {
		t.Error(err)
	}
	if err := r.DropSignIn(ctx, ready); !errors.Is(err, ErrNotFound) {
		t.Errorf("dropped twice: %v", err)
	}
	own := r.signedIn(BackupSignInStart{Cloud: "dropbox", Client: "mine"})
	x, err := r.SavePlace(ctx, "", BackupPlaceInput{Kind: "dropbox", Name: "far", SignIn: own})
	if err != nil || x.Place == nil {
		t.Fatalf("%+v %v", x, err)
	}
	if pl, err := r.book.Get(x.Place.ID); err != nil || pl.Client != "mine" || pl.Grant.Empty() {
		t.Errorf("the owner's own registration was not kept: %v", err)
	}
	if _, err := r.SignIn(ctx, own); !errors.Is(err, ErrNotFound) {
		t.Errorf("a used sign-in stays: %v", err)
	}
	no, err := r.StartSignIn(ctx, BackupSignInStart{Cloud: "onedrive"})
	if err != nil {
		t.Fatal(err)
	}
	r.sky.at[clouds.OneDrive].Auth.Deny()
	r.within(time.Minute, func() bool { s, err := r.SignIn(ctx, no.ID); return err == nil && s.State == "denied" })
	late, err := r.StartSignIn(ctx, BackupSignInStart{Cloud: "dropbox"})
	if err != nil {
		t.Fatal(err)
	}
	r.c.t = r.c.t.Add(24 * time.Hour)
	if s, err := r.SignIn(ctx, late.ID); err == nil && s.State != "expired" {
		t.Errorf("a day later: %+v", s)
	}
}

// TestAPlaceKnownFromAFileGetsItsSignInAgain has a place whose sign-in did not come along.
func TestAPlaceKnownFromAFileGetsItsSignInAgain(t *testing.T) {
	t.Parallel()
	r := skyRig(t)
	far := r.cloud("google")
	first := r.firstReal()
	r.pumped()
	name, b := r.fileOf(first.ID)
	r.sky.at[clouds.Google].Auth.TakeBack()

	n := rigged(t)
	n.sky, n.c.t = r.sky, r.c.t
	n.wire()
	if _, err := n.StartUpload(t.Context(), name, int64(len(b))); err != nil {
		t.Fatal(err)
	}
	if _, err := n.Upload(t.Context(), 0, strings.NewReader(string(b))); err != nil {
		t.Fatal(err)
	}
	n.wants("locked")
	n.opened(r.keyText())
	if _, err := n.TakeArrival(t.Context(), first.ID, false); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
	n.restart()
	if x, err := n.AcceptPlace(t.Context(), far, places.OffUnsaid); err != nil || x.Error != TroubleSignedOut {
		t.Fatalf("%+v %v", x, err)
	}
	n.signedIn(BackupSignInStart{Cloud: "google", Place: far})
	if x, err := n.AcceptPlace(t.Context(), far, places.OffUnsaid); err != nil || x.Place == nil {
		t.Fatalf("%+v %v", x, err)
	}
	n.pumped()
	if n.state(first.ID, far) != spotDone {
		t.Fatalf("%+v", n.items())
	}
}

// TestANewServerFindsWhatAnotherMachineWroteOut has no link to that machine, only the disk.
func TestANewServerFindsWhatAnotherMachineWroteOut(t *testing.T) {
	t.Parallel()
	r := skyRig(t)
	far := r.cloud("machine")
	first := r.firstReal()
	r.pumped()
	if r.state(first.ID, far) != spotDone {
		t.Fatalf("%+v %s", r.items(), r.trouble(far))
	}
	n := rigged(t)
	n.sky, n.c.t = r.sky, r.c.t
	n.wire()
	if err := os.MkdirAll(filepath.Join(n.disks, "usb"), 0o700); err != nil {
		t.Fatal(err)
	}
	if files, err := r.sky.shelf.Export(t.Context(), filepath.Join(n.disks, "usb", "from-shed"), false); err != nil || files == 0 {
		t.Fatal(files, err)
	}
	if _, err := n.UsePlace(t.Context(), BackupPlaceInput{Kind: "disk", Name: "usb", Folder: "usb/from-shed"}); err != nil {
		t.Fatal(err)
	}
	n.wants("locked")
	if x := n.opened(r.keyText()); len(x.Found) != 1 || x.Found[0].ID != first.ID {
		t.Fatalf("%+v", x)
	}
	if _, err := n.TakeArrival(t.Context(), first.ID, false); err != nil {
		t.Fatal(err)
	}
	n.wants("ready")
}

// TestAPlaceNewerThanItsBackupIsStillSuggested has a server that burns before the first backup that knows of its cloud.
func TestAPlaceNewerThanItsBackupIsStillSuggested(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"google", "webdav"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			r := skyRig(t)
			first := r.firstReal()
			far := r.cloud(kind)
			r.pumped()
			if r.state(first.ID, far) != spotDone {
				t.Fatalf("%+v %s", r.items(), r.trouble(far))
			}
			n := rigged(t)
			n.sky, n.c.t = r.sky, r.c.t
			n.wire()
			if _, err := n.UsePlace(t.Context(), n.cloudInput(kind)); err != nil {
				t.Fatal(err)
			}
			n.wants("locked")
			n.opened(r.keyText())
			if _, err := n.TakeArrival(t.Context(), first.ID, false); err != nil {
				t.Fatal(err)
			}
			n.wants("ready")
			n.restart()
			all, err := n.Places(t.Context())
			if err != nil || len(all.Suggested) != 1 || all.Suggested[0].Kind != kind {
				t.Fatalf("%+v %v", all.Suggested, err)
			}
			id := all.Suggested[0].ID
			if x, err := n.AcceptPlace(t.Context(), id, places.OffUnsaid); err != nil || x.Place == nil {
				t.Fatalf("%+v %v", x, err)
			}
			n.pumped()
			if n.state(first.ID, id) != spotDone {
				t.Fatalf("%+v", n.items())
			}
		})
	}
}

func TestALimitThatDoesNotPassIsTold(t *testing.T) {
	t.Parallel()
	r := skyRig(t)
	far := r.cloud("google")
	first := r.firstReal()
	r.sky.at[clouds.Google].Fault(func(rw http.ResponseWriter, _ *http.Request) bool {
		rw.Header().Set("Retry-After", "3600")
		rw.WriteHeader(http.StatusTooManyRequests)
		return true
	})
	r.pumped()
	r.toldOf()
	r.c.t = r.c.t.Add(limitedMost + time.Hour)
	r.pumped()
	r.toldOf(TroubleLimited)
	r.c.t = r.c.t.Add(limitedMost)
	r.pumped()
	r.toldOf()
	if r.state(first.ID, far) != spotWaiting {
		t.Errorf("%+v", r.items())
	}
}
