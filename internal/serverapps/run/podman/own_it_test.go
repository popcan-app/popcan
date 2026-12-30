//go:build it && linux

package podman

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	ownApp    = "ledger"
	ownSecret = "stash:ledger/TOKEN"
	ownValue  = "a-value-nobody-may-see"
)

var nginx = spec.Image{Source: "docker.io/library/nginx", Digest: "sha256:5616878291a2eed594aee8db4dade5878cf7edcb475e59193904b198d9b830de"}

type ownIt struct {
	*bench
	files map[string]string
	fill  map[string]spec.Text
	start []spec.StartCopy
}

// slot is nginx with a configuration folder and a page of its own, and beside it a script that has to be a program and
// writes into its copy of a file.
func (o *ownIt) slot() run.Slot {
	limits := spec.Limits{Memory: 64 << 20, MemoryAndSwap: 64 << 20, Processes: 64}
	p := spec.Plan{
		App: ownApp, Title: "Test", Order: []string{"web", "tool"}, Network: spec.Network{Exit: spec.NoExit},
		Folders: []spec.Folder{{Kind: spec.Own, Name: "data", From: "tool", User: "1000:1000"}},
		Secrets: []spec.Secret{{Name: "TOKEN", Ref: ownSecret}},
		Web:     &spec.Web{Service: "web", Port: 80, Path: "/"},
		Start:   o.start,
		Services: []spec.Service{
			{Name: "web", Image: nginx, Limits: limits, Restart: spec.Restart{When: spec.RestartUnasked}, Mounts: []spec.Mount{
				{Kind: spec.FromFiles, Name: "conf.d", Target: "/etc/nginx/conf.d", ReadOnly: true},
				{Kind: spec.FromFiles, Name: "index.html", Target: "/usr/share/nginx/html/index.html", ReadOnly: true},
			}},
			{Name: "tool", Image: busybox, User: "1000:1000", Command: []spec.Text{spec.Plain("/tool/run.sh")}, Limits: limits, Restart: spec.Restart{When: spec.RestartUnasked}, Mounts: []spec.Mount{
				{Kind: spec.FromFiles, Name: "run.sh", Target: "/tool/run.sh", ReadOnly: true},
				{Kind: spec.FromOwn, Name: "data", Target: "/data"},
			}},
		},
	}
	for _, name := range []string{"conf.d/default.conf", "conf.d/token.conf", "index.html", "run.sh", "settings.ini"} {
		text := o.files[name]
		p.Files = append(p.Files, spec.File{Path: name, Sum: sumOf([]byte(text)), Size: int64(len(text)), Run: strings.HasPrefix(text, "#!"), Fill: o.fill[name]})
	}
	return run.Slot{Plan: p, Placement: 1, Secrets: map[string]string{ownSecret: ownValue}}
}

