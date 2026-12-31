package sources

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	gitpackfile "github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/popcan-app/popcan/internal/gitssh/gitpack"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	maxReport = 1 << 20
	maxExtra  = 1 << 20
)

var loginForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// SetFork makes a key for the owner's copy of a source, or keeps the one it has for the same address.
func (s *Service) SetFork(ctx context.Context, source, at, login string) (Fork, error) {
	row, err := s.row(ctx, source)
	if err != nil {
		return Fork{}, err
	}
	a, err := parseAddress(at)
	if err == nil {
		a, err = a.overSSH()
	}
	if err != nil {
		return Fork{}, err
	}
	if !loginForm.MatchString(login) {
		return Fork{}, ErrInvalid
	}
	s.adding.Lock()
	defer s.adding.Unlock()
	old, err := s.o.Store.Q.PackForkGet(ctx, source)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Fork{}, err
	}
	next := db.PackForkPutParams{Source: source, Address: a.text, Login: login, Secret: old.Secret, PublicKey: old.PublicKey, HostKey: old.HostKey, RefusedKey: old.RefusedKey}
	ctx = context.WithoutCancel(ctx)
	if old.Address != a.text {
		next.HostKey, next.RefusedKey = "", ""
		if next.Secret, next.PublicKey, err = s.sealKey(ctx, "Packs · copy of "+row.Name, "Used by Popcan to send packs to your copy of a source"); err != nil {
			return Fork{}, err
		}
	}
	if err := s.o.Store.Q.PackForkPut(ctx, next); err != nil {
		if next.Secret != old.Secret {
			_ = s.o.Secrets.Delete(ctx, next.Secret)
		}
		return Fork{}, err
	}
	if old.Secret != "" && old.Secret != next.Secret {
		if err := s.o.Secrets.Delete(ctx, old.Secret); err != nil && !errors.Is(err, secrets.ErrNotFound) {
			s.o.Log.Warn("the old key of a copy of a source stays in the Stash", "source", source, "error", err)
		}
	}
	return Fork{Source: source, Address: next.Address, Login: login, PublicKey: next.PublicKey, OtherHostKey: next.RefusedKey != ""}, nil
}

func (s *Service) Fork(ctx context.Context, source string) (Fork, error) {
	f, err := s.fork(ctx, source)
	return Fork{Source: f.Source, Address: f.Address, Login: f.Login, PublicKey: f.PublicKey, OtherHostKey: f.RefusedKey != ""}, err
}

// AcceptForkHost trusts the key the host of the owner's copy showed when it was refused, and no third one.
func (s *Service) AcceptForkHost(ctx context.Context, source string) error {
	s.adding.Lock()
	defer s.adding.Unlock()
	f, err := s.fork(ctx, source)
	if err != nil || f.RefusedKey == "" {
		return err
	}
	_, err = s.o.Store.Q.PackForkHostKeySet(ctx, db.PackForkHostKeySetParams{HostKey: f.RefusedKey, Source: source})
	return err
}

// keyOfFork writes down what the host of the owner's copy showed.
func (s *Service) keyOfFork(ctx context.Context, f db.PackFork, host *hostKey) error {
	trusted, refused := host.result()
	if trusted == f.HostKey && refused == f.RefusedKey {
		return nil
	}
	_, err := s.o.Store.Q.PackForkHostKeySet(context.WithoutCancel(ctx), db.PackForkHostKeySetParams{HostKey: trusted, RefusedKey: refused, Source: f.Source})
	return err
}

func (s *Service) fork(ctx context.Context, source string) (db.PackFork, error) {
	f, err := s.o.Store.Q.PackForkGet(ctx, source)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	return f, err
}

