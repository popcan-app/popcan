// Package gitssh lets the owner clone and push the workspace with a normal git client over SSH, and nothing else.
package gitssh

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/sideband"

	"github.com/popcan-app/popcan/internal/gitssh/gitpack"
)

const (
	// RepoPath is the only repository there is.
	RepoPath = "/workspace.git"
	// Branch is the only branch that is served and taken.
	Branch = plumbing.ReferenceName("refs/heads/main")

	maxRequest  = 256 << 10
	maxHaves    = 4096
	maxCommands = 32
	maxLines    = 60
	maxLine     = 400
	// maxDrain is how much of a refused push is still read, so that the client gets to the answer.
	maxDrain = 64 << 20
)

// Repository is the branch that is served.
type Repository interface {
	// Head brings the branch up to date and answers its newest commit.
	Head(ctx context.Context) (plumbing.Hash, error)
	Has(h plumbing.Hash) bool
	Object(h plumbing.Hash) (gitpack.Object, error)
	// Send writes a pack with all of head that a client with haves does not have.
	Send(ctx context.Context, w io.Writer, head plumbing.Hash, haves []plumbing.Hash) error
	// Take lands a push of new on top of old. An error with a Refusal is told to the client.
	Take(ctx context.Context, by string, old, new plumbing.Hash, p *gitpack.Pack, say func(line string)) error
}

// Refusal is an error the owner reads in the output of git push.
type Refusal interface {
	error
	// Refusal is a short reason for the ref and the lines that explain it.
	Refusal() (status string, lines []string)
}

var errProtocol = errors.New("gitssh: the request is not understood")

var commandLine = regexp.MustCompile(`^git[- ](upload-pack|receive-pack) (?:'([^'\\!]{1,64})'|([A-Za-z0-9/._-]{1,64}))$`)

// parseCommand reads the command git sends over SSH. Nothing is run: it only names one of two services.
func parseCommand(s string) (push bool, err error) {
	m := commandLine.FindStringSubmatch(s)
	if m == nil {
		return false, errors.New("only git clone, fetch and push are possible here")
	}
	if "/"+strings.TrimPrefix(m[2]+m[3], "/") != RepoPath {
		return false, errors.New("there is no such repository; the only one is " + RepoPath)
	}
	return m[1] == "receive-pack", nil
}

func advertise(w io.Writer, head plumbing.Hash, push bool) error {
	adv := packp.NewAdvRefs()
	caps := []struct {
		c capability.Capability
		v []string
	}{{capability.Agent, []string{"popcan"}}, {capability.Sideband64k, nil}}
	if push {
		caps = append(caps, struct {
			c capability.Capability
			v []string
		}{capability.ReportStatus, nil}, struct {
			c capability.Capability
			v []string
		}{capability.OFSDelta, nil})
	} else {
		adv.Head = &head
		caps = append(caps, struct {
			c capability.Capability
			v []string
		}{capability.SymRef, []string{"HEAD:" + string(Branch)}})
	}
	for _, c := range caps {
		if err := adv.Capabilities.Set(c.c, c.v...); err != nil {
			return err
		}
	}
	adv.References[string(Branch)] = head
	return adv.Encode(w)
}

func parseID(s string) (plumbing.Hash, bool) {
	if len(s) != 40 {
		return plumbing.ZeroHash, false
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return plumbing.ZeroHash, false
	}
	return plumbing.Hash(b), true
}

type lines struct {
	s    *pktline.Scanner
	left int
}

// next is one line without its end; flush is an empty one.
func (l *lines) next() (line string, flush bool, err error) {
	if l.left--; l.left < 0 {
		return "", false, errProtocol
	}
	if !l.s.Scan() {
		if err := l.s.Err(); err != nil {
			return "", false, err
		}
		return "", false, io.EOF
	}
	b := l.s.Bytes()
	return strings.TrimSuffix(string(b), "\n"), len(b) == 0, nil
}

