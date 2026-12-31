//go:build it && linux

package podman

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
	community "github.com/popcan-app/popcan/internal/packs/first"
	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	goods "github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// leads joins what an app opens to Popcan with a server on this machine.
type leads string

func (to leads) Take(ctx context.Context, _, _ string, c net.Conn) {
	defer c.Close()
	up, err := (&net.Dialer{}).DialContext(ctx, "tcp", string(to))
	if err != nil {
		return
	}
	defer up.Close()
	var both sync.WaitGroup
	for _, x := range [][2]net.Conn{{up, c}, {c, up}} {
		both.Go(func() {
			_, _ = io.Copy(x[0], x[1])
			if w, ok := x[0].(interface{ CloseWrite() error }); ok {
				_ = w.CloseWrite()
			}
		})
	}
	both.Wait()
}

func answering(t *testing.T, h http.Handler) leads {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() { _ = http.Serve(l, h) }()
	return leads(l.Addr().String())
}

// inwards is a bench whose apps reach Popcan. again starts Popcan anew with the same folders.
func inwards(t *testing.T, to objects.Inward) (b *bench, again func()) {
	t.Helper()
	b = itRuntime(t, func(c *Config) { c.Inward = to })
	return b, func() {
		t.Helper()
		b.halt()
		r, err := New(b.c)
		if err != nil {
			t.Fatal(err)
		}
		b.Runtime = r
		b.watch(t)
	}
}

func stores(p *spec.Plan) {
	p.Network.Exit = spec.NoExit
	p.Storage = []spec.Storage{{Name: "files", Ask: "Pictures", Use: true}}
}

func TestITServerAppsReachPopcanWhereTheirPlanSays(t *testing.T) {
	b, again := inwards(t, answering(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "popcan at %s\n", r.Host)
	})))
	ask := "wget -q -T 5 -O - http://popcan.internal:9000/"
	script := ask + "; for p in 22 53 80 8080 587; do nc -w 2 popcan.internal $p </dev/null && echo open $p || echo closed; done; " +
		"nc -w 2 1.1.1.1 80 </dev/null && echo internet; echo end; while sleep 1; do " + ask + " >/dev/null && echo again; done"
	if err := errors.Join(b.start(t, b.shell("one", script, stores)), b.start(t, b.shell("two", ask+" || echo no such name; echo end; sleep 1000", nil))); err != nil {
		t.Fatal(err)
	}
	got := b.saying(t, "one", "again\n")
	if !strings.Contains(got, "popcan at popcan.internal:9000\n") || strings.Contains(got, "open ") || strings.Count(got, "closed\n") != 5 || strings.Contains(got, "internet") {
		t.Error(got)
	}
	if got := b.saying(t, "two", "end\n"); !strings.Contains(got, "no such name") {
		t.Error("an app without a way finds Popcan", got)
	}
	if _, err := os.Stat(b.waysOf("two")); err == nil {
		t.Error("an app without a way has a folder")
	}
	st, err := os.Stat(filepath.Join(b.waysOf("one"), waysSocket))
	if err != nil || st.Mode().Perm() != 0o660 {
		t.Error(st, err)
	}
	t.Logf("a pipe that leads to Popcan takes %d KiB", b.pipeMemory(t, "one", "memory.current")>>10)

	again()
	was := strings.Count(b.words(t, "one"), "again\n")
	b.until(t, "one", "back", func(run.AppState) bool { return strings.Count(b.words(t, "one"), "again\n") > was+2 })
	if err := errors.Join(b.Stop(t.Context(), "one", 1), b.Remove(t.Context(), "one", 1, true)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(b.waysOf("one")); err == nil {
		t.Error("the way outlives its app")
	}
}

