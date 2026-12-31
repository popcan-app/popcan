//go:build it

package shelf_test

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
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

const (
	cloudPort   = "7071"
	cloudKey    = "cloud-key-of-the-test"
	cloudSecret = "cloud-secret-of-the-test-0123456789"
	bucket      = "karakeep-files"
)

// cloud is another S3 server on this machine that plays the provider.
type cloud struct {
	t   *testing.T
	dir string
	cmd *exec.Cmd
}

func (c *cloud) start() {
	c.t.Helper()
	at := net.JoinHostPort(*homeAt, cloudPort)
	c.cmd = exec.CommandContext(context.WithoutCancel(c.t.Context()), "/it/versitygw", "--port", at, "--access", cloudKey, "--secret", cloudSecret, "--region", "eu-test-1", "--quiet", "posix", c.dir)
	if err := c.cmd.Start(); err != nil {
		c.t.Fatal(err)
	}
	for range 100 {
		if x, err := net.DialTimeout("tcp", at, time.Second); err == nil {
			_ = x.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	c.t.Fatal("the other S3 server does not listen")
}

func (c *cloud) stop() {
	_ = c.cmd.Process.Kill()
	_ = c.cmd.Wait()
}

// files are the files of the app below a folder, by their size.
func filesIn(dir string) int {
	n := 0
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && !strings.Contains(path, "/.") && !strings.Contains(path, "popcan-moved-") {
			n++
		}
		return nil
	})
	return n
}

// writer uploads pictures all the time and remembers those the app said yes to.
type writer struct {
	m     *machine
	v     *visit
	mu    sync.Mutex
	kept  map[string][]byte
	fails []string
	end   chan struct{}
	over  chan struct{}
}

func picture(t *testing.T) []byte {
	t.Helper()
	noise := image.NewNRGBA(image.Rect(0, 0, 96, 96))
	_, _ = rand.Read(noise.Pix)
	var out bytes.Buffer
	if err := png.Encode(&out, noise); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func (w *writer) send(b []byte) (string, error) {
	var form bytes.Buffer
	f := multipart.NewWriter(&form)
	part, err := f.CreatePart(map[string][]string{"Content-Disposition": {`form-data; name="file"; filename="a.png"`}, "Content-Type": {"image/png"}})
	if err != nil {
		return "", err
	}
	_, _ = part.Write(b)
	_ = f.Close()
	code, out, err := w.ask(http.MethodPost, "/api/v1/assets", f.FormDataContentType(), form.Bytes())
	if err != nil {
		return "", err
	}
	var sent struct{ AssetID string }
	if code >= 300 || json.Unmarshal(out, &sent) != nil || sent.AssetID == "" {
		return "", fmt.Errorf("%d %.200s", code, out)
	}
	return sent.AssetID, nil
}

func (w *writer) ask(method, path, kind string, body []byte) (int, []byte, error) {
	r, err := http.NewRequestWithContext(w.m.t.Context(), method, w.v.at+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	r.Header.Set("Origin", w.v.at)
	r.Header.Set("Referer", w.v.at+"/")
	if kind != "" {
		r.Header.Set("Content-Type", kind)
	}
	res, err := w.v.c.Do(r)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	return res.StatusCode, out, err
}

func (w *writer) one() {
	b := picture(w.m.t)
	id, err := w.send(b)
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		w.fails = append(w.fails, err.Error())
		return
	}
	w.kept[id] = b
}

func (w *writer) begin() {
	w.end, w.over = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(w.over)
		for {
			select {
			case <-w.end:
				return
			case <-time.After(700 * time.Millisecond):
				w.one()
			}
		}
	}()
}

func (w *writer) rest() {
	close(w.end)
	<-w.over
}

