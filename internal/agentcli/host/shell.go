package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/mcp"
	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	// ShellTool is the MCP tool with the shell of a run.
	ShellTool = "workspace_shell"

	shellHome = "/home/bun"
	// shellUser runs the commands. watchUser runs what ends the container, so that no command can end the watch.
	shellUser = "1000:1000"
	watchUser = "65534:65534"

	defaultCommandTime = 2 * time.Minute
	maxCommandTime     = 10 * time.Minute
	shellStartTime     = 5 * time.Minute
	maxCommand         = 32 << 10
	outputHead         = 16 << 10
	outputTail         = 32 << 10
	// maxFlood is how much a command may print before it is stopped.
	maxFlood = 64 << 20

	// shellDisk is how much of the host's disk may go while a shell is up, whoever takes it, diskFloor how much always
	// stays free, and shellNodes how many files may be made.
	shellDisk  = 2 << 30
	diskFloor  = 2 << 30
	shellNodes = 400_000
)

// Shell is what a run needs for ShellTool.
type Shell struct {
	// Files are the draft, apart from those of Turn: each container has its own copy.
	Files Files
	// Allow is asked before every command.
	Allow func(ctx context.Context) error
}

// watch ends the container, and with it every process and both volumes' growth, when the disk under it runs full or the
// longest run is over. It asks the file system itself, so a deleted file that is still open counts. ext4 and xfs
// know at once what was taken. Others, such as btrfs, say it late: there what the container wrote since the last sync
// counts as taken, and a helper syncs when that grows. The watch starts no process later on and hold runs commands at the lowest priority, so they cannot keep it from
// its turn.
const watch = `import ctypes, os, struct, sys, time
floor, disk, nodes, left = map(int, sys.argv[1:])
here = os.open("` + agentcli.WorkspaceDir + `", os.O_RDONLY)
syncfs = ctypes.CDLL(None).syncfs
def room():
    s = os.fstatvfs(here)
    return s.f_bavail * s.f_frsize, s.f_ffree
def prompt():
    with open("/proc/self/mountinfo") as f:
        for line in f:
            mount, _, rest = line.partition(" - ")
            if mount.split()[4] == "` + agentcli.WorkspaceDir + `":
                return rest.split()[0] in ("ext2", "ext3", "ext4", "xfs")
    return False
exact = prompt()
def written():
    if exact:
        return 0
    disks, waiting = [0], 0
    try:
        with open("/sys/fs/cgroup/io.stat") as f:
            disks += [int(x[7:]) for x in f.read().split() if x.startswith("wbytes=")]
        with open("/sys/fs/cgroup/memory.stat") as f:
            for line in f:
                if line.startswith(("file_dirty ", "file_writeback ")):
                    waiting += int(line.split()[1])
    except OSError:
        pass
    return max(disks) + waiting
free0, nodes0 = room()
base, mark, asked = free0, written(), False
ask, asks = os.pipe()
answers, answer = os.pipe()
if os.fork() == 0:
    while os.read(ask, 1):
        for _ in range(4):
            at = written()
            if syncfs(here) != 0:
                os._exit(1)
            if written() - at < 32 << 20:
                break
        os.write(answer, struct.pack("qq", at, room()[0]))
    os._exit(0)
os.set_blocking(answers, False)
end = time.monotonic() + left
while time.monotonic() < end:
    try:
        mark, base = struct.unpack("qq", os.read(answers, 16))
        asked = False
    except BlockingIOError:
        pass
    late = max(0, written() - mark)
    free, inodes = room()
    free = min(free, base - late)
    if free < floor or free0 - free > disk or nodes0 - inodes > nodes:
        os._exit(3)
    if late > 256 << 20 and not asked:
        os.write(asks, b"x")
        asked = True
    time.sleep(0.02)
os._exit(4)`

// hold is in the image: it keeps what it starts from taking disk space without writing it (agents DECISIONS 18). Whatever
// runs as shellUser starts with it, or a process a command left could use one that is not held.
const hold = "/usr/local/bin/hold"

