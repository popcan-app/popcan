package move

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/s3"
)

// shelf is a versitygw that a test kills, lets hang and starts again at the same address.
type shelf struct {
	t    *testing.T
	bin  string
	port string
	root string
	mu   sync.Mutex
	c    *exec.Cmd
}

func newShelf(t *testing.T) *shelf {
	t.Helper()
	bin, err := exec.LookPath("versitygw")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("versitygw is not installed")
		}
		t.Skip("versitygw is not installed")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &shelf{t: t, bin: bin, port: strconv.Itoa(l.Addr().(*net.TCPAddr).Port), root: t.TempDir()}
	_ = l.Close()
	s.start()
	t.Cleanup(s.kill)
	return s
}

func (s *shelf) client() objects.Client {
	dial := func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", "127.0.0.1:"+s.port)
	}
	return s3.New(s3.Options{Dial: dial, Address: "http://127.0.0.1:" + s.port, Region: objects.Region, Key: "root", Secret: objects.NewSecret("a-secret")})
}

func (s *shelf) start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.c = exec.CommandContext(context.WithoutCancel(s.t.Context()), s.bin, "--quiet", "--port", "127.0.0.1:"+s.port, "--region", objects.Region, "posix", s.root)
	s.c.Env = append(os.Environ(), "ROOT_ACCESS_KEY=root", "ROOT_SECRET_KEY=a-secret")
	if err := s.c.Start(); err != nil {
		s.t.Error(err)
		return
	}
	var d net.Dialer
	for range 400 {
		if c, err := d.DialContext(context.Background(), "tcp", "127.0.0.1:"+s.port); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	s.t.Error("versitygw did not start")
}

func (s *shelf) kill() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.c.Process.Kill()
	_ = s.c.Wait()
}

func (s *shelf) hang(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.c.Process.Signal(syscall.SIGSTOP)
	time.Sleep(d)
	_ = s.c.Process.Signal(syscall.SIGCONT)
}

// TestTwoRealStorages moves there and back while the app writes, and kills or stops each side and the server on the way.
func TestTwoRealStorages(t *testing.T) {
	t.Parallel()
	for _, rough := range []bool{false, true} {
		t.Run("rough "+strconv.FormatBool(rough), func(t *testing.T) {
			t.Parallel()
			sides := map[string]*shelf{home: newShelf(t), cloud: newShelf(t)}
			r := newRigOf(t, map[string]objects.Client{home: sides[home].client(), cloud: sides[cloud].client()})
			r.times.settle, r.times.hold = 3*time.Second, 5*time.Second
			r.again(false)
			large := strings.Repeat("0123456789abcdef", 12<<20/16)
			r.put("large/film", large)
			r.put("a/b c+ü%2F.txt", "hello")
			a := r.app()
			defer a.end()
			time.Sleep(time.Second)
			trouble := func() {
				if !rough {
					return
				}
				for _, id := range []string{cloud, home} {
					time.Sleep(200 * time.Millisecond)
					sides[id].kill()
					time.Sleep(200 * time.Millisecond)
					sides[id].start()
					time.Sleep(200 * time.Millisecond)
					sides[id].hang(700 * time.Millisecond)
				}
				r.again(true)
			}
			r.start(cloud)
			trouble()
			r.until(objects.MoveOpen)
			time.Sleep(500 * time.Millisecond)
			for try := 0; ; try++ {
				_, err := r.mover.Back(t.Context(), files, false)
				if err == nil {
					break
				}
				if try > 50 || errors.Is(err, objects.ErrFull) {
					r.must(err)
				}
				time.Sleep(100 * time.Millisecond)
			}
			trouble()
			m := r.until(objects.MoveOver)
			if r.side().Storage != home || m.From.Storage != cloud {
				t.Fatalf("%+v %+v", r.side(), m)
			}
			a.end()
			got := r.here()
			if got["large/film"] != large || got["a/b c+ü%2F.txt"] != "hello" {
				t.Error("a file nobody touched is another one")
			}
			delete(got, "large/film")
			delete(got, "a/b c+ü%2F.txt")
			a.same(got)
			_, err := r.mover.Clean(t.Context(), files, m.ID, true)
			r.must(err)
			r.until(objects.MoveEnded)
			if left, err := r.clients[cloud].Buckets(t.Context()); err != nil || len(left) != 0 {
				t.Fatal(left, err)
			}
			r.noLists()
		})
	}
}