type fetch struct {
	wants    []plumbing.Hash
	sideband bool
}

// readWants reads what a clone or fetch asks for. A client that has everything sends only a flush.
func readWants(l *lines) (fetch, error) {
	var f fetch
	for {
		line, flush, err := l.next()
		if err != nil || flush {
			if errors.Is(err, io.EOF) && len(f.wants) == 0 {
				err = nil
			}
			return f, err
		}
		rest, ok := strings.CutPrefix(line, "want ")
		if !ok {
			return f, errProtocol
		}
		id, caps, _ := strings.Cut(rest, " ")
		h, ok := parseID(id)
		if !ok {
			return f, errProtocol
		}
		if len(f.wants) == 0 {
			for c := range strings.FieldsSeq(caps) {
				f.sideband = f.sideband || c == string(capability.Sideband64k)
			}
		}
		f.wants = append(f.wants, h)
	}
}

// readHaves finds what the client and the server both have, as git does without multi_ack: the first common commit is
// acknowledged, each flush before it gets a NAK, and done ends it.
func readHaves(l *lines, w io.Writer, has func(plumbing.Hash) bool) ([]plumbing.Hash, error) {
	e := pktline.NewEncoder(w)
	var common []plumbing.Hash
	for {
		line, flush, err := l.next()
		if err != nil {
			return nil, err
		}
		if flush {
			if len(common) == 0 {
				if err := e.EncodeString("NAK\n"); err != nil {
					return nil, err
				}
			}
			continue
		}
		if line == "done" {
			if len(common) == 0 {
				return nil, e.EncodeString("NAK\n")
			}
			return common, nil
		}
		id, ok := strings.CutPrefix(line, "have ")
		if !ok {
			return nil, errProtocol
		}
		h, ok := parseID(id)
		if !ok {
			return nil, errProtocol
		}
		if !has(h) {
			continue
		}
		if common = append(common, h); len(common) == 1 {
			if err := e.Encodef("ACK %s\n", h); err != nil {
				return nil, err
			}
		}
	}
}

func serveFetch(ctx context.Context, rw io.ReadWriter, repo Repository) error {
	head, err := repo.Head(ctx)
	if err != nil {
		return err
	}
	if err := advertise(rw, head, false); err != nil {
		return err
	}
	l := &lines{s: pktline.NewScanner(rw), left: maxHaves}
	f, err := readWants(l)
	if err != nil || len(f.wants) == 0 {
		return err
	}
	for _, h := range f.wants {
		if h != head {
			_ = pktline.NewEncoder(rw).Encodef("ERR upload-pack: not our ref %s\n", h)
			return errProtocol
		}
	}
	haves, err := readHaves(l, rw, repo.Has)
	if err != nil {
		return err
	}
	if !f.sideband {
		return repo.Send(ctx, rw, head, haves)
	}
	out := bufio.NewWriterSize(sideband.NewMuxer(sideband.Sideband64k, rw), 32<<10)
	if err := repo.Send(ctx, out, head, haves); err != nil {
		return err
	}
	if err := out.Flush(); err != nil {
		return err
	}
	_, err = rw.Write(pktline.FlushPkt)
	return err
}

// answer is the way back to a client that pushes: lines for its eyes and the report git reads.
type answer struct {
	mu sync.Mutex
	w  io.Writer
	m  *sideband.Muxer
}

// printable keeps what a push brought from moving the cursor or the colours of the terminal that shows it.
func printable(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, strings.ReplaceAll(s, "\t", " "))
	if r := []rune(s); len(r) > maxLine {
		s = string(r[:maxLine]) + "..."
	}
	return s
}

func (a *answer) say(line string) {
	if a.m == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	_, _ = a.m.WriteChannel(sideband.ProgressMessage, []byte(printable(line)+"\n"))
}