const (
	runCommand = `cd -- "$1" || exit 1
exec bash -c "$2" </dev/null 2>&1`
	// gather ends every process of the agent first: nothing changes a file while it is copied, or later. Not every host
	// lets a container's process signal the others, so it looks who is left. One that forks all the time is gone from
	// /proc before it is read, but the kernel's count has it. Without a count, a host that refuses to end a child of its
	// own fails. A byte before the files says it: "1" when the shell must not run anything again.
	gather = `left() {
	known=0
	for s in /proc/[0-9]*/status; do
		state= uid= threads=0
		while read -r key value _; do
			case $key in State:) state=$value ;; Uid:) uid=$value ;; Threads:) threads=$value ;; esac
		done 2>/dev/null <"$s"
		if [ "$uid" != "$EUID" ] || [ "$s" = "/proc/$$/status" ]; then
			known=$((known + threads))
			continue
		fi
		case $state in X) ;; Z) [ "$threads" -gt 1 ] && return 0 ;; *) return 0 ;; esac
	done 2>/dev/null
	if read -r now 2>/dev/null </sys/fs/cgroup/pids.current; then
		[ "$now" -ne "$known" ]
		return
	fi
	sleep 9 >/dev/null 2>&1 &
	disown
	! kill -9 $! 2>/dev/null
}
kill -9 -1 2>/dev/null
end=$((SECONDS + 5)) stay=0
while left; do
	[ $SECONDS -lt $end ] || { stay=1; break; }
	sleep 0.05
	kill -9 -1 2>/dev/null
done
cd / || exit 1
printf $stay
find workspace -name node_modules -prune -o -user 1000 \( -type d ! -perm -700 -o -type f ! -perm -400 \) -exec chmod u+rwX {} + 2>/dev/null
exec tar --hard-dereference --exclude=node_modules -cf - workspace 2>/dev/null`
	// installed changes when a package is added, changed or removed.
	installed = `cd ` + agentcli.WorkspaceDir + ` || exit 1
find . -name node_modules -prune -type d -print0 2>/dev/null | xargs -0 -r -I{} find {} -maxdepth 2 -print0 2>/dev/null | xargs -0 -r stat -c '%n %Z' | sort | sha256sum`
	packageFiles = `cd ` + agentcli.WorkspaceDir + ` || exit 1
find . -name node_modules -prune -type d -print0 2>/dev/null | tar --null -T - --hard-dereference -cf - 2>/dev/null`
	// nothingInstalled is what installed prints without a node_modules.
	nothingInstalled = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855  -\n"
	// dropPackages fails when the folder is not root's alone: the agent could have written there.
	dropPackages = `[ -n "$(find ` + agentcli.PackagesDir + ` -maxdepth 0 -user 0 -group 0 -perm 755)" ] && find ` + agentcli.PackagesDir + ` -mindepth 1 -delete`
)

var (
	errShellFiles = errors.New("external agent: the shell's files could not be read")
	errFlood      = errors.New("external agent: a command printed too much")
)

type shellBox struct {
	rt   agentcli.Runtime
	name string
	// left says that a process of the agent outlived the last swap.
	left bool
}

func (b *shellBox) exec(ctx context.Context, out io.Writer, argv ...string) (int, error) {
	return b.rt.Output(ctx, b.name, agentcli.Exec{User: shellUser, Argv: append([]string{hold}, argv...)}, out)
}

func (b *shellBox) script(ctx context.Context, script string, out io.Writer) (int, error) {
	return b.exec(ctx, out, "bash", "-c", script)
}