// all looks whether every picture the app took is there as it was sent.
func (w *writer) all(when string) {
	w.m.t.Helper()
	bad := 0
	for id, b := range w.kept {
		code, got, err := w.ask(http.MethodGet, "/api/v1/assets/"+id, "", nil)
		if err != nil || code != http.StatusOK || !bytes.Equal(got, b) {
			if bad++; bad < 4 {
				w.m.t.Errorf("%s: picture %s: %d, %d bytes of %d, %v", when, id, code, len(got), len(b), err)
			}
		}
	}
	w.m.t.Logf("%s: %d pictures, %d wrong or gone, %d were refused", when, len(w.kept), bad, len(w.fails))
}

func (m *machine) move() (b objects.BucketMove) {
	m.t.Helper()
	m.call(http.MethodGet, "/buckets/"+bucket+"/move", nil, &b)
	return b
}

func (m *machine) step(want objects.MoveStep, most time.Duration) objects.BucketMove {
	m.t.Helper()
	began, last := time.Now(), ""
	var b objects.BucketMove
	m.until("the move", most, func() (bool, string) {
		if err := m.ask(http.MethodGet, "/buckets/"+bucket+"/move", nil, &b); err != nil {
			return false, err.Error()
		}
		if now := fmt.Sprint(b.Step, " ", b.Code); now != last {
			m.t.Logf("move after %s: %s, %d of %d files", time.Since(began).Round(time.Second), now, b.DoneFiles, b.Files)
			last = now
		}
		return b.Step == want, last
	})
	return b
}

func (m *machine) enterAgain(w *writer, words map[string]string, test []shelf.Request) {
	m.t.Helper()
	w.v = m.enter(words)
	w.v.must("sign in", test)
}

