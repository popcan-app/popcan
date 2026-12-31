package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	backup "github.com/popcan-app/popcan/internal/backup/engine"
)

const backupKey = "canary-key"

type backupEngine struct {
	mu     sync.Mutex
	calls  []call
	said   []byte
	code   int
	hang   chan struct{}
	broken string
	answer string
	// oom is the look at the container that finds it killed for want of memory.
	oom    int32
	looks  atomic.Int32
	source string
	data   string
}

func (f *backupEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, apiVersion)
	f.mu.Lock()
	f.calls = append(f.calls, call{r.Method, path, r.URL.RawQuery, string(body)})
	f.mu.Unlock()
	if f.broken != "" && strings.HasSuffix(path, f.broken) {
		fail(w, 500, "no")
		return
	}
	switch {
	case r.URL.Path == "/version":
		_, _ = w.Write([]byte(`{"MinAPIVersion":"1.24","Components":[{"Name":"Podman Engine"}]}`))
	case strings.HasPrefix(path, "/images/"):
		_, _ = w.Write([]byte(`{"Id":"i"}`))
	case path == "/volumes/gone":
		fail(w, 404, "no such volume")
	case path == "/containers/self/json":
		writeJSON(w, 200, map[string]any{"Id": "self", "Image": "i", "Config": map[string]any{"Image": "example.com/popcan:1"}, "Mounts": []map[string]any{
			{"Source": "/run/podman", "Destination": "/run/podman"}, {"Source": f.source, "Destination": f.data},
		}})
	case strings.HasSuffix(path, "-fence/attach"):
		c, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_, _ = io.WriteString(c, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			_ = c.Close()
		}
	case strings.HasSuffix(path, "/attach"):
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(f.said)
		_ = http.NewResponseController(w).Flush()
		if f.hang != nil {
			<-f.hang
		}
	case strings.HasSuffix(path, "/stop"):
		if f.hang != nil {
			close(f.hang)
		}
	case strings.HasSuffix(path, "/wait"):
		if f.answer != "" {
			_, _ = io.WriteString(w, f.answer)
			return
		}
		writeJSON(w, 200, map[string]int{"StatusCode": f.code})
	case strings.HasPrefix(path, "/containers/popcan-backup-") && strings.HasSuffix(path, "/json"):
		writeJSON(w, 200, map[string]any{"State": map[string]any{"ExitCode": f.code, "OOMKilled": f.oom > 0 && f.looks.Add(1) >= f.oom}})
	case path == "/containers/create", path == "/volumes/create":
		writeJSON(w, 201, map[string]string{"Id": "c"})
	case path == "/containers/json":
		id := "old-fence"
		if strings.Contains(r.URL.RawQuery, "helper") {
			id = "old-helper"
		}
		writeJSON(w, 200, []map[string]string{{"Id": id}})
	}
}

func (f *backupEngine) find(method, part string) []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if c.method == method && strings.Contains(c.path, part) {
			out = append(out, c)
		}
	}
	return out
}

func backupsOn(t *testing.T, f *backupEngine) *Backups {
	t.Helper()
	hs := httptest.NewServer(f)
	t.Cleanup(hs.Close)
	root := t.TempDir()
	f.data, f.source = root, "/srv/popcan"
	return NewBackups("one", func(context.Context) Config { return Config{Socket: hs.URL, Self: "self"} })
}

func backupCommand(f *backupEngine) backup.Command {
	return backup.Command{
		Area: "popcan", Dir: backup.NameData, Args: []backup.Word{backup.Text("backup"), backup.Text("."), backup.Text("-r"), backup.PathOf(backup.NameArea)},
		Env:    []backup.Var{{Name: "RESTIC_PASSWORD_FILE", Value: backup.PathOf(backup.NameKey)}},
		Mounts: []backup.Mount{{Name: backup.NameArea, Folder: filepath.Join(f.data, "areas", "popcan"), Write: true}, {Name: backup.NameData, Folder: f.data}},
		Files:  []backup.File{{Name: backup.NameKey, Data: backup.NewSecret(backupKey)}},
	}
}

func (f *backupEngine) made(t *testing.T) containerConfig {
	t.Helper()
	var cc containerConfig
	made := f.find(http.MethodPost, "/containers/create")
	if len(made) != 1 {
		t.Fatal(made)
	}
	if err := json.Unmarshal([]byte(made[0].body), &cc); err != nil {
		t.Fatal(err)
	}
	return cc
}