// Send puts one commit with this pack, and nothing else but extra, on a branch of the owner's copy. The address it
// answers is the page where the owner asks the source to take it.
func (s *Service) Send(ctx context.Context, fork Fork, p packfile.Pack, extra map[string][]byte) (compare string, err error) {
	row, err := s.row(ctx, fork.Source)
	if err != nil {
		return "", err
	}
	f, err := s.fork(ctx, fork.Source)
	if err != nil {
		return "", err
	}
	if !goodID(p.ID) || p.Version < 1 || !sendable(p.Files, extra) {
		return "", ErrInvalid
	}
	if row.IsOff != 0 {
		return "", ErrNotFound
	}
	if err := s.visit(ctx, fork.Source, true); err != nil {
		return "", err
	}
	if row, err = s.row(ctx, fork.Source); err != nil {
		return "", err
	}
	if row.Error != "" {
		return "", reasonError(row.Error)
	}
	var there string
	root := false
	err = s.with(ctx, row, func(sh *shelf) error {
		if sh == nil {
			return ErrNoPacks
		}
		e, ok := sh.find(p.ID)
		if sh.Root && !ok {
			return ErrInvalid
		}
		there, root = e.Tree, sh.Root
		return nil
	})
	if err != nil {
		return "", err
	}
	a, err := parseAddress(f.Address)
	if err != nil {
		return "", err
	}
	inner, cancel := context.WithTimeout(ctx, visitWait)
	defer cancel()
	branch := "pack/" + p.ID + "-" + strconv.Itoa(p.Version)
	if err := s.push(inner, f, a, branch, there, root, p, extra); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if Reason(err) == "" && !errors.Is(err, ErrBehind) && !errors.Is(err, ErrInvalid) && !errors.Is(err, secrets.ErrUnavailable) {
			s.o.Log.Debug("a pack was not sent", "source", f.Source, "why", cause(err))
			return "", ErrUnavailable
		}
		return "", err
	}
	up, err := parseAddress(row.Address)
	if err != nil {
		return "", err
	}
	return comparePage(up, a, s.state(row.ID).Branch, branch), nil
}

func reasonError(word string) error {
	for _, err := range []error{ErrDenied, ErrMissing, ErrHostKey, ErrTooBig, ErrNoPacks} {
		if Reason(err) == word {
			return err
		}
	}
	return ErrUnavailable
}

func sendable(files, extra map[string][]byte) bool {
	if len(files) == 0 || len(files) > maxFiles || files[packfile.File] == nil {
		return false
	}
	total, more := 0, 0
	for at, b := range files {
		first, _, _ := strings.Cut(at, "/")
		if !goodPath(at) || !slices.Contains(packfile.Parts, first) {
			return false
		}
		total += len(b)
	}
	for at, b := range extra {
		if !goodPath(at) || strings.HasPrefix(at, ".") || strings.HasPrefix(at, packfile.Folder+"/") || at == packfile.Folder {
			return false
		}
		more += len(b)
	}
	return total <= maxPackSize && more <= maxExtra
}