func (b *shellBox) swap(ctx context.Context, change func(got workspace.Listing) ([]byte, error)) error {
	r, w := io.Pipe()
	var got workspace.Listing
	var bad error
	var left [1]byte
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, bad = io.ReadFull(r, left[:]); bad == nil {
			got, bad = workspace.Unpack(r, path.Base(agentcli.WorkspaceDir))
		}
		_ = r.CloseWithError(workspace.ErrArchive)
	}()
	out := &noted{w: w}
	code, err := b.script(ctx, gather, out)
	_ = w.CloseWithError(err)
	<-done
	b.left = left[0] == '1'
	switch {
	case out.failed:
		return bad
	case err != nil || code != 0:
		return errShellFiles
	case bad != nil:
		return bad
	}
	back, err := change(got)
	if err != nil || len(back) == 0 {
		return err
	}
	return b.rt.Fill(ctx, b.name, agentcli.WorkspaceDir, bytes.NewReader(back))
}

// noted tells an archive that was refused from one the shell did not finish.
type noted struct {
	w      io.Writer
	failed bool
}

func (n *noted) Write(p []byte) (int, error) {
	k, err := n.w.Write(p)
	n.failed = n.failed || err != nil
	return k, err
}

func (b *shellBox) remove(ctx context.Context, argv []string) (int, error) {
	_, err := b.exec(ctx, io.Discard, argv...)
	return 0, err
}

// shell is the container where a run's commands run, and the draft's way in and out of it. It has no sign-in, and it
// shares no volume with the CLI, which has one: only the bytes of plain files go from one to the other, through Popcan,
// so no link made here is ever there for the CLI to follow (DECISIONS 225).
type shell struct {
	h     *Host
	agent string
	box   shellBox
	cli   *desk
	// reads is the CLI's container, which gets a copy of the packages when it has files.
	reads string
	o     Shell

	ctx  context.Context
	stop context.CancelFunc
	lane chan struct{}
	once sync.Once

	d *desk
	// shut closes the container's way out.
	shut func()
	// owed says that the draft has not taken what the last command changed.
	owed     bool
	packages string
}

func (h *Host) shell(ctx context.Context, agent, run string, cli *desk, o Shell) *shell {
	ctx, stop := context.WithCancel(ctx)
	return &shell{h: h, agent: agent, box: shellBox{rt: h.o.Runtime, name: run + "-shell"}, cli: cli, reads: run, o: o, ctx: ctx, stop: stop, lane: make(chan struct{}, 1), packages: nothingInstalled}
}

// close ends a command that is running and removes the container with its volumes.
func (s *shell) close() {
	s.once.Do(func() {
		s.stop()
		s.lane <- struct{}{}
		if s.d != nil && s.owed {
			_, _ = s.step()
		}
		s.drop()
	})
}

func (s *shell) drop() {
	if s.d == nil {
		return
	}
	s.d = nil
	s.shut()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), syncTimeout)
	defer cancel()
	if err := s.box.rt.Remove(ctx, s.box.name); err != nil {
		s.h.o.Log.Warn("external agent: a shell was not removed", "agent", s.agent, "err", err)
	}
}

func (s *shell) start(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, shellStartTime)
	defer cancel()
	registry := npmget.DefaultRegistry
	if s.h.o.Packages != nil {
		if v := s.h.o.Packages(ctx); v != "" {
			registry = v
		}
	}
	name, err := npmget.RegistryHost(registry)
	if err != nil {
		return err
	}
	files, err := s.o.Files.Open(ctx)
	if err != nil {
		return err
	}
	d := &desk{ctx: context.WithoutCancel(s.ctx), files: s.o.Files, box: &s.box, log: s.h.o.Log, given: map[string]bool{}, told: map[string]bool{}}
	d.uid, d.gid = ownerOf(shellUser)
	for _, f := range files {
		d.given[f.Path] = true
	}
	tar, err := workspace.Pack(files, workspace.Folders, d.uid, d.gid)
	if err != nil {
		return err
	}
	proxy, shut := s.h.o.Gateway.ShellURL(name)
	num := func(n int64) string { return strconv.FormatInt(n, 10) }
	s.d, s.shut, s.owed = d, shut, false
	if err := s.box.rt.Keep(ctx, agentcli.Container{
		Agent: s.agent, Role: agentcli.RoleShell, Name: s.box.name, Image: s.h.o.ShellImage, User: watchUser,
		Cmd: []string{"python3", "-IS", "-c", watch, num(diskFloor), num(shellDisk), num(shellNodes), num(int64((runTimeout + shellStartTime).Seconds()))},
		Env: map[string]string{
			"HOME": shellHome, "HTTPS_PROXY": proxy, "https_proxy": proxy, "BUN_CONFIG_REGISTRY": registry, "NO_COLOR": "1", "TERM": "dumb",
		},
		Dir: "/", Workspace: tar, Empty: []string{shellHome}, Owner: shellUser,
	}); err != nil {
		s.drop()
		return err
	}
	return nil
}

