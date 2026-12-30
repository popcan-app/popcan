package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

// Files are the agent's checkout: the draft it works on, as files.
type Files interface {
	Open(ctx context.Context) ([]workspace.File, error)
	// Take moves the agent's edits into the draft. skip names files that are being written.
	Take(ctx context.Context, got workspace.Listing, skip func(p string) bool) (workspace.Changes, error)
	// Pushed says that the changes of the last Take are in the container.
	Pushed()
}

const (
	syncEvery   = 10 * time.Second
	syncTimeout = time.Minute
	removeBatch = 200
	lastTries   = 3
	lastPause   = time.Second
	// settleTime is how long a tool waits for the writes the CLI began before it. Their end comes another way.
	settleTime = 2 * time.Second
	settleStep = 10 * time.Millisecond
)

// errDraft says that the container's files were read and the draft did not take them.
var errDraft = errors.New("external agent: the draft failed")

// box is the container a desk keeps in step.
type box interface {
	// swap reads the container's files, hands them over and writes what comes back, with nothing running there meanwhile.
	swap(ctx context.Context, change func(got workspace.Listing) ([]byte, error)) error
	remove(ctx context.Context, argv []string) (exit int, err error)
}

type cliBox struct {
	rt   agentcli.Runtime
	name string
}

func (b cliBox) swap(ctx context.Context, change func(got workspace.Listing) ([]byte, error)) error {
	return b.rt.Exchange(ctx, b.name, func(files io.Reader) ([]byte, error) {
		got, err := workspace.Unpack(files, path.Base(agentcli.WorkspaceDir))
		if err != nil {
			return nil, err
		}
		return change(got)
	})
}

func (b cliBox) remove(ctx context.Context, argv []string) (int, error) {
	return b.rt.Exec(ctx, b.name, argv)
}

// desk keeps one run's container and the draft in step.
type desk struct {
	// ctx has the run's values without its end: what was written is kept after a cancel.
	ctx      context.Context
	files    Files
	box      box
	uid, gid int
	log      *slog.Logger
	// given are the files the draft put here. It is set for a shell only, where any other file the draft cannot hold is
	// left alone, and told is what the agent has heard about those.
	given map[string]bool
	told  map[string]bool

	mu      sync.Mutex
	synced  time.Time
	refused []string

	opened sync.Mutex
	open   map[string]agentcli.ToolUse
	wg     sync.WaitGroup
}

func ownerOf(user string) (uid, gid int) {
	u, g, _ := strings.Cut(user, ":")
	uid, _ = strconv.Atoi(u)
	gid, _ = strconv.Atoi(g)
	return uid, gid
}

// inside is a file's path from the root of the workspace.
func inside(file string) (string, bool) {
	return strings.CutPrefix(path.Clean(file), agentcli.WorkspaceDir+"/")
}

// skip names the files whose write has not finished. A CLI may write a file next to it first and rename it.
func (d *desk) skip() func(p string) bool {
	d.opened.Lock()
	defer d.opened.Unlock()
	var busy []string
	for _, u := range d.open {
		if p, ok := inside(u.File); ok && u.Writes {
			busy = append(busy, p)
		}
	}
	return func(p string) bool {
		return slices.ContainsFunc(busy, func(b string) bool { return p == b || strings.HasPrefix(p, b+".") })
	}
}

// settle waits for the writes that were begun, and names those that did not end. It waits for each only once: a CLI may
// never say how one ended.
func (d *desk) settle(ctx context.Context) []string {
	for end := time.Now().Add(settleTime); ; {
		d.opened.Lock()
		busy := map[string]string{}
		for id, u := range d.open {
			if p, ok := inside(u.File); ok && u.Writes {
				busy[id] = strconv.QuoteToASCII(p)
			}
		}
		late := time.Now().After(end)
		if late {
			for id := range busy {
				delete(d.open, id)
			}
		}
		d.opened.Unlock()
		if len(busy) == 0 || late {
			return slices.Compact(slices.Sorted(maps.Values(busy)))
		}
		select {
		case <-ctx.Done():
			return slices.Sorted(maps.Values(busy))
		case <-time.After(settleStep):
		}
	}
}

