package carry

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	program = "rsync"
	// quiet ends an rsync that heard nothing, also when the line is dead and nobody says so.
	quiet = "--timeout=3600"

	exitPartial  = 23
	exitVanished = 24
	keptWords    = 64 << 10

	// exact compares times to the nanosecond. Without it a change within one second that keeps the size is missed.
	exact = "--modify-window=-1"

	otherOptions = "carry: rsync wants other options on the other side"
)

// What is not carried of the attributes: rules of the machine's own SELinux, and those the kernel makes of ACLs, which
// rsync carries by itself.
var attributes = []string{"--filter=-x security.selinux", "--filter=-x system.*"}

// takes are the options of the side that takes. They are fixed here and never come from the other side.
func takes(k kind, dir string) []string {
	flags, extra := "", []string(nil)
	switch k {
	case part:
		flags = "-lHogtpAXRSe.LfxCIvu"
	case fresh, over:
		flags, extra = "-lHogtpAXIRSe.LfxCIvu", []string{"--force"}
	case whole:
		flags, extra = "-lHogtpAXrSe.iLfxCIvu", []string{"--delete-before"}
	default:
		return nil
	}
	args := append([]string{"--server", flags, "--specials", "-@-1", quiet, "--compress-choice=lz4"}, extra...)
	args = append(args, "--numeric-ids", "--inplace")
	return append(append(args, attributes...), ".", dir+"/")
}

// gives are the options of the side that gives. rsync calls join for the other side.
func gives(k kind, dir, join string) []string {
	args := []string{"-aHAXS", "--no-devices", "--numeric-ids", "--inplace", "--compress", "--compress-choice=lz4", exact, quiet, "-e", join + " " + string(k)}
	args = append(args, attributes...)
	switch k {
	case part:
		args = append(args, "--no-r", "--from0", "--files-from=-")
	case fresh, over:
		args = append(args, "--no-r", "--from0", "--files-from=-", "--ignore-times", "--force")
	case whole:
		args = append(args, "--delete-before")
	default:
		return nil
	}
	return append(args, dir+"/", "carry:"+dir+"/")
}

// asExpected says that the giving rsync wants the options the taking side uses. The letters after "e." are what a
// version can do.
func asExpected(k kind, asked []string) bool {
	want := slices.DeleteFunc(takes(k, ""), func(s string) bool { return slices.Contains(attributes, s) })
	if len(want) == 0 || len(asked) != len(want) {
		return false
	}
	plain := func(in []string) []string {
		out := slices.Clone(in)
		for i, s := range out {
			if strings.HasPrefix(s, "-") && !strings.HasPrefix(s, "--") {
				s, _, _ = strings.Cut(s, "e.")
				letters := strings.Split(s, "")
				slices.Sort(letters)
				out[i] = strings.Join(letters, "")
			}
		}
		slices.Sort(out)
		return out
	}
	want[len(want)-1] = asked[len(asked)-1]
	return slices.Equal(plain(want), plain(asked))
}

// Join is what rsync starts instead of a remote shell: it hands its bytes to the connection the round has as file 3.
// args are the kind, a name and the command for the other side.
func Join(args []string, in io.Reader, out io.WriteCloser) error {
	if len(args) < 4 || args[2] != program || !asExpected(kind(args[0]), args[3:]) {
		return errors.New(otherOptions)
	}
	f := os.NewFile(3, "line")
	if f == nil {
		return ErrFailed
	}
	c, err := net.FileConn(f)
	_ = f.Close()
	if err != nil {
		return err
	}
	defer c.Close()
	go func() {
		_, _ = io.Copy(c, in)
		halfClose(c)
	}()
	_, err = io.Copy(out, c)
	return errors.Join(err, out.Close())
}

type words struct {
	mu sync.Mutex
	b  []byte
}

func (w *words) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.b = append(w.b, p...)
	if over := len(w.b) - keptWords; over > 0 {
		w.b = w.b[over:]
	}
	return len(p), nil
}

// start runs rsync until it ends or ctx does, with all it started.
func start(ctx context.Context, args []string, in io.Reader, out io.Writer, files ...*os.File) (int, []byte, error) {
	cmd := exec.CommandContext(ctx, program, args...) //nolint:gosec // the options are fixed in this package
	cmd.Stdin, cmd.Stdout, cmd.ExtraFiles = in, out, files
	said := &words{}
	cmd.Stderr = said
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GOMAXPROCS=1"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	if cmd.Process != nil {
		reap(cmd.Process.Pid)
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode(), said.b, nil
	}
	return 0, said.b, err
}

// reap ends what is left of an rsync, so that it writes no more. In a container this process is the first one and gets
// the children of those that were killed.
func reap(group int) {
	_ = syscall.Kill(-group, syscall.SIGKILL)
	for {
		if _, err := syscall.Wait4(-group, nil, 0, nil); err != nil && !errors.Is(err, syscall.EINTR) {
			return
		}
	}
}

// meaning turns the end of rsync into one of the faults. While a folder is in use files come and go, and the last
// round looks at all of them again.
func meaning(k kind, code int, said []byte) error {
	switch {
	case code == 0:
		return nil
	case bytes.Contains(said, []byte("No space left on device")), bytes.Contains(said, []byte("Disk quota exceeded")):
		return ErrRoom
	case bytes.Contains(said, []byte(otherOptions)):
		return ErrFailed
	case bytes.Contains(said, []byte("Input/output error")), bytes.Contains(said, []byte("Read-only file system")):
		return ErrBroken
	case code == exitPartial, code == exitVanished:
		if k == part || k == over {
			return nil
		}
		return ErrPartial
	case code == 10, code == 11, code == 12, code == 20, code == 30, code == 35, code == 255, code < 0:
		return errCut
	}
	return ErrFailed
}
