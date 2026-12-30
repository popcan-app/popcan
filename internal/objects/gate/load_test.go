//go:build load

package gate_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

const keysOfLoad = 8

func loadKey(n int) objects.Key {
	return objects.Key{ID: "PC" + strconv.Itoa(n), Secret: objects.NewSecret("secret"), Kind: objects.KeyApp, App: "a", Rights: all("files")}
}

// TestTheGateAlone is the gate as a program of its own, so that its memory can be read. TestTheGateUnderLoad starts it.
func TestTheGateAlone(t *testing.T) {
	storage := os.Getenv("OBJECTS_STORAGE")
	if storage == "" {
		t.Skip("started by TestTheGateUnderLoad")
	}
	l := newLand(t)
	l.add("sto_a", storage, allYes)
	l.Set(objects.Bucket{Name: "files", At: objects.Side{Storage: "sto_a", Bucket: "real-files", Gen: 1}})
	for n := range keysOfLoad {
		_, err := l.Give(t.Context(), loadKey(n))
		must(t, err)
	}
	fmt.Println("AT " + l.serve(t, objects.From{App: "a"}))
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func alone(t *testing.T, storage string) (at string, peak func() string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run", "^TestTheGateAlone$", "-test.timeout", "30m")
	cmd.Env = append(os.Environ(), "OBJECTS_STORAGE="+storage)
	in, err := cmd.StdinPipe()
	must(t, err)
	out, err := cmd.StdoutPipe()
	must(t, err)
	must(t, cmd.Start())
	t.Cleanup(func() { _ = in.Close(); _ = cmd.Wait() })
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		if rest, ok := strings.CutPrefix(lines.Text(), "AT "); ok {
			at = rest
			break
		}
	}
	go func() {
		for lines.Scan() {
		}
	}()
	return at, func() string {
		raw, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", cmd.Process.Pid))
		words := []string{}
		for line := range strings.Lines(string(raw)) {
			if strings.HasPrefix(line, "VmHWM") || strings.HasPrefix(line, "VmRSS") {
				words = append(words, strings.Join(strings.Fields(line), " "))
			}
		}
		_ = os.WriteFile(fmt.Sprintf("/proc/%d/clear_refs", cmd.Process.Pid), []byte("5"), 0)
		return strings.Join(words, ", ")
	}
}

type zeros struct{ left int64 }

func (z *zeros) Read(p []byte) (int, error) {
	if z.left == 0 {
		return 0, io.EOF
	}
	n := min(int64(len(p)), z.left)
	clear(p[:n])
	z.left -= n
	return int(n), nil
}

func many(t *testing.T, workers, n int, do func(i int) error) time.Duration {
	t.Helper()
	var next atomic.Int64
	var wg sync.WaitGroup
	began := time.Now()
	for range workers {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				if err := do(i); err != nil {
					t.Error(i, err)
					return
				}
			}
		})
	}
	wg.Wait()
	return time.Since(began)
}

func TestTheGateUnderLoad(t *testing.T) {
	storage, _ := versity(t, "--fsync")
	direct := s3.Open(s3.Options{Key: "root", Secret: objects.NewSecret("root-secret"), Dial: func(ctx context.Context) (net.Conn, error) { return (&net.Dialer{}).DialContext(ctx, "tcp", storage) }})
	must(t, direct.MakeBucket(t.Context(), "real-files"))
	at, memory := alone(t, storage)
	through := func(n int) *s3.Caller {
		k := loadKey(n % keysOfLoad)
		return s3.Open(s3.Options{Address: "http://" + at, Key: k.ID, Secret: k.Secret, Dial: func(ctx context.Context) (net.Conn, error) { return (&net.Dialer{}).DialContext(ctx, "tcp", at) }})
	}
	t.Log("gate at rest:", memory())
	small, big := bytes.Repeat([]byte("s"), 4096), int64(2<<30)
	for _, x := range []struct {
		name, bucket string
		c            *s3.Caller
	}{{"direct", "real-files", direct}, {"gate", "files", through(0)}, {"direct", "real-files", direct}, {"gate", "files", through(0)}} {
		put := many(t, 16, 4000, func(i int) error {
			_, err := x.c.Put(t.Context(), x.bucket, fmt.Sprintf("small/%d", i), bytes.NewReader(small), 4096, objects.Object{}, objects.Condition{})
			return err
		})
		read := func(key string) error {
			f, _, err := x.c.Get(t.Context(), x.bucket, key, objects.Range{})
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.CopyBuffer(struct{ io.Writer }{io.Discard}, f, make([]byte, 256<<10))
			return err
		}
		get := many(t, 16, 8000, func(i int) error { return read(fmt.Sprintf("small/%d", i%4000)) })
		up := many(t, 1, 1, func(int) error {
			_, err := x.c.Put(t.Context(), x.bucket, "big", &zeros{big}, big, objects.Object{}, objects.Condition{})
			return err
		})
		down := many(t, 1, 1, func(int) error { return read("big") })
		t.Logf("%-6s 4 KB PUT %.0f/s, GET %.0f/s; 2 GB PUT %.0f MB/s, GET %.0f MB/s", x.name, 4000/put.Seconds(), 8000/get.Seconds(),
			float64(big)/1e6/up.Seconds(), float64(big)/1e6/down.Seconds())
	}
	t.Log("gate after that:", memory())

	body := bytes.Repeat([]byte("0123456789abcdef"), 64<<10)
	chunks := [][]byte{}
	for range 16 {
		chunks = append(chunks, body[:64<<10])
	}
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 512}}
	for _, n := range []int{64, 256, 512} {
		took := many(t, n, n*8, func(i int) error {
			return retry(client, at, loadKey(i%keysOfLoad), call{method: "PUT", path: fmt.Sprintf("/files/signed/%d", i%512), chunked: chunks, trailer: true})
		})
		t.Logf("%d at once, 1 MB each in signed chunks: %.0f MB/s, gate %s", n, float64(n*8)/took.Seconds(), memory())
	}
	callers := []*s3.Caller{}
	for n := range keysOfLoad {
		callers = append(callers, through(n))
	}
	took := many(t, 256, 256, func(i int) error {
		_, err := callers[i%keysOfLoad].Put(t.Context(), "files", fmt.Sprintf("wide/%d", i), &zeros{32 << 20}, 32<<20, objects.Object{}, objects.Condition{})
		return err
	})
	t.Logf("256 at once, 32 MB each: %.0f MB/s, gate %s", 256*32*1.048576/took.Seconds(), memory())
	took = many(t, 256, 256, func(i int) error {
		f, _, err := callers[i%keysOfLoad].Get(t.Context(), "files", fmt.Sprintf("wide/%d", i), objects.Range{})
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(io.Discard, f)
		return err
	})
	t.Logf("256 reads at once, 32 MB each: %.0f MB/s, gate %s", 256*32*1.048576/took.Seconds(), memory())
	took = many(t, 256, 2048, func(i int) error {
		_, err := callers[i%keysOfLoad].List(t.Context(), "files", "small/", "", "", 1000)
		return err
	})
	t.Logf("256 lists of 1000 at once: %.0f/s, gate %s", 2048/took.Seconds(), memory())
}

func retry(client *http.Client, at string, k objects.Key, c call) error {
	var err error
	for range 20 {
		if err = ask(client, at, k, c); err == nil {
			return nil
		}
	}
	return err
}
