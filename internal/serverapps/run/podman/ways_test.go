package podman

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func storing(app string) spec.Plan {
	p := runtest.Bench{}.Plan(app, "1")
	p.Storage = []spec.Storage{{Name: "files", Ask: "Pictures", Use: true}}
	return p
}

func leading(t *testing.T) (*Runtime, objectstest.Inward) {
	t.Helper()
	ways, err := os.MkdirTemp("", "ways")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(ways) })
	in := make(objectstest.Inward, 1)
	r := offline(t, t.TempDir())
	r.c.Ways, r.c.Inward, r.c.Owner = ways, in, uint32(os.Getuid()) //nolint:gosec // a user
	t.Cleanup(r.closeAllWays)
	return r, in
}

func knock(t *testing.T, r *Runtime, app, word string) (net.Conn, string) {
	t.Helper()
	c, err := (&net.Dialer{}).DialContext(t.Context(), "unix", filepath.Join(r.waysOf(app), waysSocket))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	_, _ = io.WriteString(c, word+"\n")
	said := make([]byte, 1)
	n, _ := c.Read(said)
	return c, string(said[:n])
}

func TestAnAppReachesWhatItsPlanOpensAndNothingElse(t *testing.T) {
	t.Parallel()
	r, in := leading(t)
	if err := errors.Join(r.openWays(storing("photos")), r.openWays(storing("photos")), r.openWays(runtest.Bench{}.Plan("notes", "1"))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.waysOf("notes")); err == nil {
		t.Error("an app without a way has a folder for one")
	}
	c, said := knock(t, r, "photos", spec.WayStorage)
	if said != "+" {
		t.Fatalf("%q", said)
	}
	got := <-in
	if got.App != "photos" || got.Service != spec.WayStorage {
		t.Fatalf("%+v", got)
	}
	_, _ = io.WriteString(got.Conn, "hello\n")
	if line, err := bufio.NewReader(c).ReadString('\n'); line != "hello\n" {
		t.Fatal(line, err)
	}
	if _, said := knock(t, r, "photos", "mail"); said == "+" {
		t.Error("a service that is not in the plan")
	}
	r.closeWays("photos")
	if n, err := c.Read(make([]byte, 1)); n != 0 || err == nil {
		t.Error("a connection outlives the way of its app")
	}
	if err := r.openWays(storing("photos")); err != nil {
		t.Fatal(err)
	}
	if _, said := knock(t, r, "photos", spec.WayStorage); said != "+" {
		t.Errorf("after the way was opened anew: %q", said)
	}
	r.dropWays("photos")
	if _, err := os.Stat(r.waysOf("photos")); err == nil {
		t.Error("the folder stays")
	}
}

func TestAnAppHoldsOnlySoManyConnectionsToPopcan(t *testing.T) {
	t.Parallel()
	r, in := leading(t)
	if err := r.openWays(storing("photos")); err != nil {
		t.Fatal(err)
	}
	held := []net.Conn{}
	for range waysMost {
		if _, said := knock(t, r, "photos", spec.WayStorage); said != "+" {
			t.Fatal(said, len(held))
		}
		held = append(held, (<-in).Conn)
	}
	if _, said := knock(t, r, "photos", spec.WayStorage); said == "+" {
		t.Error("one more")
	}
	_ = held[0].Close()
	_ = held[0].Close()
	if _, said := knock(t, r, "photos", spec.WayStorage); said != "+" {
		t.Error("a place that is free again is not given", said)
	}
}

func TestAStrangerDoesNotComeInByTheWayOfAnApp(t *testing.T) {
	t.Parallel()
	r, _ := leading(t)
	r.c.Owner++
	if err := r.openWays(storing("photos")); err != nil {
		t.Fatal(err)
	}
	c, err := (&net.Dialer{}).DialContext(t.Context(), "unix", filepath.Join(r.waysOf("photos"), waysSocket))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if peers {
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		_, _ = io.WriteString(c, spec.WayStorage+"\n")
		if n, _ := c.Read(make([]byte, 1)); n != 0 {
			t.Error("another user was let in")
		}
	}
}