// take runs with mu held. It answers the tar to write back, nil when nothing has to change.
func (d *desk) take(ctx context.Context, got workspace.Listing) ([]byte, []string, error) {
	if d.given != nil {
		d.leave(got)
	}
	ch, err := d.files.Take(ctx, got, d.skip())
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errDraft, err)
	}
	d.synced = time.Now()
	if d.given != nil {
		for _, f := range ch.Put {
			d.given[f.Path] = true
		}
		ch.Remove = slices.DeleteFunc(ch.Remove, func(p string) bool { return !d.given[p] })
		for _, p := range ch.Remove {
			delete(d.given, p)
		}
		ch.Refused = slices.DeleteFunc(ch.Refused, func(r string) bool { return d.told[r] })
		for _, r := range ch.Refused {
			d.told[r] = true
		}
	}
	for _, r := range ch.Refused {
		if !slices.Contains(d.refused, r) {
			d.refused = append(d.refused, r)
		}
	}
	if len(ch.Put) == 0 {
		return nil, ch.Remove, nil
	}
	b, err := workspace.Pack(ch.Put, nil, d.uid, d.gid)
	return b, ch.Remove, err
}

// sync runs with mu held.
func (d *desk) sync() error {
	ctx, cancel := context.WithTimeout(d.ctx, syncTimeout)
	defer cancel()
	var remove []string
	err := d.box.swap(ctx, func(got workspace.Listing) (put []byte, err error) {
		put, remove, err = d.take(ctx, got)
		return put, err
	})
	if err != nil {
		return err
	}
	for part := range slices.Chunk(remove, removeBatch) {
		argv := []string{"rm", "-f", "--"}
		for _, p := range part {
			argv = append(argv, path.Join(agentcli.WorkspaceDir, p))
		}
		if code, err := d.box.remove(ctx, argv); err != nil || code != 0 {
			return ErrUnavailable
		}
	}
	d.files.Pushed()
	return nil
}

func (d *desk) event(ev agentcli.Event) error {
	switch e := ev.(type) {
	case agentcli.ToolUse:
		if e.File != "" {
			d.opened.Lock()
			d.open[e.ID] = e
			d.opened.Unlock()
		}
	case agentcli.ToolResult:
		d.opened.Lock()
		u, ok := d.open[e.ID]
		delete(d.open, e.ID)
		d.opened.Unlock()
		if !ok || e.Failed {
			return nil
		}
		if _, ok := inside(u.File); !ok && (u.Writes || !strings.HasPrefix(path.Clean(u.File), agentcli.PackagesDir+"/")) {
			return errOutside
		}
		if u.Writes {
			d.wg.Go(d.soon)
		}
	}
	return nil
}

// soon keeps what a crash of the server could lose small.
func (d *desk) soon() {
	if !d.mu.TryLock() {
		return
	}
	defer d.mu.Unlock()
	if time.Since(d.synced) < syncEvery {
		return
	}
	if err := d.sync(); err != nil {
		d.log.Debug("external agent: the files could not be read", "err", err)
	}
}

// last takes the files of a container that has stopped.
func (d *desk) last(files io.Reader) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ctx, cancel := context.WithTimeout(d.ctx, syncTimeout)
	defer cancel()
	got, err := workspace.Unpack(files, path.Base(agentcli.WorkspaceDir))
	var ch workspace.Changes
	for try := range lastTries {
		if err != nil {
			break
		}
		var failed error
		if ch, failed = d.files.Take(ctx, got, d.skip()); failed == nil {
			break
		}
		if try == lastTries-1 {
			err = failed
			break
		}
		time.Sleep(lastPause)
	}
	if err != nil {
		d.log.Warn("external agent: the files of a run are lost", "err", err)
		d.refused = append(d.refused, "The files changed last could not be read and are not in the draft.")
		return
	}
	for _, r := range ch.Refused {
		if !slices.Contains(d.refused, r) {
			d.refused = append(d.refused, r)
		}
	}
	d.opened.Lock()
	defer d.opened.Unlock()
	for _, u := range d.open {
		if p, ok := inside(u.File); ok && u.Writes {
			d.refused = append(d.refused, strconv.QuoteToASCII(p)+" was being written when the run ended")
		}
	}
}