type shellArgs struct {
	Command string `json:"command"`
	Cwd     string `json:"cwd"`
	Timeout int    `json:"timeout"`
}

func (s *shell) tool() toolbox.Tool {
	where := "The same draft as your files in " + agentcli.WorkspaceDir + ": what you wrote is there, and what a command changes is in your files when it answers."
	if s.cli == nil {
		where = "Your draft of the workspace is in " + agentcli.WorkspaceDir + " there: what a command changes in it is in the draft when it answers."
	}
	schema, _ := json.Marshal(map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"command"},
		"properties": map[string]any{
			"command": map[string]any{"type": "string", "maxLength": maxCommand, "description": "What bash runs"},
			"cwd":     map[string]any{"type": "string", "maxLength": 512, "description": "Folder to run it in, " + agentcli.WorkspaceDir + " or below it; " + agentcli.WorkspaceDir + " when left out"},
			"timeout": map[string]any{"type": "integer", "minimum": 1, "maximum": int(maxCommandTime.Seconds()), "description": "Seconds it may take, " + strconv.Itoa(int(defaultCommandTime.Seconds())) + " when left out"},
		},
	})
	return toolbox.Tool{
		Name: ShellTool, Scope: "skills.draft", Group: toolbox.GroupSkill,
		Description: "Run a command with bash in a sandbox with Bun, Python 3 (no pip), ripgrep and tsc. " + where + " It answers the exit code and the output, both streams together, cut in the middle when long. It reaches the package registry and nothing else: no internet, no phone, no secrets. Nothing keeps running after the answer. Bun is the only package manager; node_modules and lock files never enter the draft.",
		Schema:      schema,
	}
}

func parseShell(args json.RawMessage) (shellArgs, error) {
	var in shellArgs
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return in, errors.New("the arguments are not command, cwd and timeout")
	}
	if strings.TrimSpace(in.Command) == "" || len(in.Command) > maxCommand || strings.ContainsRune(in.Command, 0) {
		return in, fmt.Errorf("command must be text of at most %d KiB", maxCommand>>10)
	}
	if !path.IsAbs(in.Cwd) {
		in.Cwd = path.Join(agentcli.WorkspaceDir, in.Cwd)
	}
	in.Cwd = path.Clean(in.Cwd)
	if _, ok := inside(in.Cwd); !ok && in.Cwd != agentcli.WorkspaceDir || len(in.Cwd) > 512 || strings.ContainsRune(in.Cwd, 0) {
		return in, errors.New("cwd must be " + agentcli.WorkspaceDir + " or a folder below it")
	}
	if in.Timeout == 0 {
		in.Timeout = int(defaultCommandTime.Seconds())
	}
	if in.Timeout < 1 || in.Timeout > int(maxCommandTime.Seconds()) {
		return in, fmt.Errorf("timeout must be 1 to %d seconds", int(maxCommandTime.Seconds()))
	}
	return in, nil
}

