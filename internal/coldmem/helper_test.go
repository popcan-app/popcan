package coldmem

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"testing/iotest"
)

const (
	head  = "Filename\t\t\t\tType\t\tSize\t\tUsed\t\tPriority\n"
	zram  = "/dev/zram0                              partition\t12000000\t100\t100\n"
	full  = "/dev/zram0                              partition\t12000000\t6000000\t100\n"
	disk  = "/swapfile                               file\t\t2000000\t0\t-2\n"
	calm  = "some avg10=0.00 avg60=0.00 avg300=0.00 total=0\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n"
	tight = "some avg10=12.50 avg60=0.00 avg300=0.00 total=9\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n"
)

func host(t *testing.T, files map[string]string, write func(string) error) Host {
	t.Helper()
	dir, m := t.TempDir(), fstest.MapFS{}
	for name, b := range files {
		m[name] = &fstest.MapFile{Data: []byte(b)}
	}
	if err := os.CopyFS(dir, m); err != nil {
		t.Fatal(err)
	}
	return Host{Proc: dir, Write: write}
}

func TestAStepOnlyEverMovesToZram(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		swaps, pressure string
		err             error
		end             string
		fits, asked     bool
	}{
		"a step":                         {head + zram, calm, nil, "", true, true},
		"nothing cold is left":           {head + zram, calm, syscall.EAGAIN, Nothing, true, true},
		"an older kernel":                {head + zram, calm, syscall.EINVAL, Unsupported, true, true},
		"no such file":                   {head + zram, calm, syscall.ENOENT, Unsupported, true, true},
		"the phone has gone":             {head + zram, calm, syscall.ENODEV, Failed, true, true},
		"cut short":                      {head + zram, calm, syscall.EINTR, Stopped, true, true},
		"no swap":                        {head, calm, nil, Unsupported, false, false},
		"a disk":                         {head + disk, calm, nil, Unsupported, false, false},
		"a disk behind zram":             {head + zram + disk, calm, nil, Unsupported, false, false},
		"numbers nobody can read":        {head + "/dev/zram0 partition x y 100\n", calm, nil, Unsupported, false, false},
		"zram is half full":              {head + full, calm, nil, Nothing, true, false},
		"the machine is short of memory": {head + zram, tight, nil, Pressure, true, false},
		"no word about pressure":         {head + zram, "", nil, Unsupported, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var asked []string
			h := host(t, map[string]string{"swaps": c.swaps, "pressure/memory": c.pressure}, func(what string) error {
				asked = append(asked, what)
				return c.err
			})
			if a := h.step(); a.End != c.end || (len(asked) == 1) != c.asked || h.Fits() != c.fits {
				t.Fatalf("%+v after %q, fits %v", a, asked, h.Fits())
			}
			if c.asked && asked[0] != "16777216 swappiness=max" {
				t.Fatalf("a step that may take pages of files: %q", asked)
			}
		})
	}
}

func TestAMachineWithoutTheFilesIsLeftAlone(t *testing.T) {
	t.Parallel()
	h := host(t, nil, func(string) error { t.Error("asked for memory"); return nil })
	if a := h.step(); a.End != Unsupported || h.Fits() {
		t.Fatal(a)
	}
}

func TestTheHelperTakesOneStepForEachLineAndEndsWithItsInput(t *testing.T) {
	t.Parallel()
	steps := 0
	h := host(t, map[string]string{"swaps": head + zram, "pressure/memory": calm}, func(string) error {
		if steps++; steps == 4 {
			return syscall.EAGAIN
		}
		return nil
	})
	var out bytes.Buffer
	if err := Serve(t.Context(), iotest.OneByteReader(strings.NewReader("\n\n")), &out, h); err != nil || steps != 2 || out.String() != "{}\n{}\n" {
		t.Fatal(err, steps, out.String())
	}
	out.Reset()
	if err := Serve(t.Context(), strings.NewReader("\n\n\n\n\n"), &out, h); err != nil || steps != 4 || out.String() != "{}\n{\"end\":\"nothing\"}\n" {
		t.Fatal(err, steps, out.String())
	}
}

func TestAWriteThatWouldBlockIsAnAnswer(t *testing.T) {
	t.Parallel()
	if err := writeOnce(filepath.Join(t.TempDir(), "gone"), "x"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	pipe := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(pipe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeOnce(pipe, "16777216 swappiness=max"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(pipe); err != nil || string(b) != "16777216 swappiness=max" {
		t.Fatal(string(b), err)
	}
}

func TestAShareOfZramIsNeverOneOfADisk(t *testing.T) {
	t.Parallel()
	const gib = 1 << 30
	for name, c := range map[string]struct {
		swaps       string
		limit, want int64
	}{
		"half of the limit":                      {head + zram, 4 * gib, 2 * gib},
		"half of zram at most":                   {head + zram, 64 * gib, 12000000 << 10 / 2 &^ (1<<20 - 1)},
		"no limit":                               {head + zram, 0, 0},
		"no swap":                                {head, 4 * gib, 0},
		"a disk":                                 {head + disk, 4 * gib, 0},
		"a disk behind zram":                     {head + zram + disk, 4 * gib, 0},
		"a file nobody can read":                 {"", 4 * gib, 0},
		"what lies in zram already is no matter": {head + full, 4 * gib, 2 * gib},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := host(t, map[string]string{"swaps": c.swaps}, nil).Share(c.limit); got != c.want {
				t.Fatal(got, c.want)
			}
		})
	}
	if got := (Host{Proc: t.TempDir()}).Share(gib); got != 0 {
		t.Fatal(got)
	}
}