func TestITServerAppsHoldBusyConnectionsBothWays(t *testing.T) {
	const conns, bytesEach = 64, 32 << 20
	came, begin := make(chan struct{}, conns), make(chan struct{})
	b, _ := inwards(t, answering(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		came <- struct{}{}
		<-begin
		_, _ = io.CopyN(w, zeros{}, bytesEach)
	})))
	script := `printf '#!/bin/sh\nprintf "HTTP/1.1 200 OK\\r\\n\\r\\n"; exec cat /dev/zero\n' >/page; chmod +x /page; ` +
		fmt.Sprintf(`(until [ -e /data/go ]; do sleep 1; done; for i in $(seq %d); do (wget -q -O - http://popcan.internal:9000/ | wc -c | grep -qx %d && echo whole || echo cut) & done; wait; echo end) & `, conns, bytesEach) +
		`exec nc -lk -p 8080 -e /page`
	if err := b.start(t, b.shell("one", script, func(p *spec.Plan) {
		stores(p)
		p.Web = &spec.Web{Service: "web", Port: 8080}
		p.Services[0].Limits = spec.Limits{Memory: 1 << 30, MemoryAndSwap: 1 << 30, Processes: 1024}
	})); err != nil {
		t.Fatal(err)
	}
	b.until(t, "one", "up", func(s run.AppState) bool { return s.State == run.Healthy })
	if err := os.WriteFile(filepath.Join(DefaultFolders, "data/one/data/go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for range conns {
		select {
		case <-came:
		case <-time.After(time.Minute):
			t.Fatal("not all of them reach Popcan at once\n", b.words(t, "one"))
		}
	}
	var all sync.WaitGroup
	lost := make(chan error, conns)
	close(begin)
	for range conns {
		c, err := b.Dial(t.Context(), "one", "web", 8080)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		all.Go(func() {
			if _, err := io.CopyN(io.Discard, c, bytesEach); err != nil {
				lost <- err
			}
		})
	}
	all.Wait()
	if len(lost) > 0 {
		t.Errorf("%d pages were cut: %v", len(lost), <-lost)
	}
	if got := b.saying(t, "one", "end\n"); strings.Count(got, "whole\n") != conns {
		t.Error(got)
	}
	t.Logf("the pipe took %d KiB at the most", b.pipeMemory(t, "one", "memory.peak")>>10)
}

const (
	storeKey    = objects.KeyPrefix + "karakeep"
	storeSecret = "secret-of-karakeep"
)

// gateway is a real S3 server that takes the values objectstest.ForApps makes up for karakeep.
func gateway(t *testing.T) (leads, string) {
	t.Helper()
	dir, at := t.TempDir(), "127.0.0.1:17070"
	if err := os.Mkdir(filepath.Join(dir, "karakeep-files"), 0o700); err != nil {
		t.Fatal(err)
	}
	c := exec.CommandContext(t.Context(), "versitygw", "--quiet", "--region", objects.Region, "--port", at, "posix", dir)
	c.Env = append(os.Environ(), "ROOT_ACCESS_KEY="+storeKey, "ROOT_SECRET_KEY="+storeSecret)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	for range 200 {
		if raw, err := net.DialTimeout("tcp", at, time.Second); err == nil {
			_ = raw.Close()
			return leads(at), dir
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("versitygw does not listen")
	return "", ""
}

// holding are the files below a folder that hold exactly this.
func holding(t *testing.T, dir string, data []byte) (out []string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil && bytes.Equal(b, data) {
			out = append(out, p)
		}
		return nil
	})
	return out
}

const karakeepStorage = `
  storage:
    files:
      ask: Pictures, files and the copies of pages
      set:
        web:
          ASSET_STORE_S3_ENDPOINT: $PopcanS3Address
          ASSET_STORE_S3_REGION: $PopcanS3Region
          ASSET_STORE_S3_BUCKET: $PopcanBucket_files
          ASSET_STORE_S3_ACCESS_KEY_ID: $PopcanS3Key
          ASSET_STORE_S3_SECRET_ACCESS_KEY: $PopcanS3Secret
          ASSET_STORE_S3_FORCE_PATH_STYLE: "true"`