func (s *shell) call(ctx context.Context, args json.RawMessage) (string, bool) {
	in, err := parseShell(args)
	if err != nil {
		return err.Error(), true
	}
	run, cancel := context.WithCancel(s.ctx)
	defer cancel()
	defer context.AfterFunc(ctx, cancel)()
	select {
	case s.lane <- struct{}{}:
		defer func() { <-s.lane }()
	case <-run.Done():
	}
	if run.Err() != nil {
		return "the run has ended", true
	}
	if s.o.Allow != nil {
		if err := s.o.Allow(run); err != nil {
			return err.Error(), true
		}
	}
	if s.cli != nil {
		if why := s.cli.before(run, ShellTool); why != "" {
			return why, true
		}
	}
	if s.d != nil {
		_, err := s.step()
		switch {
		case errors.Is(err, errDraft):
			return "The draft could not be read or changed, so the command did not run. The shell is as it was: try again.", true
		case err != nil && !errors.Is(err, workspace.ErrArchive):
			s.drop()
		case s.box.left:
			s.drop()
		}
	}
	if s.d == nil {
		if err := s.start(run); err != nil {
			s.h.o.Log.Warn("external agent: no shell", "agent", s.agent, "err", err)
			return "The shell could not be started, so the command did not run. Go on without it: skills_check, skills_test and workspace_test do not need it.", true
		}
	}
	return s.run(run, in)
}

// step is the desk's, tried again when only the draft failed.
func (s *shell) step() (refused []string, err error) {
	for try := range lastTries {
		if try > 0 {
			select {
			case <-s.ctx.Done():
			case <-time.After(lastPause):
			}
		}
		if refused, err = s.d.step(); !errors.Is(err, errDraft) {
			break
		}
	}
	s.owed = errors.Is(err, errDraft)
	return refused, err
}

func (s *shell) run(ctx context.Context, in shellArgs) (string, bool) {
	limit := time.Duration(in.Timeout) * time.Second
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out := &clip{}
	began := time.Now()
	code, err := s.box.exec(cctx, out, "bash", "-c", runCommand, "bash", in.Cwd, in.Command)
	took := time.Since(began)
	how := fmt.Sprintf("[exit code %d, %.1f s]", code, took.Seconds())
	switch {
	case out.flooded():
		how = fmt.Sprintf("[stopped: it printed over %d MiB]", maxFlood>>20)
	case ctx.Err() != nil:
		how = "[stopped: the run has ended]"
	case cctx.Err() != nil:
		how = fmt.Sprintf("[stopped after %d s: raise timeout, at most %d, or do less at once]", in.Timeout, int(maxCommandTime.Seconds()))
	case err != nil:
		how = "[stopped]"
	}
	text := strings.TrimLeft(out.text()+"\n"+how, "\n")
	refused, serr := s.step()
	switch {
	case errors.Is(serr, workspace.ErrArchive):
		text += "\n\nWhat it changed is not in the draft: " + strings.TrimPrefix(serr.Error(), workspace.ErrArchive.Error()+": ") + ". Delete what does not belong in " + agentcli.WorkspaceDir + "; node_modules does not count."
	case errors.Is(serr, errDraft) && !s.box.left:
		s.h.o.Log.Warn("external agent: the draft did not take a shell's files", "agent", s.agent, "err", serr)
		text += "\n\nPopcan could not bring the draft and the shell in line, so what the command changed may not be in the draft yet. The shell keeps it with its packages, and the next command brings it over."
	case serr != nil && !s.box.left:
		s.h.o.Log.Debug("external agent: a shell stopped", "agent", s.agent, "err", serr)
		lost := "What the command changed is lost and installed packages are gone; the draft is as it was before."
		if s.d.synced.After(began) {
			lost = "What the command changed is in the draft; installed packages are gone."
		}
		s.drop()
		return text + "\n\nThe shell has stopped. The command may have used up its memory, processes or disk space, or the server's disk is filling up for another reason. " + lost + " The next command gets a new shell.", true
	case len(refused) > 0:
		text += "\n\nThese files are not in the draft as they are here:\n" + strings.Join(refused, "\n")
	}
	if s.box.left {
		s.h.o.Log.Warn("external agent: a process outlived its command: this host may keep the processes of a container from ending each other", "agent", s.agent, "err", serr)
		kept := "What the command changed is in the draft"
		if serr != nil {
			kept = "What the command changed is lost"
		}
		s.drop()
		text += "\n\nA process the command left running could not be ended, so Popcan removed the shell with it. " + kept + "; installed packages are gone. The next command gets a new shell."
	}
	if s.cli != nil && ctx.Err() == nil {
		text += s.cli.after()
		if s.d != nil {
			text += s.share(ctx)
		}
	}
	return text, code != 0 || err != nil
}

