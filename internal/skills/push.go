package skills

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/revlist"

	"github.com/popcan-app/popcan/internal/gitssh/gitpack"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	maxPushCommits = 200
	maxPushEntries = 100_000
	maxPushDepth   = 24
)

func readFull(rd io.ReadCloser, data []byte) (int, error) {
	n, err := io.ReadFull(rd, data)
	return n, errors.Join(err, rd.Close())
}

// PushRefusal is a push that did not land: a reason for the ref and the lines that explain it.
type PushRefusal struct {
	Status string
	Lines  []string
}

func (e *PushRefusal) Error() string { return "skills: push refused: " + e.Status }

func (e *PushRefusal) Refusal() (string, []string) { return e.Status, e.Lines }

func refusePush(status string, lines ...string) error {
	return &PushRefusal{Status: status, Lines: lines}
}

// Clone is the workspace as the owner's git client sees it.
type Clone struct {
	s    *Service
	busy sync.Mutex
}

func (s *Service) Clone() *Clone { return &Clone{s: s} }

// written are the files of a clone that are Popcan's. The ones that tell how a skill is now are left out: they change
// without a commit.
func (k *Clone) written(ctx context.Context) map[string]string {
	out := map[string]string{}
	for p, text := range k.s.generated(ctx, nil) {
		out[p] = text()
	}
	return out
}

func (k *Clone) sync(ctx context.Context) (cloneState, map[string]string, error) {
	written, r := k.written(ctx), k.s.repo
	r.mu.Lock()
	defer r.mu.Unlock()
	st, err := r.syncClone(written)
	return st, written, err
}

func (k *Clone) Head(ctx context.Context) (plumbing.Hash, error) {
	st, _, err := k.sync(ctx)
	return st.served, err
}

func (k *Clone) Has(h plumbing.Hash) bool {
	r := k.s.repo
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.r.CommitObject(h)
	return err == nil
}

func (k *Clone) Object(h plumbing.Hash) (gitpack.Object, error) { return k.s.repo.object(h) }

func (k *Clone) Send(ctx context.Context, w io.Writer, head plumbing.Hash, haves []plumbing.Hash) error {
	objects := &pushObjects{repo: k.s.repo, stopped: ctx.Err}
	hashes, err := revlist.Objects(objects, []plumbing.Hash{head}, haves)
	if err != nil {
		return ErrStorage
	}
	_, err = packfile.NewEncoder(w, packObjects{objects}, false).Encode(hashes, 0)
	return err
}

// pushed reads a push before any of it is stored.
type pushed struct {
	s       *Service
	pack    *gitpack.Pack
	written map[string]string
	served  workspace.Tree
	refused map[string]string
	keep    map[plumbing.Hash]gitpack.Object
	seen    int
}

func (p *pushed) object(h plumbing.Hash, t plumbing.ObjectType) (data []byte, fresh bool, err error) {
	o, fresh := p.pack.Objects[h]
	if !fresh {
		if o, err = p.s.repo.object(h); err != nil {
			return nil, false, err
		}
	}
	if o.Type != t {
		return nil, fresh, gitpack.ErrCorrupt
	}
	return o.Data, fresh, nil
}

func (p *pushed) tree(h plumbing.Hash) ([]gitpack.Entry, error) {
	data, fresh, err := p.object(h, plumbing.TreeObject)
	if err != nil {
		return nil, err
	}
	if fresh {
		p.keep[h] = gitpack.Object{Type: plumbing.TreeObject, Data: data}
	}
	return gitpack.ParseTree(data)
}

var errPushLarge = errors.New("skills: the push has too many files")