func TestITServerAppsKarakeepKeepsItsFilesInABucket(t *testing.T) {
	const app = "karakeep"
	at, dir := gateway(t)
	b, _ := inwards(t, at)
	all, err := goods.FromPacks(community.Packs())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(p goods.Packed) bool { return p.App.Name == app })
	if i < 0 {
		t.Fatal("no pack has it")
	}
	file := all[i].App.Compose
	if !strings.Contains(file, "$PopcanBucket_files") {
		file = strings.Replace(file, "\nx-casaos:", karakeepStorage+"\nx-casaos:", 1)
	}
	over, err := compose.SetChoices(nil, nil, map[string]bool{"files": true})
	if err != nil {
		t.Fatal(err)
	}
	p, lines := compose.Read(compose.Files{Compose: []byte(file), Override: over}, compose.Vars{App: app, TZ: "UTC", PUID: "1000", PGID: "1000"})
	if p.App == "" {
		t.Fatalf("%+v", lines)
	}
	gives := &objectstest.ForApps{}
	v, err := gives.Give(t.Context(), app, p.Storage, "")
	if err != nil {
		t.Fatal(err)
	}
	slot := run.Slot{Plan: p, Placement: 1, Secrets: map[string]string{}, Given: v.Given(), Address: "http://karakeep.example"}
	for _, x := range p.Secrets {
		slot.Secrets[x.Ref] = rand.Text()
	}
	t.Cleanup(func() { _ = b.Stop(context.Background(), app, 1); _ = b.Remove(context.Background(), app, 1, true) })
	if err := b.start(t, slot); err != nil {
		t.Fatal(err)
	}
	well := func() {
		t.Helper()
		for end := time.Now().Add(5 * time.Minute); ; time.Sleep(time.Second) {
			all, err := b.State(t.Context())
			if err == nil && len(all) > 0 && all[0].State == run.Healthy {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("%+v %v\n%s", all, err, b.words(t, app))
			}
		}
	}
	well()
	jar, _ := cookiejar.New(nil)
	page := &http.Client{Jar: jar, Timeout: time.Minute, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return b.Dial(ctx, app, p.Web.Service, p.Web.Port)
	}}}
	ask := func(method, path, kind string, body []byte) []byte {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, slot.Address+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", kind)
		r.Header.Set("Origin", slot.Address)
		res, err := page.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode >= 300 {
			t.Fatalf("%s\n%s %s: %d %.500s %v", b.words(t, app), method, path, res.StatusCode, out, err)
		}
		return out
	}
	ask(http.MethodPost, "/api/auth/sign-up/email", "application/json", []byte(`{"name":"Owner","email":"owner@example.com","password":"Shelf-test-0123456789"}`))
	noise := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	_, _ = rand.Read(noise.Pix)
	var drawn bytes.Buffer
	if err := png.Encode(&drawn, noise); err != nil {
		t.Fatal(err)
	}
	picture := drawn.Bytes()
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	part, err := w.CreatePart(map[string][]string{"Content-Disposition": {`form-data; name="file"; filename="a.png"`}, "Content-Type": {"image/png"}})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(picture)
	_ = w.Close()
	var sent struct{ AssetID string }
	if err := json.Unmarshal(ask(http.MethodPost, "/api/v1/assets", w.FormDataContentType(), form.Bytes()), &sent); err != nil || sent.AssetID == "" {
		t.Fatal(err, sent)
	}
	in := holding(t, dir, picture)
	if len(in) != 1 || !strings.Contains(in[0], "/karakeep-files/") || !strings.Contains(in[0], sent.AssetID) {
		t.Fatal("the picture is not in the bucket", in)
	}
	if left := holding(t, filepath.Join(DefaultFolders, "data", app), picture); len(left) != 0 {
		t.Error("the picture is in the folder of the app too", left)
	}
	t.Logf("in the bucket: %s", strings.TrimPrefix(in[0], dir))
	if err := errors.Join(b.Stop(t.Context(), app, 1), b.Start(t.Context(), app, 1, 0)); err != nil {
		t.Fatal(err)
	}
	well()
	if got := ask(http.MethodGet, "/api/v1/assets/"+sent.AssetID, "", nil); !bytes.Equal(got, picture) {
		t.Errorf("the picture came back with %d bytes of %d", len(got), len(picture))
	}
}
