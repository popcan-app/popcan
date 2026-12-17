package host

import (
	"context"
	"encoding/json"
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

const filesPrompt = `

Your draft of the workspace is in ` + agentcli.WorkspaceDir + `. Read ` + agentcli.WorkspaceDir + `/AGENTS.md first, then AGENTS.local.md and .agents/rules/ there and in the folder you work in. Read, search and edit these files with your own file tools, with absolute paths. They are the same draft skills_save and workspace_edit change: what you write is in it before the next skills_ or workspace_ tool runs, and what those change is in the files after they answer. You have no shell, and you can write only below ` + agentcli.WorkspaceDir + `: check with skills_check, test with skills_test or workspace_test, delete a file with skills_save or workspace_edit, land with skills_apply or workspace_apply. Files named AGENTS.md, tsconfig.json and .popcan/ are written by Popcan.`

// desk keeps one run's container and the draft in step.
type desk struct {
	// ctx has the run's values without its end: what was written is kept after a cancel.
	ctx      context.Context
	files    Files
	rt       agentcli.Runtime
	name     string
	uid, gid int
	log      *slog.Logger

	mu      sync.Mutex
	last    time.Time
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
func (d *desk) take(ctx context.Context, files io.Reader) ([]byte, []string, error) {
	got, err := workspace.Unpack(files, path.Base(agentcli.WorkspaceDir))
	if err != nil {
		return nil, nil, err
	}
	ch, err := d.files.Take(ctx, got, d.skip())
	if err != nil {
		return nil, nil, err
	}
	d.last = time.Now()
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
	err := d.rt.Exchange(ctx, d.name, func(files io.Reader) (put []byte, err error) {
		put, remove, err = d.take(ctx, files)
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
		if code, err := d.rt.Exec(ctx, d.name, argv); err != nil || code != 0 {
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
		if _, ok := inside(u.File); !ok {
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
	if time.Since(d.last) < syncEvery {
		return
	}
	if err := d.sync(); err != nil {
		d.log.Debug("external agent: the files could not be read", "err", err)
	}
}

// after takes the files of a container that has stopped.
func (d *desk) after(files io.Reader) {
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

func (d *desk) told() []string {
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

func (t deskTools) Call(ctx context.Context, name string, args json.RawMessage) (toolbox.Result, bool) {
	if !onDraft(name) {
		return t.RunTools.Call(ctx, name, args)
	}
	if busy := t.d.settle(ctx); len(busy) > 0 {
		return toolbox.Result{Text: "Nothing was done: these files were still being written. Call " + name + " again.\n" + strings.Join(busy, "\n")}, true
	}
	step := func() ([]string, error) {
		t.d.mu.Lock()
		defer t.d.mu.Unlock()
		err := t.d.sync()
		if err != nil {
			t.d.log.Debug("external agent: the files could not be read", "err", err)
			return nil, err
		}
		return t.d.told(), nil
	}
	refused, err := step()
	if err != nil {
		return toolbox.Result{Text: "Your files in " + agentcli.WorkspaceDir + " could not be read, so nothing was done. Try again."}, true
	}
	if len(refused) > 0 {
		return toolbox.Result{Text: "Nothing was done: these files of yours cannot be in the draft, and " + agentcli.WorkspaceDir + " has the draft's version of them again. Write them in another way, then call " + name + " again.\n" + strings.Join(refused, "\n")}, true
	}
	res, failed := t.RunTools.Call(ctx, name, args)
	switch refused, err = step(); {
	case err != nil:
		res.Text += "\n\nThe files in " + agentcli.WorkspaceDir + " may be older than the draft: read with workspace_read until the next call works."
	case len(refused) > 0:
		res.Text += "\n\nThese files of yours were not kept, and " + agentcli.WorkspaceDir + " has the draft's version of them again:\n" + strings.Join(refused, "\n")
	}
	return res, failed
}