func (o *ownIt) prepare(t *testing.T) run.Slot {
	t.Helper()
	s := o.slot()
	for _, text := range o.files {
		if err := o.PutFile(t.Context(), ownApp, sumOf([]byte(text)), []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.Pull(t.Context(), []spec.Image{nginx, busybox}, nil); err != nil {
		t.Fatal(err)
	}
	if err := o.Prepare(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (o *ownIt) again(t *testing.T) {
	t.Helper()
	if err := o.Stop(t.Context(), ownApp, 1); err != nil {
		t.Fatal(err)
	}
	if err := o.Start(t.Context(), ownApp, 1, 0); err != nil {
		t.Fatal(err)
	}
}

func (b *bench) page(t *testing.T, app, path string) string {
	t.Helper()
	b.until(t, app, "healthy", func(s run.AppState) bool { return s.State == run.Healthy })
	c, err := b.Dial(t.Context(), app, "web", 80)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: one\r\nConnection: close\r\n\r\n", path); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b2 := make([]byte, 4096)
	n, _ := res.Body.Read(b2)
	return string(b2[:n])
}

func ownItem(b *bench) *ownIt {
	return &ownIt{
		bench: b,
		files: map[string]string{
			"conf.d/default.conf": "server { listen 80; root /usr/share/nginx/html; include /etc/nginx/conf.d/token.conf; }\n",
			"conf.d/token.conf":   "location = /token { return 200 \"$TOKEN\"; }\n",
			"index.html":          "page one\n",
			"run.sh":              "#!/bin/sh\necho begins >>/data/settings.ini\ncat /data/settings.ini\necho \"id $(id -u)\"\n(echo no >/tool/run.sh) 2>/dev/null && echo WROTE\nexec sleep 100000\n",
			"settings.ini":        "token=$TOKEN\n",
		},
		fill: map[string]spec.Text{
			"conf.d/token.conf": {{Text: "location = /token { return 200 \""}, {Secret: ownSecret}, {Text: "\"; }\n"}},
			"settings.ini":      {{Text: "token="}, {Secret: ownSecret}, {Text: "\n"}},
		},
		start: []spec.StartCopy{{From: "settings.ini", To: "data/settings.ini"}},
	}
}

func TestITServerAppsHaveFilesOfTheirOwner(t *testing.T) {
	b := itRuntime(t)
	o := ownItem(b)
	first := o.prepare(t)
	if err := b.Start(t.Context(), ownApp, 1, 0); err != nil {
		t.Fatal(err)
	}
	if got := b.page(t, ownApp, "/"); got != "page one\n" {
		t.Fatalf("%q", got)
	}
	if got := b.page(t, ownApp, "/token"); got != ownValue {
		t.Fatalf("the value was not put in: %q", got)
	}
	settings := DefaultFolders + "/data/" + ownApp + "/data/settings.ini"
	read := func() string {
		t.Helper()
		b, err := os.ReadFile(settings)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	b.until(t, ownApp, "the script to run", func(run.AppState) bool { return strings.Contains(b.words(t, ownApp), "id 1000") })
	if got := read(); got != "token="+ownValue+"\nbegins\n" {
		t.Errorf("the copy: %q", got)
	}
	if strings.Contains(b.words(t, ownApp), "WROTE") {
		t.Error("an app wrote into a file of its owner")
	}

	// The next version waits beside the one that runs, which does not notice.
	o.files["index.html"], o.files["settings.ini"] = "page two\n", "other=$TOKEN\n"
	o.fill["settings.ini"] = spec.Text{{Text: "other="}, {Secret: ownSecret}, {Text: "\n"}}
	second := o.prepare(t)
	if got := b.page(t, ownApp, "/"); got != "page one\n" {
		t.Errorf("a file changed under an app that runs: %q", got)
	}
	o.again(t)
	if got := b.page(t, ownApp, "/"); got != "page two\n" {
		t.Errorf("%q", got)
	}
	b.until(t, ownApp, "the script to run", func(run.AppState) bool { return strings.Count(read(), "begins") == 2 })
	if got := read(); !strings.HasPrefix(got, "token=") {
		t.Errorf("a later start wrote over the copy: %q", got)
	}

	if err := b.Prepare(t.Context(), first); err != nil {
		t.Fatal("going back sent the files once more:", err)
	}
	o.again(t)
	if got := b.page(t, ownApp, "/"); got != "page one\n" {
		t.Errorf("after going back: %q", got)
	}
	if err := b.Prepare(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	folder := func(p spec.Plan) string { return b.ownFolder(p) }
	if _, err := os.Stat(folder(second.Plan)); !os.IsNotExist(err) {
		t.Error("a version nobody needs stayed", err)
	}

	if err := b.Stop(t.Context(), ownApp, 1); err != nil {
		t.Fatal(err)
	}
	page := folder(first.Plan) + "/index.html"
	if err := os.Remove(page); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", page); err != nil {
		t.Fatal(err)
	}
	if err := b.Start(t.Context(), ownApp, 1, 0); err != nil {
		t.Fatal(err)
	}
	if got := b.page(t, ownApp, "/"); got != "page one\n" {
		t.Errorf("what lay there was taken for the file: %q", got)
	}

	// What a restart of the machine leaves: no container runs, and everything else is where it was.
	there, err := b.list(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range there {
		if c.runs() {
			if err := b.act(t.Context(), name, "kill", url.Values{"signal": {"KILL"}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	b.until(t, ownApp, "off", func(s run.AppState) bool { return s.State != run.Healthy })
	if got := b.page(t, ownApp, "/"); got != "page one\n" {
		t.Errorf("after a restart: %q", got)
	}

	for name := range there {
		var all any
		if err := b.e.Do(t.Context(), http.MethodGet, at(name, "json"), nil, nil, &all); err == nil && strings.Contains(fmt.Sprint(all), ownValue) {
			t.Error("the engine shows a value in", name)
		}
	}
	for _, dir := range []string{b.c.Dir, DefaultFolders + "/files"} {
		if err := holds(dir, ownValue); err != nil {
			t.Error(err)
		}
	}
	if err := b.Remove(t.Context(), ownApp, 1, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(DefaultFolders + "/files/" + ownApp); !os.IsNotExist(err) {
		t.Error("the files stayed after the app", err)
	}
	if !strings.Contains(read(), "begins") {
		t.Error("the data went with the app")
	}
}

func holds(dir, value string) error {
	list, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range list {
		name := dir + "/" + e.Name()
		if e.IsDir() {
			if err := holds(name, value); err != nil {
				return err
			}
			continue
		}
		if b, err := os.ReadFile(name); err == nil && strings.Contains(string(b), value) {
			return fmt.Errorf("%s holds a value", name)
		}
	}
	return nil
}

const ownCompose = `name: ledger
services:
  web:
    image: docker.io/library/nginx:1.29-alpine
    volumes: ["./files/conf.d:/etc/nginx/conf.d", "./files/index.html:/usr/share/nginx/html/index.html", "./data:/data"]
    deploy: {resources: {limits: {memory: 64M}}}
x-popcan:
  version: 1
  web: {service: web, port: 80}
  secrets: {TOKEN: {make: password}}
  fill: [files/conf.d/token.conf]
  start: [{from: files/index.html, to: ./data/first.html}]
`

func TestITServerAppsMoveWithTheFilesOfTheirOwner(t *testing.T) {
	here, far := itEngine(t, false), itEngine(t, true)
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for i, id := range []string{itHome, itAttic} {
		if err := st.Q.MachineAdd(ctx, db.MachineAddParams{ID: id, Name: id, PublicKey: id, Address: "10.77.0." + strconv.Itoa(i+1), Now: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Q.MachineSelfPut(ctx, db.MachineSelfPutParams{Machine: itHome, KeySecret: "key"}); err != nil {
		t.Fatal(err)
	}
	m := serverapps.New(serverapps.Options{
		Store: st, Runtimes: serverappstest.Runtimes{"": here.Runtime, itAttic: far.Runtime}, Secrets: memory.New(), Files: &serverappstest.Files{},
		Digests: fixedDigests(nginx.Digest), Carry: itLine{"": here.Runtime, itAttic: far.Runtime},
		Machines: func(context.Context) ([]machines.AppMachine, error) {
			return []machines.AppMachine{{ID: itHome, Main: true, State: machines.Works}, {ID: itAttic, State: machines.Works}}, nil
		},
		On: func(context.Context) bool { return true },
		Room: func(context.Context, string) serverapps.ServerAppRoom {
			return serverapps.ServerAppRoom{Memory: 4 << 30, Disk: 50 << 30}
		},
		Tell: func(context.Context, serverapps.Notice) {}, Now: time.Now, Log: slog.Default(),
		Opens: func(context.Context, string, spec.Web) string { return "http://192.0.2.1:8101" },
	})
	life, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { defer close(ended); m.Run(life) }()
	defer func() { stop(); <-ended }()
	owner := serverapps.By{Key: "owner", Owner: true}
	wait := func(j serverapps.ServerJob, err error) {
		t.Helper()
		for end := time.Now().Add(5 * time.Minute); err == nil && j.Status == serverapps.JobRunning && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			j, err = m.Job(ctx, j.ID)
		}
		if err != nil || j.Status != serverapps.JobDone {
			t.Fatalf("%+v %v\nhere:\n%s\nfar:\n%s", j, err, wrote(here, ownApp), wrote(far, ownApp))
		}
	}
	o := ownItem(here)
	put := func(page string) {
		t.Helper()
		o.files["index.html"] = page
		own := map[string]serverapps.OwnFile{}
		for _, name := range []string{"conf.d/default.conf", "conf.d/token.conf", "index.html"} {
			b := []byte(o.files[name])
			own[name] = serverapps.OwnFile{Own: compose.Own{Sum: sumOf(b), Size: int64(len(b)), Text: string(b)}, Data: b}
		}
		c, err := m.PutDraft(ctx, ownApp, serverapps.ServerAppFiles{Compose: ownCompose, Own: own}, owner)
		if err != nil || c.Plan == nil {
			t.Fatalf("%+v %v", c, err)
		}
		a, err := m.Apply(ctx, ownApp, serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true}, owner)
		if err != nil {
			t.Fatal(err)
		}
		wait(*a.Job, nil)
	}
	put("one")
	put("two")
	if got := here.page(t, ownApp, "/"); got != "two" {
		t.Fatalf("%q", got)
	}
	token := here.page(t, ownApp, "/token")
	wait(m.Move(ctx, ownApp, serverapps.ServerAppMove{Machine: itAttic}, owner))
	if got := far.page(t, ownApp, "/"); got != "two" {
		t.Fatalf("on the other machine: %q", got)
	}
	if got := far.page(t, ownApp, "/token"); got != token || token == "" || strings.Contains(token, "TOKEN") {
		t.Fatal("another value on the other machine")
	}
	if b, err := os.ReadFile("/var/lib/popcan-apps/attic/data/" + ownApp + "/data/first.html"); err != nil || string(b) != "one" {
		t.Errorf("the copy did not move as data: %q %v", b, err)
	}
	wait(m.GoBack(ctx, ownApp, owner))
	if got := here.page(t, ownApp, "/"); got != "two" {
		t.Fatalf("back again: %q", got)
	}
	wait(m.Remove(ctx, ownApp, true, owner))
}