func goodPath(at string) bool {
	if at == "" || path.Clean(at) != at || at[0] == '/' || strings.HasPrefix(at, "../") || at == ".." || at == "." {
		return false
	}
	for part := range strings.SplitSeq(at, "/") {
		if !plain(part) || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func (s *Service) push(ctx context.Context, f db.PackFork, a address, branch, there string, root bool, pack packfile.Pack, extra map[string][]byte) error {
	key, err := s.o.Secrets.Value(ctx, f.Secret, keyReader)
	if errors.Is(err, secrets.ErrNotFound) {
		return ErrKey
	}
	if err != nil {
		return err
	}
	host := &hostKey{trusted: f.HostKey}
	c, err := s.o.net.open(ctx, a, []byte(key), host)
	if err := errors.Join(err, s.keyOfFork(ctx, f, host)); err != nil {
		return err
	}
	defer c.close()
	_, head := newest(c.refs)
	if head.IsZero() {
		return ErrBehind
	}
	folder, err := os.MkdirTemp(s.folder(f.Source), s.tmp)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	from, err := c.ask(ctx, head)
	if err != nil {
		return err
	}
	pile, done, err := s.download(ctx, from, folder, s.o.limits)
	if err != nil {
		return err
	}
	b := &builder{from: pile, to: memory.NewStorage()}
	commit, err := b.commit(head, there, root, pack, extra, object.Signature{
		Name: f.Login, Email: f.Login + "@users.noreply.github.com", When: s.o.Now().UTC(),
	})
	done()
	if err != nil {
		return err
	}
	err = s.give(ctx, a, []byte(key), host, plumbing.NewBranchReferenceName(branch), commit, b)
	if _, refused := host.result(); refused != "" {
		err = errors.Join(err, s.keyOfFork(ctx, f, host))
	}
	return err
}

// give moves the branch of this pack and version. It is Popcan's own, so a second try takes the place of the first.
func (s *Service) give(ctx context.Context, a address, key []byte, host *hostKey, ref plumbing.ReferenceName, commit plumbing.Hash, b *builder) error {
	c, err := s.o.net.overSSH(ctx, a, key, host, receivePack)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	refs := packp.NewAdvRefs()
	if err := refs.Decode(io.LimitReader(c, maxRefs)); err != nil {
		return c.explain(err)
	}
	if !refs.Capabilities.Supports(capability.ReportStatus) {
		return ErrUnavailable
	}
	req := packp.NewReferenceUpdateRequest()
	_ = req.Capabilities.Set(capability.ReportStatus)
	req.Commands = []*packp.Command{{Name: ref, Old: refs.References[ref.String()], New: commit}}
	w := bufio.NewWriter(c)
	werr := req.Encode(w)
	if werr == nil {
		_, werr = gitpackfile.NewEncoder(w, b.to, false).Encode(b.made, 0)
	}
	werr = errors.Join(werr, w.Flush(), c.stdin.Close())
	report := packp.NewReportStatus()
	if err := report.Decode(io.LimitReader(c, maxReport)); err != nil {
		return c.explain(errors.Join(err, werr))
	}
	if report.UnpackStatus != "ok" || len(report.CommandStatuses) != 1 || report.CommandStatuses[0].ReferenceName != ref {
		return ErrUnavailable
	}
	if report.CommandStatuses[0].Status != "ok" {
		return ErrDenied
	}
	return nil
}

// builder makes the objects of one commit over a repository it has only the newest state of.
type builder struct {
	from *pile
	to   *memory.Storage
	made []plumbing.Hash
}

func (b *builder) put(kind plumbing.ObjectType, data []byte) (plumbing.Hash, error) {
	h := plumbing.ComputeHash(kind, data)
	if _, ok := b.from.byHash[h]; ok || slices.Contains(b.made, h) {
		return h, nil
	}
	o := b.to.NewEncodedObject()
	o.SetType(kind)
	w, err := o.Writer()
	if err != nil {
		return h, err
	}
	if _, err := w.Write(data); err != nil {
		return h, err
	}
	if _, err := b.to.SetEncodedObject(o); err != nil {
		return h, err
	}
	b.made = append(b.made, h)
	return h, nil
}

func (b *builder) commit(head plumbing.Hash, there string, root bool, pack packfile.Pack, extra map[string][]byte, by object.Signature) (plumbing.Hash, error) {
	hash, top, err := b.from.root(head)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if root {
		if hash.String() != there {
			return plumbing.ZeroHash, ErrBehind
		}
		top = slices.DeleteFunc(slices.Clone(top), func(e gitpack.Entry) bool { return slices.Contains(packfile.Parts, e.Name) })
		if top, err = b.with(top, pack.Files); err != nil {
			return plumbing.ZeroHash, err
		}
	} else {
		var packs []gitpack.Entry
		if e, ok := named(top, packfile.Folder); ok {
			if e.Mode != filemode.Dir {
				return plumbing.ZeroHash, ErrBehind
			}
			if packs, err = b.from.tree(e.Hash); err != nil {
				return plumbing.ZeroHash, err
			}
		}
		mine := ""
		if e, ok := named(packs, pack.ID); ok {
			mine = e.Hash.String()
		}
		if mine != there {
			return plumbing.ZeroHash, ErrBehind
		}
		made, err := b.with(nil, pack.Files)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		if packs, err = b.set(packs, pack.ID, made); err != nil {
			return plumbing.ZeroHash, err
		}
		if top, err = b.set(top, packfile.Folder, packs); err != nil {
			return plumbing.ZeroHash, err
		}
	}
	if top, err = b.with(top, extra); err != nil {
		return plumbing.ZeroHash, err
	}
	tree, err := b.tree(top)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if tree == hash {
		return plumbing.ZeroHash, ErrInvalid
	}
	name, _, _ := strings.Cut(pack.Name, "\n")
	c := object.Commit{Author: by, Committer: by, Message: name + " " + strconv.Itoa(pack.Version) + "\n", TreeHash: tree, ParentHashes: []plumbing.Hash{head}}
	o := &plumbing.MemoryObject{}
	if err := c.Encode(o); err != nil {
		return plumbing.ZeroHash, err
	}
	r, err := o.Reader()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return b.put(plumbing.CommitObject, data)
}

// with writes files into a folder, whose other entries stay as they are.
func (b *builder) with(t []gitpack.Entry, files map[string][]byte) ([]gitpack.Entry, error) {
	t = slices.Clone(t)
	below := map[string]map[string][]byte{}
	for at, data := range files {
		name, rest, deeper := strings.Cut(at, "/")
		if deeper {
			if below[name] == nil {
				below[name] = map[string][]byte{}
			}
			below[name][rest] = data
			continue
		}
		h, err := b.put(plumbing.BlobObject, data)
		if err != nil {
			return nil, err
		}
		t = replace(t, gitpack.Entry{Name: name, Mode: filemode.Regular, Hash: h})
	}
	for name, sub := range below {
		var list []gitpack.Entry
		if e, ok := named(t, name); ok && e.Mode == filemode.Dir {
			var err error
			if list, err = b.from.tree(e.Hash); err != nil {
				return nil, err
			}
		}
		list, err := b.with(list, sub)
		if err != nil {
			return nil, err
		}
		if t, err = b.set(t, name, list); err != nil {
			return nil, err
		}
	}
	return t, nil
}

func (b *builder) set(t []gitpack.Entry, name string, list []gitpack.Entry) ([]gitpack.Entry, error) {
	h, err := b.tree(list)
	return replace(slices.Clone(t), gitpack.Entry{Name: name, Mode: filemode.Dir, Hash: h}), err
}

func replace(t []gitpack.Entry, e gitpack.Entry) []gitpack.Entry {
	return append(slices.DeleteFunc(t, func(o gitpack.Entry) bool { return o.Name == e.Name }), e)
}

func (b *builder) tree(t []gitpack.Entry) (plumbing.Hash, error) {
	order := func(e gitpack.Entry) string {
		if e.Mode == filemode.Dir {
			return e.Name + "/"
		}
		return e.Name
	}
	t = slices.SortedFunc(slices.Values(t), func(x, y gitpack.Entry) int { return strings.Compare(order(x), order(y)) })
	var data []byte
	for _, e := range t {
		data = append(data, strings.TrimLeft(e.Mode.String(), "0")+" "+e.Name+"\x00"...)
		data = append(data, e.Hash[:]...)
	}
	return b.put(plumbing.TreeObject, data)
}

func comparePage(up, fork address, base, branch string) string {
	if base == "" {
		base = skills.DefaultBranch
	}
	web := func(a address) string {
		host := a.host
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		if a.web && a.port != 443 {
			host += ":" + strconv.Itoa(a.port)
		}
		return "https://" + host + "/" + strings.TrimPrefix(a.repository(), "~/")
	}
	switch {
	case strings.Contains(fork.host, "gitlab"):
		return web(fork) + "/-/merge_requests/new?merge_request%5Bsource_branch%5D=" + url.QueryEscape(branch)
	case fork.host == "bitbucket.org":
		return web(fork) + "/pull-requests/new?source=" + url.QueryEscape(branch)
	}
	from := branch
	if owner, _, _ := strings.Cut(fork.repository(), "/"); up.repository() != fork.repository() {
		from = owner + ":" + branch
	}
	return web(up) + "/compare/" + (&url.URL{Path: base}).EscapedPath() + "..." + from
}