func TestABackupContainerSeesOnlyItsFolders(t *testing.T) {
	t.Parallel()
	f := &backupEngine{said: append(frame(1, "out"), frame(2, "err")...), code: 3}
	b := backupsOn(t, f)
	c := backupCommand(f)
	var out, said bytes.Buffer
	c.Out, c.Err = &out, &said
	code, err := b.Run(t.Context(), c)
	if err != nil || code != 3 || out.String() != "out" || said.String() != "err" {
		t.Fatal(code, err, out.String(), said.String())
	}
	if soft := f.find(http.MethodPost, "/update"); len(soft) != 1 || soft[0].body != `{"unified":{"memory.high":"1073741824"}}` {
		t.Error("the soft limit of memory", soft)
	}
	cc := f.made(t)
	hc := cc.HostConfig
	if cc.User != "65532:65532" || cc.WorkingDir != "/mnt/data" || hc.NetworkMode != "none" || !hc.ReadonlyRootfs || !slices.Equal(hc.CapDrop, []string{"ALL"}) || len(hc.CapAdd) != 0 ||
		!slices.Equal(hc.SecurityOpt, []string{"no-new-privileges"}) || hc.Memory != 1280<<20 || hc.MemorySwap != hc.Memory || hc.PidsLimit != 64 || hc.NanoCpus != 2e9 || hc.LogConfig.Type != "none" {
		t.Errorf("%+v", cc)
	}
	if !slices.Equal(cc.Cmd, []string{"sidecar", "restic", "backup", ".", "-r", "/mnt/area"}) || !slices.Contains(cc.Env, "RESTIC_PASSWORD_FILE=/run/popcan/files/key") {
		t.Errorf("%q %q", cc.Cmd, cc.Env)
	}
	want := []mount{
		{Type: "volume", Target: "/run/popcan"},
		{Type: "volume", Source: "popcan-backup-cache-one", Target: "/run/popcan-cache"},
		{Type: "bind", Source: "/srv/popcan/areas/popcan", Target: "/mnt/area"},
		{Type: "bind", Source: "/srv/popcan", Target: "/mnt/data", ReadOnly: true},
	}
	if !slices.Equal(hc.Mounts, want) {
		t.Errorf("%+v", hc.Mounts)
	}
	given := false
	for _, x := range f.calls {
		if strings.HasSuffix(x.path, "/archive") && strings.Contains(x.body, backupKey) {
			given = true
			tr := tar.NewReader(strings.NewReader(x.body))
			for h, err := tr.Next(); err == nil; h, err = tr.Next() {
				if h.Name != "./" && (h.Uid != 65532 || h.Mode&0o077 != 0) {
					t.Errorf("%s belongs to %d with %o", h.Name, h.Uid, h.Mode)
				}
			}
		} else if strings.Contains(x.body+x.query, backupKey) {
			t.Errorf("the key is in %s", x.path)
		}
	}
	if !given {
		t.Error("the key was not given")
	}
	if len(f.find(http.MethodDelete, "/containers/popcan-backup-")) != 1 {
		t.Error("the container stays")
	}
}

func TestOnlyAVolumeGivesRights(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		mounts []backup.Mount
		caps   []string
	}{
		"backup":  {[]backup.Mount{{Name: "data", Volume: "copy"}}, []string{"DAC_READ_SEARCH"}},
		"restore": {[]backup.Mount{{Name: "data", Volume: "new", Write: true}}, copyCaps},
		"none":    {nil, nil},
	} {
		f := &backupEngine{}
		b := backupsOn(t, f)
		if _, err := b.Run(t.Context(), backup.Command{Area: "phone", Args: []backup.Word{backup.Text("x")}, Mounts: c.mounts}); err != nil {
			t.Fatal(name, err)
		}
		cc := f.made(t)
		if cc.User != "65532:65532" || !slices.Equal(cc.HostConfig.CapAdd, c.caps) || !slices.Equal(cc.HostConfig.CapDrop, []string{"ALL"}) {
			t.Errorf("%s: %s %v", name, cc.User, cc.HostConfig.CapAdd)
		}
		if at := len(cc.HostConfig.Mounts) - 1; c.mounts != nil && cc.HostConfig.Mounts[at].Target != "/mnt/data/data" {
			t.Errorf("%s: %+v", name, cc.HostConfig.Mounts[at])
		}
	}
}