// diff calls f with every file of a tree that none of the other trees has the same.
func (p *pushed) diff(prefix string, h plumbing.Hash, others []plumbing.Hash, depth int, f func(path string, e gitpack.Entry, was []plumbing.Hash) error) error {
	if slices.Contains(others, h) {
		return nil
	}
	if depth > maxPushDepth {
		return errPushLarge
	}
	entries, err := p.tree(h)
	if err != nil {
		return err
	}
	if p.seen += len(entries) + 1; p.seen > maxPushEntries {
		return errPushLarge
	}
	beside := make([]map[string]gitpack.Entry, 0, len(others))
	for _, o := range others {
		theirs, err := p.tree(o)
		if err != nil {
			return err
		}
		if p.seen += len(theirs) + 1; p.seen > maxPushEntries {
			return errPushLarge
		}
		m := make(map[string]gitpack.Entry, len(theirs))
		for _, e := range theirs {
			m[e.Name] = e
		}
		beside = append(beside, m)
	}
	for _, e := range entries {
		var was []plumbing.Hash
		same := false
		for _, m := range beside {
			o, ok := m[e.Name]
			same = same || ok && o == e
			if ok && (o.Mode == filemode.Dir) == (e.Mode == filemode.Dir) {
				was = append(was, o.Hash)
			}
		}
		switch {
		case same:
		case e.Mode == filemode.Dir:
			err = p.diff(prefix+e.Name+"/", e.Hash, was, depth+1, f)
		default:
			err = f(prefix+e.Name, e, was)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func secretLines(hide func([]byte) []byte, text, old string) (line int, kind string) {
	if found := sketch.FindSecrets(text, old); len(found) > 0 {
		return found[0].Line, found[0].Kind
	}
	if hide == nil || string(hide([]byte(text))) == text {
		return 0, ""
	}
	for i, l := range strings.Split(text, "\n") {
		if string(hide([]byte(l))) != l && !strings.Contains(old, l) {
			return i + 1, "a value from the Stash"
		}
	}
	// A value over several lines shows in none of them.
	if string(hide([]byte(old))) == old {
		return 1, "a value from the Stash"
	}
	return 0, ""
}

// refusal says why a file of a push cannot be taken, and "" when it can.
func (p *pushed) refusal(path string, e gitpack.Entry, was []plumbing.Hash) (string, error) {
	switch e.Mode {
	case filemode.Symlink:
		return "is a link; the workspace holds only plain files", nil
	case filemode.Submodule:
		return "is a submodule; the workspace holds only plain files", nil
	case filemode.Regular:
	default:
		if e.Mode != filemode.Executable || !ownServerFile(path) {
			return "is marked as a program; run git update-index --chmod=-x on it", nil
		}
	}
	_, popcans := p.written[path]
	if path == workspace.Ignore || popcans || strings.HasPrefix(path, workspace.Generated+"/") {
		if p.served[path].Hash == e.Hash.String() {
			return "", nil
		}
		if _, fresh, err := p.object(e.Hash, plumbing.BlobObject); err == nil && !fresh && popcans {
			return "", nil
		}
		return "is written by Popcan and is not taken back; run git checkout origin/main -- " + path, nil
	}
	tooBig := func(n int64) string {
		return fmt.Sprintf("is %d KiB; a file may have %d", (n+1023)>>10, maxBytes(path)>>10)
	}
	if n := p.pack.Big[e.Hash]; n > 0 {
		return tooBig(n), nil
	}
	data, fresh, err := p.object(e.Hash, plumbing.BlobObject)
	if errors.Is(err, ErrNotFound) || errors.Is(err, gitpack.ErrCorrupt) {
		return "did not come with the push, or is too big", nil
	}
	if err != nil {
		return "", err
	}
	if n := int64(len(data)); n > int64(maxBytes(path)) {
		return tooBig(n), nil
	}
	text := string(data)
	own := ownServerFile(path)
	if why := unfit(path, text); why != "" && !own {
		return why, nil
	}
	if own && !isText(text) {
		if fresh {
			p.keep[e.Hash] = gitpack.Object{Type: plumbing.BlobObject, Data: data}
		}
		return "", nil
	}
	var old strings.Builder
	for _, h := range was {
		if b, _, err := p.object(h, plumbing.BlobObject); err == nil {
			old.Write(b)
			old.WriteByte('\n')
		}
	}
	if line, kind := secretLines(p.s.deps.Hide, text, old.String()); kind != "" {
		return "line " + strconv.Itoa(line) + ": looks like " + kind + "; keep it in the Stash and ask for it by name", nil
	}
	if fresh {
		p.keep[e.Hash] = gitpack.Object{Type: plumbing.BlobObject, Data: data}
	}
	return "", nil
}

// ancestors are all commits before and including h.
func (k *Clone) ancestors(ctx context.Context, h plumbing.Hash) (map[plumbing.Hash]bool, error) {
	seen, queue := map[plumbing.Hash]bool{h: true}, []plumbing.Hash{h}
	objects := &pushObjects{repo: k.s.repo, stopped: ctx.Err}
	for len(queue) > 0 {
		c, err := object.GetCommit(objects, queue[0])
		if err != nil {
			return nil, cmp.Or(ctx.Err(), ErrStorage)
		}
		queue = queue[1:]
		for _, p := range c.ParentHashes {
			if !seen[p] {
				seen[p] = true
				queue = append(queue, p)
			}
		}
	}
	return seen, nil
}

// commits reads the new commits of a push, newest first. They must go on from what the server has.
func (k *Clone) commits(ctx context.Context, p *pushed, served, head plumbing.Hash) (map[plumbing.Hash]gitpack.Commit, []plumbing.Hash, error) {
	known, err := k.ancestors(ctx, served)
	if err != nil {
		return nil, nil, err
	}
	found, order, reached := map[plumbing.Hash]gitpack.Commit{}, []plumbing.Hash{}, false
	for queue := []plumbing.Hash{head}; len(queue) > 0; {
		h := queue[0]
		queue = queue[1:]
		if reached = reached || h == served; known[h] {
			continue
		}
		if _, done := found[h]; done {
			continue
		}
		if len(order) == maxPushCommits {
			return nil, nil, refusePush("too many commits", fmt.Sprintf("A push may bring at most %d commits. Push them in parts, or squash them.", maxPushCommits))
		}
		data, _, err := p.object(h, plumbing.CommitObject)
		if err != nil {
			return nil, nil, refusePush("the history is cut", "The commit "+short(h)+" did not come with the push.")
		}
		c, err := gitpack.ParseCommit(data)
		if err != nil {
			return nil, nil, refusePush("a commit is damaged", "The commit "+short(h)+" cannot be read.")
		}
		if line, kind := secretLines(k.s.deps.Hide, string(data), ""); kind != "" {
			return nil, nil, refusePush("a secret was found", "The message of the commit "+short(h)+" has what looks like "+kind+" (line "+strconv.Itoa(line)+"). Change the message and push again.")
		}
		found[h], order = c, append(order, h)
		p.keep[h] = gitpack.Object{Type: plumbing.CommitObject, Data: data}
		queue = append(queue, c.Parents...)
	}
	if !reached {
		return nil, nil, refusePush("main cannot be rewritten", "Popcan keeps every commit of main. Run git pull, then push again; a force push is never taken.")
	}
	return found, order, nil
}

func short(h plumbing.Hash) string { return h.String()[:8] }

func (k *Clone) commitTree(p *pushed, all map[plumbing.Hash]gitpack.Commit, h plumbing.Hash) (plumbing.Hash, error) {
	if c, ok := all[h]; ok {
		return c.Tree, nil
	}
	data, _, err := p.object(h, plumbing.CommitObject)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	c, err := gitpack.ParseCommit(data)
	return c.Tree, err
}

// read checks all a push brings and answers the files it wants on main. Nothing is stored yet.
func (k *Clone) read(ctx context.Context, p *pushed, served, head plumbing.Hash) (workspace.Tree, string, error) {
	all, order, err := k.commits(ctx, p, served, head)
	if err != nil {
		return nil, "", err
	}
	trouble := func(err error) error {
		switch {
		case errors.Is(err, errPushLarge):
			return refusePush("too many files", "The push has too many files or folders.")
		case errors.Is(err, gitpack.ErrCorrupt), errors.Is(err, ErrNotFound):
			return refusePush("a folder is damaged", "A folder of the push cannot be read.")
		}
		return err
	}
	for _, h := range order {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		c := all[h]
		others := make([]plumbing.Hash, 0, len(c.Parents))
		for _, parent := range c.Parents {
			t, err := k.commitTree(p, all, parent)
			if err != nil {
				return nil, "", trouble(err)
			}
			others = append(others, t)
		}
		err := p.diff("", c.Tree, others, 0, func(path string, e gitpack.Entry, was []plumbing.Hash) error {
			if _, done := p.refused[path]; done || len(p.refused) >= 4*maxRefusedShown {
				return nil
			}
			why, err := p.refusal(path, e, was)
			if why != "" {
				p.refused[path] = why
				if h != head {
					p.refused[path] += " (in the commit " + short(h) + ")"
				}
			}
			return err
		})
		if err != nil {
			return nil, "", trouble(err)
		}
	}
	if len(p.refused) > 0 {
		lines := append([]string{"Popcan does not take these files:"}, reasons(p.refused)...)
		return nil, "", refusePush("some files were refused", append(lines, "Take them out of the commits that have them (git commit --amend or git rebase), then push again.")...)
	}
	next := workspace.Tree{}
	p.seen = 0
	if err := p.diff("", all[head].Tree, nil, 0, func(path string, e gitpack.Entry, _ []plumbing.Hash) error {
		next[path] = workspace.Blob{Hash: e.Hash.String(), Mode: uint32(e.Mode)}
		return nil
	}); err != nil {
		return nil, "", trouble(err)
	}
	subject := subjectOf(all[head].Message)
	if len(order) > 1 {
		subject = truncate(subject, 160) + fmt.Sprintf(" (%d commits)", len(order))
	}
	return next, subject, nil
}

func subjectOf(message string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
	line = strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, line)
	return cmp.Or(truncate(strings.TrimSpace(line), 180), "Push from git")
}

func tooMany(n int) error {
	return refusePush("too many files", fmt.Sprintf("A push may change at most %d files; this one changes %d or more.", MaxDraftChanges, n))
}

// strip refuses a pushed tree that changed the files Popcan writes, or has names that clash.
func (p *pushed) strip(next workspace.Tree) error {
	refused := map[string]string{}
	for _, path := range append(slices.Collect(maps.Keys(p.written)), workspace.Ignore) {
		if was, ok := p.served[path]; ok && next[path] != was {
			refused[path] = "is written by Popcan; run git checkout origin/main -- " + path
		}
	}
	added := 0
	for path := range next {
		if was, had := p.served[path]; !had || was != next[path] {
			if m, _, in := workspace.Split(path); in {
				if _, whole := next[m.Dir()+"/"+m.EntryFile()]; !whole {
					refused[path] = "is in the folder of a skill that has no " + m.EntryFile()
				}
			}
		}
		if _, had := p.served[path]; had {
			continue
		}
		if added++; added > MaxDraftChanges {
			return tooMany(added)
		}
		if other, clash := workspace.Clash(next, path); clash {
			refused[path] = "cannot stand beside " + strconv.QuoteToASCII(other) + ": some computers read both as one name"
		}
	}
	if len(refused) > 0 {
		return refusePush("some files were refused", append([]string{"Popcan does not take these changes:"}, reasons(refused)...)...)
	}
	return nil
}

// Take lands a push as one commit of main when it passes what a draft has to pass.
func (k *Clone) Take(ctx context.Context, by string, old, new plumbing.Hash, pack *gitpack.Pack, say func(line string)) error {
	if !k.busy.TryLock() {
		return refusePush("another push is being checked", "Another push is being checked. Try again when it is done.")
	}
	defer k.busy.Unlock()
	err := k.take(ctx, by, old, new, pack, say)
	var refusal *PushRefusal
	editing, isEditing := errors.AsType[*workspace.EditingError](err)
	switch {
	case err == nil, errors.As(err, &refusal):
		return err
	case errors.Is(err, ErrMoved):
		return refusePush("fetch first", "main changed while your push was checked. Run git pull, then push again.")
	case isEditing:
		return refusePush("a skill is being edited", strings.TrimPrefix(editing.Error(), "workspace: ")+".", "Push again when that is done, or take the skill over in the panel.")
	case errors.Is(err, scripthost.ErrUnavailable):
		return refusePush("the checks cannot run", "The container that checks skills is not running. Look at it in the panel and push again.")
	case errors.Is(err, ErrInvalid):
		return refusePush("the check found errors", strings.TrimPrefix(err.Error(), "skills: "))
	case ctx.Err() != nil:
		return refusePush("it took too long", "The push took too long and nothing was changed.")
	}
	return err
}

func (k *Clone) take(ctx context.Context, by string, old, new plumbing.Hash, pack *gitpack.Pack, say func(line string)) error {
	s := k.s
	st, written, err := k.sync(ctx)
	if err != nil {
		return err
	}
	if old != st.served {
		return refusePush("fetch first", "main has changes you do not have. Run git pull, then push again.")
	}
	p := &pushed{s: s, pack: pack, refused: map[string]string{}, keep: map[plumbing.Hash]gitpack.Object{}}
	if p.served, p.written, err = k.servedTree(st, written); err != nil {
		return err
	}
	next, subject, err := k.read(ctx, p, st.served, new)
	if err != nil {
		return err
	}
	if err := p.strip(next); err != nil {
		return err
	}
	for path := range p.written {
		delete(next, path)
	}
	if err := s.repo.keepObjects(p.keep); err != nil {
		return err
	}
	l, err := s.repo.pushLanding(st, new, next)
	if err != nil {
		return err
	}
	if len(l.Paths) == 0 {
		_, err := s.repo.Land(l, subject, "Owner")
		return err
	}
	if len(l.Paths) > MaxDraftChanges {
		return tooMany(len(l.Paths))
	}
	l.Message, l.Author = subject, "Owner"
	return k.land(ctx, by, l, say)
}

// servedTree is the tree the client has, and those of Popcan's files in it that are not main's own.
func (k *Clone) servedTree(st cloneState, written map[string]string) (workspace.Tree, map[string]string, error) {
	r := k.s.repo
	r.mu.Lock()
	defer r.mu.Unlock()
	trees := [2]workspace.Tree{}
	for i, h := range []plumbing.Hash{st.served, st.main} {
		c, err := r.r.CommitObject(h)
		if err != nil {
			return nil, nil, ErrStorage
		}
		if trees[i], err = r.tree(c.TreeHash); err != nil {
			return nil, nil, err
		}
	}
	own := map[string]string{}
	for p, text := range written {
		if _, kept := trees[1][p]; !kept {
			own[p] = text
		}
	}
	return trees[0], own, nil
}

func gateLines(res ApplyResult) []string {
	var out []string
	for _, p := range res.Problems {
		if p.Severity == scripthost.SeverityError || len(res.Problems) < maxRefusedShown {
			out = append(out, fmt.Sprintf("%s:%d:%d: %s", p.File, p.Line, p.Column, p.Message))
		}
	}
	for _, name := range res.Failed {
		out = append(out, "failed: "+name)
	}
	if res.Regression != "" && res.Regression != "passed" {
		out = append(out, res.Reasons[0]+": "+res.Regression)
	}
	return append(out, "Nothing was changed on the server.")
}

func (k *Clone) land(ctx context.Context, by string, l Landing, say func(line string)) error {
	s, c := k.s, Caller{Kind: "owner"}
	mods, err := s.landedModules(ctx, l, "")
	if err != nil {
		return err
	}
	var gone []string
	for _, m := range mods {
		if m.To == "" {
			gone = append(gone, m.Slug)
		}
	}
	if len(gone) > 0 {
		return refusePush("skills are not deleted by a push", "The push removes or renames the skills "+strings.Join(gone, ", ")+". Delete a skill in the panel: its data and tasks go with it.")
	}
	// By path and not by version: a skill that only moves to another folder is edited too.
	edited := map[string]bool{}
	for _, p := range l.Paths {
		if m, _, in := workspace.Split(p); in {
			edited[m.Slug] = true
		}
	}
	for _, slug := range slices.Sorted(maps.Keys(edited)) {
		had, held := s.EditedBy(slug)
		if err := s.Hold(ctx, c, by, slug); err != nil {
			return err
		}
		if !held || had.Actor != ActorOf(c) {
			defer s.Release(c, slug)
		}
	}
	say(fmt.Sprintf("Checking %d changed files and %d skills...", len(l.Paths), len(mods)))
	res := ApplyResult{}
	if err := s.gateLanding(ctx, l, mods, false, &res); err != nil {
		return err
	}
	if len(res.Reasons) > 0 {
		return refusePush(res.Reasons[0], gateLines(res)...)
	}
	waits := map[string][]string{}
	for _, m := range mods {
		why, err := s.widens(ctx, m.Slug, m.direct, m.files, m.meta, m.fns)
		if err != nil {
			return err
		}
		unmarked, err := s.unmarksPayments(ctx, m.Slug, m.files, m.fns)
		if err != nil {
			return err
		}
		declared, err := s.widensDeclared(ctx, m.Slug, m.meta.declared())
		if err != nil {
			return err
		}
		if why = slices.Concat(why, unmarked, declared); len(why) > 0 {
			waits[m.Slug] = why
		}
	}
	if l, err = s.place(l, mods); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	a, err := s.landPush(context.WithoutCancel(ctx), by, l, mods, waits)
	if err != nil {
		return err
	}
	say("Landed on main.")
	for _, p := range res.Programs {
		if len(p.Shared) > 0 {
			say(p.Path + ": every visitor can read " + strings.Join(p.Shared, ", ") + ", which the server uses too.")
		}
	}
	for _, reason := range a.Reasons {
		say("Waits for your approval in the panel: " + reason)
	}
	return nil
}

// landPush puts a checked push on main. A skill it asks nothing new for stays approved; the others wait for the owner.
func (s *Service) landPush(ctx context.Context, by string, l Landing, mods []landedModule, waits map[string][]string) (SkillApply, error) {
	a := SkillApply{
		ID: ids.New("sap_"), Actor: ActorOf(Caller{Kind: "owner"}), Caller: truncate(by, 80), Kind: ApplySelf, Status: ApplyApplied,
		Reasons: []string{}, Note: l.Message, CreatedAt: s.now().Unix(), Modules: slugsOf(mods), Paths: l.Paths, by: Maker{Kind: "owner"},
	}
	for _, slug := range slices.Sorted(maps.Keys(waits)) {
		a.Reasons = append(a.Reasons, slug+": "+strings.Join(waits[slug], "; "))
	}
	a.name(l, "", mods)
	offline, err := s.withdrawn(ctx, l)
	if err != nil {
		return a, err
	}
	a.Offline = offline
	defer s.declaredChanged(ctx)
	err = func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.put(ctx, l, mods, l.Message, l.Author); err != nil {
			return err
		}
		for _, m := range mods {
			if _, wait := waits[m.Slug]; wait {
				continue
			}
			hosts, _ := json.Marshal(m.meta.Hosts)
			names, _ := json.Marshal(m.approved())
			if err := s.q.ApproveSkillFunctions(ctx, db.ApproveSkillFunctionsParams{Slug: m.Slug, Names: string(names), TreeHash: m.To, Hosts: string(hosts), ApprovedAt: s.now().Unix(), Declared: m.meta.declared().Encode()}); err != nil {
				return ErrStorage
			}
		}
		return s.insertApply(ctx, a, s.changesOf(l, "", mods))
	}()
	if err != nil {
		return a, err
	}
	s.outdate(ctx, nil, nil)
	s.landed(ctx, a.by, true, l.Paths)
	if s.notices != nil {
		s.notices.SelfApplied(ctx, a, s.diffOf(a, l))
		s.outdate(ctx, nil, nil)
	}
	return a, nil
}
