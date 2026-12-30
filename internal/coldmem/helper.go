package coldmem

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/popcan-app/popcan/internal/capacity"
)

const (
	// Reclaim is where the helper finds the one file of the phone's cgroup that it gets.
	Reclaim = "/cold/memory.reclaim"

	StepBytes = 16 << 20
	maxFile   = 16 << 10
	// pressed is the share of time, in percent, that something on the machine waited for memory lately.
	pressed = 10
)

// The words a pass ends with. Everything but Whole and Nothing leaves work for later.
const (
	Whole       = "whole"
	Nothing     = "nothing"
	Stopped     = "stopped"
	Pressure    = "pressure"
	Unsupported = "unsupported"
	Failed      = "failed"
)

// Answer is what the helper says after each line it is given: one step was taken, or why there is no other.
type Answer struct {
	End string `json:"end,omitempty"`
}

// Host is what a step looks at, as files, and what it does.
type Host struct {
	Proc  string
	Write func(what string) error
}

func ThisHost() Host {
	return Host{Proc: "/proc", Write: func(what string) error { return writeOnce(Reclaim, what) }}
}

// writeOnce goes around os.File, which takes EAGAIN from this file for a promise that it can be written later and waits for ever.
func writeOnce(path, what string) error {
	fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(fd) }()
	_, err = syscall.Write(fd, []byte(what))
	return err
}

// Serve takes one step for each line it reads and ends with its input, so a pass never outlives whoever asked for it.
func Serve(ctx context.Context, in io.Reader, out io.Writer, h Host) error {
	lines, said := bufio.NewScanner(in), json.NewEncoder(out)
	for ctx.Err() == nil && lines.Scan() {
		a := h.step()
		if err := said.Encode(a); err != nil {
			return err
		}
		if a.End != "" {
			return nil
		}
	}
	return lines.Err()
}

func (h Host) step() Answer {
	swaps, err := h.read("swaps")
	if err != nil || !onlyZram(swaps) {
		return Answer{End: Unsupported}
	}
	if !roomy(swaps) {
		return Answer{End: Nothing}
	}
	b, err := h.read("pressure/memory")
	if err != nil {
		return Answer{End: Unsupported}
	}
	if some, ok := capacity.ParsePSI(b); !ok {
		return Answer{End: Unsupported}
	} else if some > pressed {
		return Answer{End: Pressure}
	}
	// swappiness=max takes no page of a file. A kernel before 6.16 does not know the word and refuses the whole line.
	err = h.Write(strconv.Itoa(StepBytes) + " swappiness=max")
	switch {
	case err == nil:
		return Answer{}
	case errors.Is(err, syscall.EAGAIN):
		return Answer{End: Nothing}
	case errors.Is(err, syscall.EINTR):
		return Answer{End: Stopped}
	case errors.Is(err, syscall.EINVAL), errors.Is(err, syscall.ENOENT), errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EROFS), errors.Is(err, syscall.EPERM):
		return Answer{End: Unsupported}
	}
	return Answer{End: Failed}
}

// Fits says whether a pass could do anything on this machine, before a container is made for it.
func (h Host) Fits() bool {
	swaps, err := h.read("swaps")
	if err != nil || !onlyZram(swaps) {
		return false
	}
	b, err := h.read("pressure/memory")
	_, ok := capacity.ParsePSI(b)
	return err == nil && ok
}

// Share is how much zram a phone with this limit of memory may fill, in bytes. What lies there is outside the limit, so
// it is half of it at most, and never the half of zram the machine keeps for itself.
func (h Host) Share(limit int64) int64 {
	b, err := h.read("swaps")
	if err != nil || !onlyZram(b) || limit <= 0 {
		return 0
	}
	var size int64
	for _, s := range readSwaps(b) {
		size += s.size << 10
	}
	return min(limit, size) / 2 &^ (1<<20 - 1)
}

func (h Host) read(name string) ([]byte, error) {
	f, err := os.Open(filepath.Join(h.Proc, name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxFile))
}

type swap struct {
	zram       bool
	size, used int64
}

func readSwaps(b []byte) []swap {
	var out []swap
	first := true
	for line := range strings.Lines(string(b)) {
		if first {
			first = false
			continue
		}
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		size, err := strconv.ParseInt(f[2], 10, 64)
		used, err2 := strconv.ParseInt(f[3], 10, 64)
		out = append(out, swap{zram: err == nil && err2 == nil && strings.HasPrefix(f[0], "/dev/zram"), size: size, used: used})
	}
	return out
}

// onlyZram is false with any swap on a disk, since nobody can say which of the two a page would go to.
func onlyZram(b []byte) bool {
	all := readSwaps(b)
	for _, s := range all {
		if !s.zram {
			return false
		}
	}
	return len(all) > 0
}

// roomy keeps half of zram for the time the machine itself runs short: full, it would leave the kernel only pages of files.
func roomy(b []byte) bool {
	var size, used int64
	for _, s := range readSwaps(b) {
		size, used = size+s.size, used+s.used
	}
	return used < size/2
}