func TestWhatABackupContainerMayNotMount(t *testing.T) {
	t.Parallel()
	f := &backupEngine{}
	b := backupsOn(t, f)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(f.data, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.data, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]backup.Mount{
		"a link":                  {Name: "data", Folder: filepath.Join(f.data, "link")},
		"below a link":            {Name: "data", Folder: filepath.Join(f.data, "link", "a"), Write: true},
		"a file":                  {Name: "data", Folder: filepath.Join(f.data, "file")},
		"not on the host":         {Name: "data", Folder: outside},
		"beside the mount":        {Name: "data", Folder: f.data + "-other", Write: true},
		"a folder that is absent": {Name: "data", Folder: filepath.Join(f.data, "absent")},
		"a volume that is absent": {Name: "data", Volume: "gone"},
	} {
		c := backup.Command{Area: "popcan", Args: []backup.Word{backup.Text("x")}, Dir: "data", Mounts: []backup.Mount{m}}
		if _, err := b.Run(t.Context(), c); !errors.Is(err, backup.ErrCannotRun) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if made := f.find(http.MethodPost, "/containers/create"); len(made) != 0 {
		t.Error(made)
	}
}

func TestABackupThatEndsEarly(t *testing.T) {
	t.Parallel()
	own := errors.New("the owner stopped it")
	f := &backupEngine{hang: make(chan struct{}), said: frame(1, "out")}
	b := backupsOn(t, f)
	c := backupCommand(f)
	ctx, cancel := context.WithCancelCause(t.Context())
	c.Out = writerFunc(func([]byte) (int, error) { cancel(own); return 3, nil })
	if _, err := b.Run(ctx, c); !errors.Is(err, own) {
		t.Fatal(err)
	}
	if stops := f.find(http.MethodPost, "/stop"); len(stops) != 1 || stops[0].query != "t=10" {
		t.Error(stops)
	}
	f = &backupEngine{hang: make(chan struct{}), said: frame(1, "out")}
	b = backupsOn(t, f)
	c = backupCommand(f)
	c.Out = writerFunc(func([]byte) (int, error) { return 0, own })
	if _, err := b.Run(t.Context(), c); !errors.Is(err, own) {
		t.Fatal(err)
	}
	for _, part := range []string{"/archive", "/attach", "/start", "/create"} {
		f = &backupEngine{broken: part}
		b = backupsOn(t, f)
		if _, err := b.Run(t.Context(), backupCommand(f)); !errors.Is(err, backup.ErrCannotRun) {
			t.Errorf("%s: %v", part, err)
		}
		if len(f.find(http.MethodDelete, "/containers/popcan-backup-")) != 1 {
			t.Errorf("%s: the container stays", part)
		}
	}
	for _, f := range []*backupEngine{{broken: "/wait"}, {answer: "{}"}, {answer: `{"StatusCode":-1}`}} {
		b = backupsOn(t, f)
		if _, err := b.Run(t.Context(), backupCommand(f)); !errors.Is(err, backup.ErrInterrupted) {
			t.Errorf("%q: %v", f.answer, err)
		}
	}
	for oom, want := range map[int32]error{1: backup.ErrMemory, 3: backup.ErrMemory, 0: backup.ErrInterrupted} {
		f := &backupEngine{code: 137, oom: oom}
		b = backupsOn(t, f)
		if _, err := b.Run(t.Context(), backupCommand(f)); !errors.Is(err, want) {
			t.Errorf("the engine says at look %d that memory ran out: %v", oom, err)
		}
	}
}

func TestNothingRunsWithoutItsFence(t *testing.T) {
	t.Parallel()
	f := &backupEngine{}
	b := backupsOn(t, f)
	c := backupCommand(f)
	c.Ends = []backup.End{{Host: "place.example", Port: 443}}
	if _, err := b.Run(t.Context(), c); !errors.Is(err, backup.ErrCannotRun) {
		t.Fatal(err)
	}
	if made := f.find(http.MethodPost, "/containers/create"); len(made) != 1 || !strings.Contains(made[0].body, `"fence","proxy"`) {
		t.Error(made)
	}
	if gone := f.find(http.MethodDelete, "/containers/popcan-backup-"); len(gone) != 2 {
		t.Error(gone)
	}
}

func TestRunsThatMakeTheCacheAtTheSameTime(t *testing.T) {
	t.Parallel()
	f := &backupEngine{broken: "/volumes/create"}
	if code, err := backupsOn(t, f).Run(t.Context(), backupCommand(f)); err != nil || code != 0 {
		t.Fatalf("another run made the cache first: %d %v", code, err)
	}
}

func TestSweepingBackups(t *testing.T) {
	t.Parallel()
	f := &backupEngine{}
	b := backupsOn(t, f)
	if err := b.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	gone := f.find(http.MethodDelete, "/containers/")
	if len(gone) != 2 || gone[0].path != "/containers/old-helper" || gone[1].path != "/containers/old-fence" {
		t.Error(gone)
	}
	for _, c := range f.find(http.MethodGet, "/containers/json") {
		if !strings.Contains(c.query, "app.popcan.backup%3Done") {
			t.Error(c.query)
		}
	}
}