// lockfiles are what package managers write beside a package.json. Popcan keeps its own locks.
var lockfiles = []string{"bun.lock", "bun.lockb", "package-lock.json", "pnpm-lock.yaml", "yarn.lock"}

// leave drops from got what a command made and the draft never had: files it cannot hold by their name or kind, and
// lock files.
func (d *desk) leave(got workspace.Listing) {
	maps.DeleteFunc(got.Files, func(p, _ string) bool {
		return !d.given[p] && (workspace.CheckPath(p) != nil || slices.Contains(lockfiles, path.Base(p)))
	})
	maps.DeleteFunc(got.Refused, func(p, _ string) bool { return !d.given[p] })
}

func (d *desk) refusals() []string {
	out := d.refused
	d.refused = nil
	return out
}

// deskTools are the run's tools with the files in step around those that work on the draft.
type deskTools struct {
	mcp.RunTools
	d *desk
}

func onDraft(name string) bool {
	return strings.HasPrefix(name, "skills_") || strings.HasPrefix(name, "workspace_") || name == "runs_resume"
}

// step brings the draft and the container in line and answers the files that were refused.
func (d *desk) step() ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.sync(); err != nil {
		d.log.Debug("external agent: the files could not be read", "err", err)
		return nil, err
	}
	return d.refusals(), nil
}

// before takes what the agent wrote before a call of name. A text says why the call must not run.
func (d *desk) before(ctx context.Context, name string) string {
	if busy := d.settle(ctx); len(busy) > 0 {
		return "Nothing was done: these files were still being written. Call " + name + " again.\n" + few(busy)
	}
	refused, err := d.step()
	switch {
	case err != nil:
		return "Your files in " + agentcli.WorkspaceDir + " could not be read, so nothing was done. Try again."
	case len(refused) > 0:
		return "Nothing was done: these files of yours cannot be in the draft, and " + agentcli.WorkspaceDir + " has the draft's version of them again. Write them in another way, then call " + name + " again.\n" + few(refused)
	}
	return ""
}

// Beside is the most a run with files adds to an answer of Popcan's tools.
const Beside = 1200

// few names as many as fit beside an answer.
func few(names []string) string {
	size := 0
	for i, n := range names {
		if size += len(n) + 1; size > Beside-300 {
			return strings.Join(append(slices.Clone(names[:i]), fmt.Sprintf("and %d more", len(names)-i)), "\n")
		}
	}
	return strings.Join(names, "\n")
}

// after brings what a call changed into the files, and says what went wrong.
func (d *desk) after() string {
	refused, err := d.step()
	switch {
	case err != nil:
		return "\n\nThe files in " + agentcli.WorkspaceDir + " may be older than the draft: read with workspace_read until the next call works."
	case len(refused) > 0:
		return "\n\nThese files of yours were not kept, and " + agentcli.WorkspaceDir + " has the draft's version of them again:\n" + few(refused)
	}
	return ""
}

func (t deskTools) Call(ctx context.Context, name string, args json.RawMessage) (toolbox.Result, bool) {
	if !onDraft(name) {
		return t.RunTools.Call(ctx, name, args)
	}
	if why := t.d.before(ctx, name); why != "" {
		return toolbox.Result{Text: why}, true
	}
	res, failed := t.RunTools.Call(ctx, name, args)
	res.Text += t.d.after()
	return res, failed
}
