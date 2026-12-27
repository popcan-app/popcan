//go:build it

package docker

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	engines "github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/phonefit"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
)

const (
	itFrom = "itfrom"
	itTo   = "itto"
	itJob  = "sjob_itmove"
)

// itMachine has both sides of a move on one engine, as two phones of the made-up image, which appends to a file of an app
// as long as it runs.
func itMachine(t *testing.T) (process func() *Provider) {
	t.Helper()
	image := os.Getenv("POPCAN_IT_PHONE_IMAGE")
	if image == "" {
		t.Skip("POPCAN_IT_PHONE_IMAGE is not set (scripts/it-backup.sh runs these tests in a container)")
	}
	self, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	dir := itFolder(t, "move")
	binders := filepath.Join(dir, "devices")
	if err := os.WriteFile(binders, []byte("Character devices:\n511 binder\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	process = func() *Provider {
		return New(func(context.Context) Config {
			return Config{
				Image: image, SidecarImage: os.Getenv("POPCAN_IT_SIDECAR_IMAGE"), Self: self, Dir: filepath.Join(dir, "phone"), ProcDevices: binders,
				Network: "popcan-it-move", Uplink: "popcan-it-move-uplink", Log: slog.New(slog.NewTextHandler(os.Stderr, nil)),
			}
		}, nil)
	}
	p := process()
	ctx := context.WithoutCancel(t.Context())
	clean := func() {
		_, e := p.config(ctx)
		for _, id := range []string{itFrom, itTo} {
			_ = p.removeContainer(ctx, e, "popcan-"+id+"-holder")
			_ = p.Delete(ctx, id)
		}
	}
	clean()
	t.Cleanup(func() {
		clean()
		_, e := p.config(ctx)
		for _, n := range []string{"popcan-it-move", "popcan-it-move-uplink"} {
			_ = e.do(ctx, http.MethodPost, "/networks/"+n+"/disconnect", nil, map[string]any{"Container": self, "Force": true}, nil)
			_ = e.do(ctx, http.MethodDelete, "/networks/"+n, nil, nil, nil)
		}
	})
	for _, id := range []string{itFrom, itTo} {
		if _, err := p.Create(ctx, devices.Spec{ID: id, Name: id, Kind: devices.Phone, SidecarToken: testToken, DataID: "ditmove"}); err != nil {
			t.Fatal(err)
		}
	}
	return process
}

// itHeld puts files into the data of a phone and answers how to list it.
func itHeld(t *testing.T, p *Provider, id string, files []byte) func() []string {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	_, e := p.config(ctx)
	holder := "popcan-" + id + "-holder"
	cc := confined(os.Getenv("POPCAN_IT_SIDECAR_IMAGE"), "none", nil)
	cc.HostConfig.Mounts = []mount{{Type: "volume", Source: dataVolume(id), Target: "/held"}}
	if err := p.createContainer(ctx, e, holder, cc); err != nil {
		t.Fatal(err)
	}
	if len(files) > 0 {
		if err := fill(ctx, e, holder, "/held", files); err != nil {
			t.Fatal(err)
		}
	}
	return func() []string {
		res, err := e.request(ctx, http.MethodGet, "/containers/"+holder+"/archive", url.Values{"path": {"/held"}}, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out []string
		tr := tar.NewReader(res.Body)
		for h, err := tr.Next(); err == nil; h, err = tr.Next() {
			if h.Typeflag == tar.TypeChar || h.Typeflag == tar.TypeBlock {
				continue
			}
			b, _ := io.ReadAll(tr)
			if len(b) > 1<<10 {
				b = fmt.Appendf(nil, "%d zeros: %v", len(b), len(bytes.Trim(b, "\x00")) == 0)
			}
			out = append(out, fmt.Sprintf("%s %c %s %d %q %q %q", h.Name, h.Typeflag, h.Linkname, h.ModTime.Unix(), b,
				h.PAXRecords["SCHILY.xattr.security.capability"], h.PAXRecords["SCHILY.xattr.user.note"]))
		}
		slices.Sort(out)
		return append(out, itOwners(t, p, id)...)
	}
}

// itOwners asks a container of the made-up phone: the engine itself gives every file in an archive the same owner.
func itOwners(t *testing.T, p *Provider, id string) []string {
	t.Helper()
	ctx := context.WithoutCancel(t.Context())
	c, e := p.config(ctx)
	name := "popcan-" + id + "-list"
	defer func() { _ = p.removeContainer(ctx, e, name) }()
	cc := containerConfig{Image: c.Image, Cmd: []string{"list"}, Labels: map[string]string{labelDevice: id}}
	cc.HostConfig.Mounts = []mount{{Type: "volume", Source: dataVolume(id), Target: "/held", ReadOnly: true}}
	cc.HostConfig.NetworkMode = "none"
	cc.HostConfig.LogConfig = &logConfig{Type: "json-file"}
	path := "/containers/" + name
	itMust(t, p.createContainer(ctx, e, name, cc))
	itMust(t, p.startContainer(ctx, e, name))
	itMust(t, e.do(ctx, http.MethodPost, path+"/wait", nil, nil, nil))
	res, err := e.request(ctx, http.MethodGet, path+"/logs", url.Values{"stdout": {"1"}, "stderr": {"1"}}, nil, "")
	itMust(t, err)
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	itMust(t, err)
	out := strings.Split(strings.TrimSpace(string(engines.Unframe(b))), "\n")
	slices.Sort(out)
	return out
}

func itSides(t *testing.T, p *Provider) *carry.Carrier {
	t.Helper()
	c := &carry.Carrier{Streams: 2, Log: slog.New(slog.NewTextHandler(os.Stderr, nil))}
	for _, x := range []struct {
		id   string
		side devices.Side
		to   *carry.Dial
	}{{itTo, devices.Take, &c.To}, {itFrom, devices.Give, &c.From}} {
		d, err := p.StartCarry(t.Context(), x.id, devices.Carry{Job: itJob, Side: x.side, Deep: []string{"data", "system"}})
		if err != nil {
			t.Fatal(err)
		}
		*x.to = carry.Dial(d)
	}
	return c
}

func itState(t *testing.T, p *Provider, id string) devices.State {
	t.Helper()
	d, err := p.Get(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d.State
}

func itMust(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func itDiffer(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("there\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestITMoveCopiesThePhoneWhileItRuns(t *testing.T) {
	p, ctx := itMachine(t)(), t.Context()
	was := itHeld(t, p, itFrom, phoneFiles())
	itMust(t, p.Start(ctx, itFrom))
	c := itSides(t, p)
	from, to, err := c.Sizes(ctx)
	if err != nil || from.Files < 10 || from.Disk > 20<<20 || to.Free == 0 {
		t.Fatalf("%+v %+v %v", from, to, err)
	}
	itMust(t, c.Warm(ctx))
	if s := itState(t, p, itFrom); s != devices.Running {
		t.Fatal("the phone stopped for the first pass:", s)
	}
	if err := p.Start(ctx, itFrom); err != nil {
		t.Fatal(err)
	}
	cfg, e := p.config(ctx)
	itMust(t, p.dropCarry(ctx, cfg, e, itTo))
	if _, err := c.To(ctx); err == nil {
		t.Fatal("a container that is gone answers")
	}
	c = itSides(t, p)
	itMust(t, p.Stop(ctx, itFrom))
	if _, err := c.Last(ctx, from.Now); err != nil {
		t.Fatal(err)
	}
	r, err := c.Compare(ctx, true)
	if err != nil || r.LeftOut != 1 || r.Bytes < 200<<20 {
		t.Fatalf("%+v %v", r, err)
	}
	if _, to, err = c.Sizes(ctx); err != nil || to.Disk > 20<<20 {
		t.Fatalf("holes were filled: %+v %v", to, err)
	}
	itMust(t, errors.Join(p.EndCarry(ctx, itFrom, itJob), p.EndCarry(ctx, itTo, itJob)))
	want, is := was(), itHeld(t, p, itTo, nil)
	if all := strings.Join(want, "\n"); !strings.Contains(all, `\x04`) || !strings.Contains(all, "kept") || !strings.Contains(all, "zeros: true") || !strings.Contains(all, "/held directory 771 1000:1000") || !strings.Contains(all, "/held/data/app/db regular file 600 10123:50123 2 4 981173106") || !strings.Contains(all, "/held/data/closed regular file 0 1010123:1010123") {
		t.Fatalf("the made-up phone: %s", all)
	}
	itDiffer(t, is(), want)

	watch, stop := context.WithCancel(ctx)
	defer stop()
	go p.WatchTrials(watch)
	for !p.watching.Load() {
		time.Sleep(10 * time.Millisecond)
	}
	mark := cfg.half(itTo)
	itMust(t, os.Rename(mark, mark+".away"))
	if err := p.StartOnTrial(ctx, itTo, time.Minute); !errors.Is(err, devices.ErrUnfinished) {
		t.Fatal("the engine alone does not know that the copy is not finished:", err)
	}
	itMust(t, os.Rename(mark+".away", mark))
	old, err := os.ReadFile(mark)
	itMust(t, errors.Join(err, p.Whole(ctx, itTo, itJob), p.Used(ctx, itTo, 4)))
	itMust(t, os.WriteFile(mark, old, 0o600))
	if m, err := p.Mark(ctx, itTo); m != (devices.Mark{Job: itJob, Number: 4}) || err != nil || p.hasVolume(ctx, e, halfVolume(itTo)) {
		t.Fatal("a mark from before the end of the copy counts:", m, err)
	}
	itMust(t, p.StartOnTrial(ctx, itTo, time.Minute))
	itMust(t, errors.Join(p.ConfirmTrial(ctx, itTo), p.Stop(ctx, itTo)))
	itDiffer(t, slices.DeleteFunc(is(), itGrows), slices.DeleteFunc(want, itGrows))
}

// itGrows is what the made-up phone writes while it runs.
func itGrows(line string) bool { return strings.Contains(line, "/data/busy") }

func TestITMoveTrialEndsByItself(t *testing.T) {
	process := itMachine(t)
	p, ctx := process(), t.Context()
	watched := func(p *Provider) (stop func()) {
		ctx, cancel := context.WithCancel(ctx)
		over := make(chan struct{})
		go func() { defer close(over); p.WatchTrials(ctx) }()
		for !p.watching.Load() {
			time.Sleep(10 * time.Millisecond)
		}
		return func() { cancel(); <-over }
	}
	stops := func(p *Provider) {
		t.Helper()
		for end := time.Now().Add(time.Minute); itState(t, p, itTo) == devices.Running || p.OnTrial(itTo); time.Sleep(200 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the phone runs on without a word")
			}
		}
		if err := p.ConfirmTrial(ctx, itTo); !errors.Is(err, devices.ErrState) {
			t.Fatal(err)
		}
	}
	const most = 20 * time.Second

	stop := watched(p)
	itMust(t, p.StartOnTrial(ctx, itTo, most))
	if s := itState(t, p, itTo); s != devices.Running || !p.OnTrial(itTo) {
		t.Fatal(s)
	}
	stops(p)

	itMust(t, p.StartOnTrial(ctx, itTo, most))
	stop()
	time.Sleep(most / 2)
	if s := itState(t, p, itTo); s != devices.Running {
		t.Fatal("it ended before its time:", s)
	}
	time.Sleep(most/2 + 3*trialLook)
	if s := itState(t, p, itTo); s == devices.Running {
		t.Fatal("this process is dead and the phone runs on:", s)
	}
	p = process()
	stop = watched(p)
	defer func() { stop() }()
	stops(p)

	itMust(t, p.StartOnTrial(ctx, itTo, most))
	itMust(t, p.ConfirmTrial(ctx, itTo))
	time.Sleep(most + 3*trialLook)
	if s := itState(t, p, itTo); s != devices.Running || p.OnTrial(itTo) {
		t.Fatal("a phone that was confirmed stopped", s)
	}
}

// itList writes Android's binary XML: a name with one line of attributes for each package.
func itList(root, tag string, each ...[][2]string) []byte {
	out := []byte("ABX\x00")
	text := func(s string) { out = append(binary.BigEndian.AppendUint16(out, uint16(len(s))), s...) }
	name := func(s string) { out = binary.BigEndian.AppendUint16(out, 0xffff); text(s) }
	out = append(out, 0x32)
	name(root)
	for _, x := range each {
		out = append(out, 0x32)
		name(tag)
		for _, a := range x {
			out = append(out, 0x2f)
			name(a[0])
			text(a[1])
		}
		out = append(out, 0x33)
		name(tag)
	}
	out = append(out, 0x33)
	name(root)
	return out
}

func TestITMoveToTheOtherProcessor(t *testing.T) {
	p, ctx := itMachine(t)(), t.Context()
	app := func(name string) [][2]string {
		return [][2]string{{"name", name}, {"codePath", "/data/app/" + name}, {"primaryCpuAbi", "x86_64"}}
	}
	files := map[string][]byte{
		"system/packages.xml":                     itList("packages", "package", app("org.plain"), app("org.grey")),
		"system/users/0/package-restrictions.xml": itList("package-restrictions", "pkg", [][2]string{{"name", "org.plain"}}, [][2]string{{"name", "org.grey"}}),
		"system/package_cache/x":                  []byte("old"),
		"dalvik-cache/x86_64/boot":                []byte("old"),
		"data/org.grey/files/note":                []byte("kept"),
		"data/org.grey/code_cache/x":              []byte("old"),
		"app/org.plain/base.apk":                  itZip(t, "AndroidManifest.xml"),
		"app/org.plain/oat/x86_64/base.odex":      []byte("old"),
		"app/org.grey/base.apk":                   itZip(t, "AndroidManifest.xml", "lib/x86_64/liba.so"),
		"app/org.grey/lib/x86_64/liba.so":         []byte("old"),
	}
	was := itHeld(t, p, itFrom, itTar(files))
	before := was()
	c := itSides(t, p)
	if _, err := c.Last(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Compare(ctx, true); err != nil {
		t.Fatal(err)
	}
	itMust(t, errors.Join(p.EndCarry(ctx, itFrom, itJob), p.EndCarry(ctx, itTo, itJob)))
	r, err := p.FitData(ctx, itTo, phonefit.Job{Arch: "arm64"})
	if err != nil || r.Was != "amd64" || !r.Changed {
		t.Fatalf("%+v %v", r, err)
	}
	fates := map[string]phonefit.Fate{}
	for _, a := range r.Apps {
		fates[a.Package] = a.Fate
	}
	if fates["org.plain"] != phonefit.Runs || fates["org.grey"] != phonefit.Off {
		t.Fatal(fates)
	}
	there := strings.Join(itHeld(t, p, itTo, nil)(), "\n")
	for _, gone := range []string{"dalvik-cache/x86_64/boot", "package_cache/x", "base.odex", "code_cache/x"} {
		if strings.Contains(there, gone) {
			t.Errorf("%s was made for the other processor and is still there", gone)
		}
	}
	if !strings.Contains(there, "data/org.grey/files/note") {
		t.Error("the data of an app that is switched off is gone")
	}
	itDiffer(t, was(), before)
}

func itZip(t *testing.T, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range names {
		w, err := z.Create(n)
		itMust(t, err)
		_, err = io.WriteString(w, "made of "+n)
		itMust(t, err)
	}
	itMust(t, z.Close())
	return b.Bytes()
}

func itTar(files map[string][]byte) []byte {
	var b bytes.Buffer
	tw := tar.NewWriter(&b)
	made := map[string]bool{".": true}
	for _, n := range slices.Sorted(maps.Keys(files)) {
		var dirs []string
		for d := path.Dir(n); !made[d]; d = path.Dir(d) {
			made[d] = true
			dirs = append(dirs, d)
		}
		for _, d := range slices.Backward(dirs) {
			_ = tw.WriteHeader(&tar.Header{Name: d + "/", Typeflag: tar.TypeDir, Mode: 0o771, Uid: 1000, Gid: 1000, ModTime: time.Unix(1700000000, 0)})
		}
		_ = tw.WriteHeader(&tar.Header{Name: n, Mode: 0o640, Size: int64(len(files[n])), Uid: 1000, Gid: 1000, ModTime: time.Unix(1700000000, 0)})
		_, _ = tw.Write(files[n])
	}
	_ = tw.Close()
	return b.Bytes()
}