func (a *answer) report(unpack string, refs []*packp.CommandStatus) error {
	r := packp.NewReportStatus()
	r.UnpackStatus, r.CommandStatuses = unpack, refs
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.m == nil {
		return r.Encode(a.w)
	}
	if err := r.Encode(a.m); err != nil {
		return err
	}
	_, err := a.w.Write(pktline.FlushPkt)
	return err
}

// readPush reads the commands of a push and stops where its pack begins. A client with nothing to push sends none.
func readPush(r *bufio.Reader) (*packp.ReferenceUpdateRequest, error) {
	b, err := r.Peek(len(pktline.FlushPkt))
	if errors.Is(err, io.EOF) || string(b) == string(pktline.FlushPkt) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	req := packp.NewReferenceUpdateRequest()
	in := &io.LimitedReader{R: r, N: maxRequest}
	if err := req.Decode(in); err != nil || len(req.Commands) > maxCommands {
		return nil, errProtocol
	}
	return req, nil
}

const stillChecking = 15 * time.Second

// patience tells the client now and then that the checks go on, which also keeps the connection open.
func patience(say func(string), every time.Duration) (stop func()) {
	end, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-end:
				return
			case <-t.C:
				say("Still checking...")
			}
		}
	}()
	return func() {
		close(end)
		<-ended
	}
}

const onlyMain = "only main is taken"

func servePush(ctx context.Context, rw io.ReadWriter, repo Repository, by string, limits gitpack.Limits) error {
	head, err := repo.Head(ctx)
	if err != nil {
		return err
	}
	if err := advertise(rw, head, true); err != nil {
		return err
	}
	in := bufio.NewReaderSize(rw, 32<<10)
	req, err := readPush(in)
	if err != nil || req == nil {
		return err
	}
	out := &answer{w: rw}
	if req.Capabilities.Supports(capability.Sideband64k) {
		out.m = sideband.NewMuxer(sideband.Sideband64k, rw)
	}
	cmd := req.Commands[0]
	why := ""
	for _, c := range req.Commands {
		switch {
		case c.Name != Branch:
			why = onlyMain
			out.say("Popcan takes only the branch main: merge " + string(c.Name) + " into it, or keep it on your computer.")
		case c.New.IsZero():
			why = "main cannot be deleted"
		case c.Old != head:
			why = "fetch first"
			out.say("main has changes you do not have. Run git pull, then push again.")
		}
	}
	if why == "" && len(req.Commands) > 1 {
		why = onlyMain
	}
	refuse := func(unpack, status string) error {
		refs := make([]*packp.CommandStatus, 0, len(req.Commands))
		for _, c := range req.Commands {
			refs = append(refs, &packp.CommandStatus{ReferenceName: c.Name, Status: status})
		}
		return out.report(unpack, refs)
	}
	brings := false
	for _, c := range req.Commands {
		brings = brings || !c.New.IsZero()
	}
	if why != "" {
		if brings {
			_, _ = io.CopyN(io.Discard, in, maxDrain)
		}
		return refuse("ok", why)
	}
	pack, err := gitpack.Read(in, repo.Object, limits)
	if err != nil {
		if errors.Is(err, gitpack.ErrTooBig) {
			out.say("The push is too big: at most 32 MiB at once, and no file over 512 KiB.")
		}
		_, _ = io.CopyN(io.Discard, in, maxDrain)
		return refuse("the pack was refused", "the pack was refused")
	}
	err = func() error {
		defer patience(out.say, stillChecking)()
		return repo.Take(ctx, by, cmd.Old, cmd.New, pack, out.say)
	}()
	if err == nil {
		return refuse("ok", "ok")
	}
	status, text := "Popcan could not land it; look at its log", []string(nil)
	if r, ok := errors.AsType[Refusal](err); ok {
		status, text = r.Refusal()
	}
	for i, line := range text {
		if i == maxLines {
			out.say(fmt.Sprintf("and %d more", len(text)-i))
			break
		}
		out.say(line)
	}
	if rerr := refuse("ok", printable(status)); rerr != nil {
		return rerr
	}
	if len(text) > 0 {
		return nil
	}
	return err
}