func TestThePipeOfAnApp(t *testing.T) {
	t.Parallel()
	r, _ := leading(t)
	p := storing("photos")
	p.Web = &spec.Web{Service: p.Services[0].Name, Port: 80}
	both := r.pipe(p, "m", "image")
	want := []string{"-to", "/run/popcan-in/in", "-way", "storage=9000", pipeDir + "/pipe", target(*p.Web)}
	if !slices.Equal(both.Command, want) || len(both.Mounts) != 2 || !slices.Contains(both.Networks[network(p)].Aliases, spec.PopcanHost) || len(both.Sysctl) != 0 {
		t.Errorf("%+v", both)
	}
	if !slices.Contains(both.Mounts[0].Options, "ro") || both.Mounts[0].Source != r.waysOf("photos") {
		t.Errorf("%+v", both.Mounts[0])
	}
	p.Web = nil
	if in := r.pipe(p, "m", "image"); !piped(p) || !slices.Equal(in.Command, want[:4]) || len(in.Mounts) != 1 {
		t.Errorf("without a page: %+v", in)
	}
	p.Storage = nil
	if piped(p) {
		t.Error("a pipe for nothing")
	}
	p = runtest.Bench{}.Plan("notes", "1")
	p.Web = &spec.Web{Service: p.Services[0].Name, Port: 80}
	if out := r.pipe(p, "m", "image"); len(out.Networks[network(p)].Aliases) != 0 || len(out.Mounts) != 1 || len(out.Command) != 2 {
		t.Errorf("without a way: %+v", out)
	}
	r.c.Inward = nil
	if err := r.makeWays(storing("photos")); !errors.Is(err, run.ErrInvalid) {
		t.Error("a machine without Popcan takes a plan that needs it", err)
	}
}

func TestAWayOpensAgainUnderAnAppThatGoesOn(t *testing.T) {
	t.Parallel()
	p := once("photos", nil, spec.RestartUnasked)
	p.Storage = storing("photos").Storage
	r, e := watched(t, p)
	from, _ := leading(t)
	r.c.Ways, r.c.Inward, r.c.Owner = from.c.Ways, from.c.Inward, from.c.Owner
	t.Cleanup(r.closeAllWays)
	r.turnOf(t, "photos")
	if _, said := knock(t, r, "photos", spec.WayStorage); said != "+" {
		t.Errorf("%q", said)
	}
	if strings.Contains(e.started(), "-pipe") {
		t.Error("the pipe was started anew")
	}
}

func TestTheAppsOfPopcanComeFirstAndAreNotStoppedForTheDisk(t *testing.T) {
	t.Parallel()
	all := []string{"b", "popcan-storage-1", "a"}
	slices.SortFunc(all, func(a, b string) int {
		if n := before(a, b); n != 0 {
			return n
		}
		return strings.Compare(a, b)
	})
	if !slices.Equal(all, []string{"popcan-storage-1", "a", "b"}) || !slices.Equal(owners(all), []string{"a", "b"}) {
		t.Error(all)
	}
}

func TestAMachineWithoutTheFolderForWaysIsNotAway(t *testing.T) {
	t.Parallel()
	r, _ := leading(t)
	r.c.Ways = filepath.Join(r.c.Ways, "gone")
	for what, err := range map[string]error{"prepare": r.makeWays(storing("photos")), "start": r.openWays(storing("photos"))} {
		if !errors.Is(err, run.ErrHost) || errors.Is(err, run.ErrUnavailable) {
			t.Errorf("%s: %v", what, err)
		}
	}
	for err, want := range map[error]error{syscall.EACCES: run.ErrHost, syscall.ENOSPC: run.ErrDisk, syscall.EMFILE: run.ErrUnavailable} {
		if got := wayErr(&os.PathError{Op: "mkdir", Err: err}); !errors.Is(got, want) {
			t.Errorf("%v: %v", err, got)
		}
	}
}

func TestAnEngineThatAnswersIsNotAway(t *testing.T) {
	t.Parallel()
	r := offline(t, t.TempDir())
	for _, status := range []int{http.StatusBadRequest, http.StatusConflict, http.StatusInternalServerError} {
		if err := r.mapErr("x", &engine.Error{Status: status, Message: "no"}); !errors.Is(err, run.ErrRefused) {
			t.Errorf("%d: %v", status, err)
		}
	}
	if err := r.mapErr("x", errors.New("connection refused")); errors.Is(err, run.ErrRefused) || !errors.Is(err, run.ErrUnavailable) {
		t.Error(err)
	}
	if err := r.ownErr(&engine.Error{Status: http.StatusNotFound, Message: "no such image"}); !errors.Is(err, run.ErrRefused) {
		t.Error("an app is called missing for want of Popcan's own image:", err)
	}
	if err := r.ownErr(errors.New("connection refused")); errors.Is(err, run.ErrRefused) || !errors.Is(err, run.ErrUnavailable) {
		t.Error(err)
	}
}