func TestITStorage(t *testing.T) {
	pack, ok := packIn(t, *now)
	if !ok || !strings.Contains(pack.App.Compose, "$PopcanBucket_files") {
		t.Fatalf("no pack has an app %q that can keep its files in a bucket", *app)
	}
	a, test, m := pack.App, pack.Test, &machine{t: t}
	m.open(place{*homeAt, ""})
	m.call(http.MethodPost, "/packs/notice", map[string]int{"version": packs.NoticeVersion}, nil)
	m.until("the engine", time.Minute, func() (bool, string) {
		out, err := exec.CommandContext(t.Context(), "podman", "--url", appsEngine, "info").CombinedOutput()
		return err == nil, string(out)
	})
	m.signIn()

	var home, far objects.StorageCard
	m.call(http.MethodPost, "/storages", objects.StorageAdd{Name: "Home storage", Usual: true}, &home)
	m.until("the storage", 15*time.Minute, func() (bool, string) {
		m.call(http.MethodGet, "/storages/"+home.ID, nil, &home)
		return home.State == objects.Works, fmt.Sprintf("%s %+v", home.State, home.Making)
	})
	t.Logf("own storage: %+v", home.Can)

	c := &cloud{t: t, dir: t.TempDir()}
	c.start()
	t.Cleanup(c.stop)
	try := func(address string) (out objects.StorageTry, err error) {
		if err := m.ask(http.MethodPost, "/storages/tests", objects.StorageAsk{Kind: objects.Outside, Provider: "other", Address: address, Region: "eu-test-1", Key: cloudKey, Secret: cloudSecret}, &out); err != nil {
			return out, err
		}
		m.until("the test of the storage", 6*time.Minute, func() (bool, string) {
			m.call(http.MethodGet, "/storages/tests/"+out.ID, nil, &out)
			return out.Status != "running", out.Step
		})
		return out, nil
	}
	for _, address := range []string{"http://127.0.0.1:8080", "http://localhost:8080", "http://[::1]:8080", "http://169.254.169.254", "http://0.0.0.0:8080"} {
		if got, err := try(address); err == nil && got.Status == "done" {
			t.Errorf("%s was taken as a storage", address)
		}
	}
	tried, err := try("http://" + net.JoinHostPort(*homeAt, cloudPort))
	if err != nil || tried.Status != "done" {
		t.Fatalf("%+v %v", tried, err)
	}
	m.signIn()
	m.call(http.MethodPost, "/storages", objects.StorageAdd{Name: "Cloud", Try: tried.ID}, &far)

	var k serverapps.ServerAppCheck
	m.call(http.MethodPut, "/server-apps/"+a.Name+"/draft", serverapps.ServerAppFiles{Compose: a.Compose, Answers: test.Answers}, &k)
	if k.Plan == nil || k.Storage == nil || len(k.Storage.Asks) != 1 || len(k.Storage.Offers) != 2 {
		t.Fatalf("%+v", k)
	}
	var done serverapps.ServerAppApplied
	m.call(http.MethodPost, "/server-apps/"+a.Name+"/apply", serverapps.ServerAppApply{Plan: k.Plan.Hash, Yes: true, Secrets: test.Secrets, Storage: map[string]string{"files": home.ID}}, &done)
	m.job(*done.Job)
	words := map[string]string{"login": "owner", "password": appWord}
	if d := m.detail(); len(d.Buckets) != 1 || d.Buckets[0].Bucket != bucket {
		t.Fatalf("%+v", d.Buckets)
	}
	v := m.enter(words)
	v.must("first", test.First)
	v.must("sign in", test.SignIn)
	words = v.words

	w := &writer{m: m, v: v, kept: map[string][]byte{}}
	for range 20 {
		w.one()
	}
	if len(w.kept) != 20 {
		t.Fatal("the app does not take pictures:", w.fails, "\n", m.log())
	}
	w.all("in the own storage")
	at, err := filepath.Glob("/var/lib/popcan-apps/data/popcan-storage-*/*/" + bucket)
	if err != nil || len(at) != 1 || filesIn(at[0]) < 20 {
		t.Fatalf("the pictures are not in the own storage: %v %v", at, err)
	}

	w.begin()
	var b objects.BucketMove
	m.call(http.MethodPost, "/buckets/"+bucket+"/move/look", map[string]string{"to": far.ID}, &b)
	b = m.step(objects.MovePlanned, 6*time.Minute)
	t.Logf("plan: %+v", b.Plan)
	m.call(http.MethodPost, "/buckets/"+bucket+"/move/start", map[string]string{"move": b.ID}, nil)
	b = m.step(objects.MoveOpen, 40*time.Minute)
	t.Logf("the writes waited %d ms", b.Waited)
	time.Sleep(5 * time.Second)
	w.rest()
	w.all("at the provider")
	if n := filesIn(c.dir); n < len(w.kept) {
		t.Fatalf("%d files at the provider, %d pictures", n, len(w.kept))
	}

	was := filesIn(at[0])
	c.stop()
	if _, err := w.send(picture(t)); err == nil {
		t.Error("the app took a picture while its storage was away")
	}
	if code, _, err := w.ask(http.MethodGet, "/", "", nil); err != nil || code >= 500 {
		t.Errorf("the app does not answer while its storage is away: %d %v", code, err)
	}
	c.start()
	m.until("pictures again", 2*time.Minute, func() (bool, string) {
		b := picture(t)
		id, err := w.send(b)
		if err != nil {
			return false, err.Error()
		}
		w.kept[id] = b
		return true, ""
	})
	if filesIn(at[0]) != was {
		t.Error("the old side was written to after the switch")
	}
	w.all("after the provider was away")

	w.begin()
	var back objects.BucketMoveBack
	m.call(http.MethodGet, "/buckets/"+bucket+"/move/back", nil, &back)
	t.Logf("way back: %+v", back)
	m.call(http.MethodPost, "/buckets/"+bucket+"/move/back", map[string]bool{}, nil)
	b = m.step(objects.MoveOver, 40*time.Minute)
	time.Sleep(5 * time.Second)
	w.rest()
	w.all("back in the own storage")
	c.stop()
	w.all("with the provider off")
	c.start()
	m.call(http.MethodPost, "/buckets/"+bucket+"/move/clean", map[string]any{"move": b.ID, "remove": true}, nil)
	m.until("the end of the old files", 2*time.Minute, func() (bool, string) { n := filesIn(c.dir); return n == 0, fmt.Sprint(n) })

	copied := m.copy()
	m.until("the backup of the bucket", 10*time.Minute, func() (bool, string) {
		var all serverapps.ServerAppCopies
		m.call(http.MethodGet, "/server-apps/"+*app+"/copies", nil, &all)
		return all.Files != nil && all.Files.Made[copied] > 0, fmt.Sprintf("%+v", all.Files)
	})
	later := picture(t)
	late, err := w.send(later)
	if err != nil {
		t.Fatal(err)
	}
	lost := ""
	for id := range w.kept {
		lost = id
		break
	}
	hit, _ := filepath.Glob(filepath.Join(at[0], "*", lost))
	if len(hit) == 0 {
		hit, _ = filepath.Glob(filepath.Join(at[0], "*", "*", lost))
	}
	for _, x := range hit {
		if err := os.RemoveAll(x); err != nil {
			t.Fatal(err)
		}
	}
	if len(hit) == 0 {
		t.Error("no picture was found on the disk")
	}
	var j serverapps.ServerJob
	m.signIn()
	m.call(http.MethodPost, "/server-apps/"+*app+"/restore", serverapps.ServerAppRestore{Copy: copied, Files: true}, &j)
	m.job(j)
	m.enterAgain(w, words, test.SignIn)
	w.all("after the backup came back")
	if code, _, _ := w.ask(http.MethodGet, "/api/v1/assets/"+late, "", nil); code == http.StatusOK {
		t.Error("a picture from after the backup is still there")
	}

	m.signIn()
	m.call(http.MethodPost, "/server-apps/"+*app+"/put-away", serverapps.ServerAppPutAway{}, &j)
	m.job(j)
	var away []serverapps.ServerAppAway
	m.call(http.MethodGet, "/server-apps-away", nil, &away)
	if len(away) != 1 || filesIn(at[0]) < len(w.kept) {
		t.Fatalf("%+v %d", away, filesIn(at[0]))
	}
	var cards []objects.BucketCard
	m.call(http.MethodGet, "/buckets", nil, &cards)
	if len(cards) != 1 || !cards[0].PutAway || cards[0].Title == "" {
		t.Errorf("%+v", cards)
	}
	m.signIn()
	m.call(http.MethodPost, "/server-apps-away/"+away[0].ID+"/bring", serverapps.ServerAppBringAway{}, &j)
	m.job(j)
	m.enterAgain(w, words, test.SignIn)
	w.all("after it was put away")

	said := m.run("podman", "logs", "popcan") + m.log()
	for _, path := range []string{"/storages", "/buckets", "/buckets/" + bucket, "/server-apps/" + *app} {
		var raw json.RawMessage
		m.call(http.MethodGet, path, nil, &raw)
		said += string(raw)
	}
	for _, word := range []string{cloudSecret, url.QueryEscape(cloudSecret)} {
		if strings.Contains(said, word) {
			t.Error("the secret of the provider is in a log or a page")
		}
	}
	for line := range strings.Lines(said) {
		if low := strings.ToLower(line); strings.Contains(low, "storage") && (strings.Contains(low, "warn") || strings.Contains(low, "error")) {
			t.Logf("log: %.400s", line)
		}
	}

	m.signIn()
	m.call(http.MethodDelete, "/server-apps/"+*app+"?data=true", nil, &j)
	m.job(j)
	if _, err := os.Stat(at[0]); !errors.Is(err, os.ErrNotExist) {
		t.Error("the bucket is still there after the app was removed with its files")
	}
	for _, x := range []objects.StorageCard{home, far} {
		m.signIn()
		m.call(http.MethodDelete, "/storages/"+x.ID, nil, nil)
	}
	left := m.run("podman", "--url", appsEngine, "ps", "-a", "--format", "{{.Names}}")
	if strings.Contains(left, "storage") || strings.Contains(left, *app) {
		t.Errorf("left: %s", left)
	}
	slices.Sort(w.fails)
	t.Logf("refused uploads: %q", slices.Compact(w.fails))
}