// share copies what is installed to where the CLI's own tools read it.
func (s *shell) share(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	var sum bytes.Buffer
	if code, err := s.box.script(ctx, installed, &limited{w: &sum, left: 256}); err != nil || code != 0 || sum.String() == s.packages {
		return ""
	}
	failed := "\n\n" + agentcli.PackagesDir + " could not be filled: read the packages with " + ShellTool + "."
	s.packages = ""
	if code, err := s.box.rt.Output(ctx, s.reads, agentcli.Exec{User: "0:0", Argv: []string{"sh", "-c", dropPackages}}, io.Discard); err != nil || code != 0 {
		s.h.o.Log.Warn("external agent: the folder for packages could not be emptied, or is not root's alone", "agent", s.agent, "exit", code, "err", err)
		return failed
	}
	fromR, fromW := io.Pipe()
	toR, toW := io.Pipe()
	go func() {
		_, err := s.box.script(ctx, packageFiles, fromW)
		_ = fromW.CloseWithError(err)
	}()
	var n int
	var cut bool
	done := make(chan error, 1)
	go func() {
		var err error
		n, cut, err = copyPackages(fromR, toW)
		_ = fromR.CloseWithError(io.ErrClosedPipe)
		_ = toW.CloseWithError(err)
		done <- err
	}()
	err := s.box.rt.Fill(ctx, s.reads, agentcli.PackagesDir, toR)
	_ = toR.CloseWithError(io.ErrClosedPipe)
	if cerr := <-done; err != nil || cerr != nil {
		return failed
	}
	s.packages = sum.String()
	switch {
	case n == 0:
		return ""
	case cut:
		return "\n\nYour file tools can read a part of the installed packages in " + agentcli.PackagesDir + ", at the same paths as in " + agentcli.WorkspaceDir + "; the rest did not fit, read it with " + ShellTool + "."
	}
	return "\n\nYour file tools can read the installed packages in " + agentcli.PackagesDir + ", at the same paths as in " + agentcli.WorkspaceDir + "."
}

// clip keeps the beginning and the end of what a command prints.
type clip struct {
	head, tail []byte
	seen       int
}

func (c *clip) flooded() bool { return c.seen > maxFlood }

func (c *clip) Write(p []byte) (int, error) {
	n := len(p)
	if c.seen += n; c.flooded() {
		return 0, errFlood
	}
	if room := outputHead - len(c.head); room > 0 {
		k := min(room, len(p))
		c.head, p = append(c.head, p[:k]...), p[k:]
	}
	c.tail = append(c.tail, p...)
	if len(c.tail) > 2*outputTail {
		c.tail = append(c.tail[:0], c.tail[len(c.tail)-outputTail:]...)
	}
	return n, nil
}

func (c *clip) text() string {
	tail := c.tail[max(0, len(c.tail)-outputTail):]
	mid := ""
	if gone := c.seen - len(c.head) - len(tail); gone > 0 {
		mid = fmt.Sprintf("\n[%d bytes left out]\n", gone)
	}
	return textcap.Clean(string(c.head)+mid+string(tail), outputHead+outputTail+64)
}

// limited fails a script that prints more than it should.
type limited struct {
	w    io.Writer
	left int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.left -= len(p); l.left < 0 {
		return 0, errFlood
	}
	return l.w.Write(p)
}

type shellTools struct {
	mcp.RunTools
	s *shell
}

func (t shellTools) Tools() []toolbox.Tool { return append(t.RunTools.Tools(), t.s.tool()) }

func (t shellTools) Call(ctx context.Context, name string, args json.RawMessage) (toolbox.Result, bool) {
	if name != ShellTool {
		return t.RunTools.Call(ctx, name, args)
	}
	text, failed := t.s.call(ctx, args)
	return toolbox.Result{Text: text}, failed
}
