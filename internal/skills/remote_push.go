package skills

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/revlist"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"golang.org/x/crypto/ssh"
)

const (
	maxAdvertisedRefs = 16 << 20
	maxPushReport     = 1 << 20
)

type pushRun struct {
	cancel context.CancelFunc
}

func (rm *Remote) supersede() {
	if rm.active != nil {
		rm.active.cancel()
		rm.active = nil
	}
}

func (rm *Remote) finish(run *pushRun, record func() error) error {
	rm.mu.Lock()
	defer rm.mu.Unlock()
	if rm.active != run {
		return ErrRemoteChanged
	}
	rm.active = nil
	if record() != nil {
		return ErrStorage
	}
	return nil
}

type hostKeyCheck struct {
	mu      sync.Mutex
	trusted string
	refused bool
}

func (h *hostKeyCheck) check(k ssh.PublicKey) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	fp, err := CheckHostKey(h.trusted, k)
	if err != nil {
		h.refused = true
		return err
	}
	h.trusted = fp
	return nil
}

func (h *hostKeyCheck) result() (trusted string, refused bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.trusted, h.refused
}

func classifyPush(ctx context.Context, err error, hostKeyRefused bool) (string, error) {
	var netErr net.Error
	var opErr *net.OpError
	switch {
	case hostKeyRefused:
		return PushErrHostKeyChanged, ErrHostKeyChanged
	case errors.Is(err, ErrRemoteRejected):
		return PushErrRejected, ErrRemoteRejected
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return PushErrTimeout, ErrRemoteTimeout
	case ctx.Err() != nil:
		return PushErrFailed, ErrRemoteFailed
	case errors.As(err, &netErr) && netErr.Timeout():
		return PushErrTimeout, ErrRemoteTimeout
	case strings.Contains(err.Error(), "unable to authenticate"):
		return PushErrAuth, ErrRemoteAuth
	case errors.Is(err, ErrRemoteNotFound):
		return PushErrNotFound, ErrRemoteNotFound
	case errors.As(err, &opErr):
		return PushErrUnreachable, ErrRemoteUnreachable
	}
	return PushErrFailed, ErrRemoteFailed
}

func (r *Repo) pushHead() (plumbing.Hash, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	head, err := r.head()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if head == nil {
		return plumbing.ZeroHash, ErrNothingToPush
	}
	return head.Hash, nil
}

func (r *Repo) push(ctx context.Context, conn Conn, branch string, head plumbing.Hash) error {
	adv := packp.NewAdvRefs()
	err := adv.Decode(io.LimitReader(conn, maxAdvertisedRefs))
	if err != nil && !errors.Is(err, packp.ErrEmptyAdvRefs) {
		return advertiseError(conn, err)
	}
	ref := plumbing.NewBranchReferenceName(branch)
	old := adv.References[ref.String()]
	if old == head {
		_, _ = conn.Write(pktline.FlushPkt)
		return nil
	}
	if !adv.Capabilities.Supports(capability.ReportStatus) {
		return ErrRemoteFailed
	}
	objects := &pushObjects{repo: r, stopped: ctx.Err}
	if !old.IsZero() {
		if err := fastForward(objects, old, head); err != nil {
			return err
		}
	}
	haves := make([]plumbing.Hash, 0, len(adv.References))
	for _, h := range adv.References {
		haves = append(haves, h)
	}
	hashes, err := revlist.Objects(objects, []plumbing.Hash{head}, haves)
	if err != nil {
		return ErrStorage
	}
	req := packp.NewReferenceUpdateRequestFromCapabilities(adv.Capabilities)
	req.Commands = []*packp.Command{{Name: ref, Old: old, New: head}}
	werr := sendPack(conn, req, objects, hashes)
	if werr != nil && !errors.Is(werr, io.EOF) {
		return werr
	}
	if err := readReport(conn, ref); err != nil {
		return err
	}
	return werr
}

func advertiseError(conn Conn, err error) error {
	text := err.Error()
	if errors.Is(err, packp.ErrEmptyInput) {
		text = conn.Stderr()
	}
	text = strings.ToLower(text)
	for _, s := range []string{
		"repository not found", "does not appear to be a git repository", "repository does not exist",
		"no such repository", "access denied", "could not be found",
	} {
		if strings.Contains(text, s) {
			return ErrRemoteNotFound
		}
	}
	return err
}

