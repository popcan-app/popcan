package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/packs/check"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	packUsage = `usage: popcan pack check [--static] [--community] [--against DIR] [--json] FOLDER...
       popcan pack schema`
	maxPackFiles = 1000
	maxPackBytes = 16 << 20
	packWait     = 10 * time.Minute
)

var engineSockets = []string{"/run/podman/podman.sock", "/var/run/docker.sock"}

func engineSocket(of []string) string {
	for _, at := range of {
		if f, err := os.Stat(at); err == nil && f.Mode()&fs.ModeSocket != 0 {
			return at
		}
	}
	return of[0]
}

var errPack = errors.New("a pack has problems")

func runPack(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	switch {
	case len(args) == 1 && args[0] == "schema":
		_, err := stdout.Write(packfile.Schema())
		return err
	case len(args) == 0 || args[0] != "check":
		return errors.New(packUsage)
	}
	set := flag.NewFlagSet("pack check", flag.ContinueOnError)
	set.SetOutput(stderr)
	static := set.Bool("static", false, "run no code: no types, tests and takes")
	community := set.Bool("community", false, "the stricter rules of the repository Community")
	against := set.String("against", "", "a copy of the repository before the change, with packs/ in it")
	asJSON := set.Bool("json", false, "print the reports as JSON")
	socket := set.String("socket", engineSocket(engineSockets), "the container engine the code runs on")
	image := set.String("image", settings.AgentsImage, "the image the code runs in")
	if err := set.Parse(args[1:]); err != nil {
		return err
	}
	if set.NArg() == 0 {
		return errors.New(packUsage)
	}
	before, others, err := packsBefore(*against, *community)
	if err != nil {
		return err
	}
	var on check.Skills
	if !*static {
		link := docker.NewRunners("pack-check", func(context.Context) docker.Config { return docker.Config{Socket: *socket, Image: *image} })
		pool := runner.NewPool(link, runner.Options{Wait: packWait})
		defer pool.Close()
		sk := skills.New(nil, nil, runner.New(pool), skills.Deps{}, time.Now)
		self, _ := os.Executable()
		wd, _ := os.Getwd()
		tsc := typecheck.Find(self, wd)
		if tsc == "" {
			fmt.Fprintln(stderr, "types are not checked: there is no TypeScript compiler beside the binary")
		}
		sk.SetTypeScript(tsc)
		on = sk
	}
	reports, bad := []check.Report{}, false
	for _, dir := range set.Args() {
		id := filepath.Base(filepath.Clean(dir))
		files, err := packFiles(dir)
		if err != nil {
			return err
		}
		p, problems := packfile.Read(id, files, *community)
		beside := others
		for _, other := range set.Args() {
			if other != dir {
				beside = append(beside, headerOf(other, *community))
			}
		}
		rep := check.Report{Pack: id, Problems: problems, Look: []string{}}
		if len(problems) == 0 {
			if rep, err = check.Pack(ctx, on, before[id], p, beside); err != nil {
				return fmt.Errorf("the check of %s did not work: %w", id, err)
			}
		}
		if !*community && p.Licence == "" {
			rep.Look = append(rep.Look, "It names no licence. The one of its repository counts; without one nobody may pass it on.")
		}
		bad = bad || len(rep.Problems) > 0
		reports = append(reports, rep)
	}
	if *asJSON {
		e := json.NewEncoder(stdout)
		e.SetIndent("", "  ")
		e.SetEscapeHTML(false)
		if err := e.Encode(reports); err != nil {
			return err
		}
	} else {
		for _, r := range reports {
			printReport(stdout, r)
		}
	}
	if bad {
		return errPack
	}
	return nil
}

func printReport(w io.Writer, r check.Report) {
	state := "good"
	if n := len(r.Problems); n > 0 {
		state = fmt.Sprintf("%d problems", n)
	}
	fmt.Fprintf(w, "%s: %s\n", visible(r.Pack), state)
	for _, p := range r.Problems {
		at := p.File
		if p.Line > 0 {
			at = fmt.Sprintf("%s:%d", p.File, p.Line)
		}
		fmt.Fprintf(w, "  %s: %s (%s)\n", visible(at), visible(p.Text), p.Code)
	}
	for _, l := range r.Look {
		fmt.Fprintf(w, "  look: %s\n", visible(l))
	}
	for _, l := range r.Can.Lines {
		fmt.Fprintf(w, "  can: %s\n", visible(strings.TrimSpace(l.Kind+" "+l.What+" "+l.To)))
	}
}

// visible keeps the words of a pack in one line and writes what a terminal would act on as its number.
func visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "\\u%04x", r)
		}
	}
	return b.String()
}

func packsBefore(root string, community bool) (map[string]*packfile.Pack, []packfile.Header, error) {
	out := map[string]*packfile.Pack{}
	if root == "" {
		return out, nil, nil
	}
	list, err := os.ReadDir(filepath.Join(root, packfile.Folder))
	if err != nil {
		return nil, nil, fmt.Errorf("--against: %w", err)
	}
	var headers []packfile.Header
	for _, d := range list {
		if !d.IsDir() {
			continue
		}
		files, err := packFiles(filepath.Join(root, packfile.Folder, d.Name()))
		if err != nil {
			return nil, nil, err
		}
		p, _ := packfile.Read(d.Name(), files, community)
		out[d.Name()] = &p
		headers = append(headers, p.Header)
	}
	return out, headers, nil
}

func headerOf(dir string, community bool) packfile.Header {
	files, err := packFiles(dir)
	if err != nil {
		return packfile.Header{}
	}
	p, _ := packfile.Read(filepath.Base(filepath.Clean(dir)), files, community)
	return p.Header
}

// packFiles reads the files of a folder a stranger wrote: no links and nothing without end.
func packFiles(dir string) (map[string][]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	out, size := map[string][]byte{}, int64(0)
	err = fs.WalkDir(root.FS(), ".", func(at string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s in %s is a link or no file; a pack has files only", at, dir)
		}
		if size += info.Size(); size > maxPackBytes || len(out) >= maxPackFiles {
			return fmt.Errorf("%s is too big for a pack", dir)
		}
		b, err := root.ReadFile(at)
		out[at] = b
		return err
	})
	return out, err
}