func fastForward(s storer.EncodedObjectStorer, old, head plumbing.Hash) error {
	from, err := object.GetCommit(s, old)
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return ErrRemoteRejected
	}
	if err != nil {
		return ErrStorage
	}
	to, err := object.GetCommit(s, head)
	if err != nil {
		return ErrStorage
	}
	ok, err := from.IsAncestor(to)
	if err != nil {
		return ErrStorage
	}
	if !ok {
		return ErrRemoteRejected
	}
	return nil
}

func sendPack(conn Conn, req *packp.ReferenceUpdateRequest, s *pushObjects, hashes []plumbing.Hash) error {
	w := bufio.NewWriterSize(conn, 32<<10)
	if err := req.Encode(w); err != nil {
		return err
	}
	if _, err := packfile.NewEncoder(w, packObjects{s}, false).Encode(hashes, 0); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return conn.CloseWrite()
}

func readReport(r io.Reader, ref plumbing.ReferenceName) error {
	report := packp.NewReportStatus()
	if err := report.Decode(io.LimitReader(r, maxPushReport)); err != nil {
		return err
	}
	if report.UnpackStatus != "ok" {
		return ErrRemoteFailed
	}
	updated := false
	for _, s := range report.CommandStatuses {
		switch {
		case s.ReferenceName != ref:
			return ErrRemoteFailed
		case s.Status == "ok":
			updated = true
		case strings.Contains(s.Status, "non-fast-forward"), strings.Contains(s.Status, "fetch first"):
			return ErrRemoteRejected
		default:
			return ErrRemoteFailed
		}
	}
	if !updated {
		return ErrRemoteFailed
	}
	return nil
}

var errPushReadOnly = errors.New("skills: the repository is read-only during a push")

type pushObjects struct {
	repo    *Repo
	stopped func() error
}

func (p *pushObjects) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if err := p.stopped(); err != nil {
		return nil, err
	}
	p.repo.mu.Lock()
	defer p.repo.mu.Unlock()
	o, err := p.repo.r.Storer.EncodedObject(t, h)
	if err != nil {
		return nil, err
	}
	o.Hash()
	return o, nil
}

func (p *pushObjects) HasEncodedObject(h plumbing.Hash) error {
	_, err := p.EncodedObject(plumbing.AnyObject, h)
	return err
}

func (p *pushObjects) EncodedObjectSize(h plumbing.Hash) (int64, error) {
	o, err := p.EncodedObject(plumbing.AnyObject, h)
	if err != nil {
		return 0, err
	}
	return o.Size(), nil
}

func (p *pushObjects) NewEncodedObject() plumbing.EncodedObject { return &plumbing.MemoryObject{} }

func (p *pushObjects) SetEncodedObject(plumbing.EncodedObject) (plumbing.Hash, error) {
	return plumbing.ZeroHash, errPushReadOnly
}

func (p *pushObjects) IterEncodedObjects(plumbing.ObjectType) (storer.EncodedObjectIter, error) {
	return nil, errPushReadOnly
}

func (p *pushObjects) AddAlternate(string) error { return errPushReadOnly }

type packObjects struct{ *pushObjects }

func (p packObjects) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	o, err := p.pushObjects.EncodedObject(t, h)
	if err != nil {
		return nil, err
	}
	return &packObject{from: p.pushObjects, hash: h, kind: o.Type(), size: o.Size()}, nil
}

type packObject struct {
	from *pushObjects
	hash plumbing.Hash
	kind plumbing.ObjectType
	size int64
}

func (o *packObject) Hash() plumbing.Hash             { return o.hash }
func (o *packObject) Type() plumbing.ObjectType       { return o.kind }
func (o *packObject) SetType(t plumbing.ObjectType)   { o.kind = t }
func (o *packObject) Size() int64                     { return o.size }
func (o *packObject) SetSize(n int64)                 { o.size = n }
func (o *packObject) Writer() (io.WriteCloser, error) { return nil, errPushReadOnly }

func (o *packObject) Reader() (io.ReadCloser, error) {
	full, err := o.from.EncodedObject(o.kind, o.hash)
	if err != nil {
		return nil, err
	}
	return full.Reader()
}
