package imap

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/popcan-app/popcan/internal/mailbox"
)

const (
	maxSize       = 8 << 20
	maxFolderName = 200
)

type Options struct {
	TLSConfig *tls.Config
	Timeout   time.Duration
	IdleEvery time.Duration
}

type Fetcher struct {
	tls       *tls.Config
	timeout   time.Duration
	idleEvery time.Duration
}

func New(o Options) *Fetcher {
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	if o.IdleEvery <= 0 {
		o.IdleEvery = 25 * time.Minute
	}
	return &Fetcher{tls: o.TLSConfig, timeout: o.Timeout, idleEvery: o.IdleEvery}
}

func (f *Fetcher) tlsFor(host string) *tls.Config {
	if f.tls != nil {
		c := f.tls.Clone()
		if c.ServerName == "" {
			c.ServerName = host
		}
		return c
	}
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
}

func (f *Fetcher) dial(ctx context.Context, srv mailbox.Server) (*imapclient.Client, error) {
	c, _, err := f.dialWith(ctx, srv, nil)
	return c, err
}

func (f *Fetcher) dialWith(ctx context.Context, srv mailbox.Server, handler *imapclient.UnilateralDataHandler) (*imapclient.Client, net.Conn, error) {
	if !srv.Valid() {
		return nil, nil, mailbox.ErrInvalid
	}
	d := net.Dialer{Timeout: f.timeout}
	conn, err := d.DialContext(ctx, "tcp", srv.Addr())
	if err != nil {
		return nil, nil, mailbox.ErrConnect
	}
	deadline := time.Now().Add(4 * f.timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	opts := &imapclient.Options{TLSConfig: f.tlsFor(srv.Host), UnilateralDataHandler: handler}
	var c *imapclient.Client
	switch srv.Security {
	case mailbox.SecurityTLS:
		tc := tls.Client(conn, opts.TLSConfig)
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, nil, mailbox.ErrConnect
		}
		c = imapclient.New(tc, opts)
	case mailbox.SecuritySTARTTLS:
		c, err = imapclient.NewStartTLS(conn, opts)
		if err != nil {
			_ = conn.Close()
			return nil, nil, mailbox.ErrConnect
		}
	default:
		c = imapclient.New(conn, opts)
	}
	if err := c.WaitGreeting(); err != nil {
		_ = c.Close()
		return nil, nil, mailbox.ErrConnect
	}
	return c, conn, nil
}

func (f *Fetcher) login(ctx context.Context, c *imapclient.Client, srv mailbox.Server) error {
	if err := c.Login(srv.Username, srv.Password).Wait(); err != nil {
		if ctx.Err() != nil {
			return mailbox.ErrConnect
		}
		return mailbox.ErrAuth
	}
	return nil
}

func roleOf(name string, attrs []goimap.MailboxAttr) mailbox.Role {
	if strings.EqualFold(name, "INBOX") {
		return mailbox.RoleInbox
	}
	for _, a := range attrs {
		switch a {
		case goimap.MailboxAttrSent:
			return mailbox.RoleSent
		case goimap.MailboxAttrArchive, goimap.MailboxAttrAll:
			return mailbox.RoleArchive
		case goimap.MailboxAttrTrash:
			return mailbox.RoleTrash
		case goimap.MailboxAttrJunk:
			return mailbox.RoleJunk
		case goimap.MailboxAttrDrafts:
			return mailbox.RoleDrafts
		}
	}
	leaf := strings.ToLower(name)
	if i := strings.LastIndexAny(leaf, "/."); i >= 0 {
		leaf = leaf[i+1:]
	}
	switch leaf {
	case "sent", "sent items", "sent messages", "sent mail":
		return mailbox.RoleSent
	case "archive", "archives", "all mail":
		return mailbox.RoleArchive
	case "trash", "deleted items", "deleted messages", "bin":
		return mailbox.RoleTrash
	case "junk", "spam", "junk e-mail", "junk email":
		return mailbox.RoleJunk
	case "drafts":
		return mailbox.RoleDrafts
	}
	return mailbox.RoleNone
}

func validFolder(name string) bool {
	if name == "" || len(name) > maxFolderName || !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (f *Fetcher) Folders(ctx context.Context, srv mailbox.Server) ([]mailbox.Folder, error) {
	c, err := f.dial(ctx, srv)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	defer func() { _ = c.Close() }()
	if err := f.login(ctx, c, srv); err != nil {
		return nil, err
	}
	var lo *goimap.ListOptions
	if c.Caps().Has(goimap.CapSpecialUse) {
		lo = &goimap.ListOptions{ReturnSpecialUse: true}
	}
	list, err := c.List("", "*", lo).Collect()
	if err != nil {
		return nil, mailbox.ErrProtocol
	}
	out := make([]mailbox.Folder, 0, min(len(list), mailbox.MaxFolders))
	for _, l := range list {
		if len(out) == mailbox.MaxFolders {
			break
		}
		if !validFolder(l.Mailbox) || slices.Contains(l.Attrs, goimap.MailboxAttrNoSelect) || slices.Contains(l.Attrs, goimap.MailboxAttrNonExistent) {
			continue
		}
		out = append(out, mailbox.Folder{Name: l.Mailbox, Role: roleOf(l.Mailbox, l.Attrs)})
	}
	slices.SortFunc(out, func(a, b mailbox.Folder) int {
		if (a.Role == mailbox.RoleInbox) != (b.Role == mailbox.RoleInbox) {
			if a.Role == mailbox.RoleInbox {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, logout(c)
}

func (f *Fetcher) Watch(ctx context.Context, srv mailbox.Server, folder string, changed func()) error {
	if folder == "" {
		folder = "INBOX"
	}
	bell := make(chan struct{}, 1)
	ring := func() {
		select {
		case bell <- struct{}{}:
		default:
		}
	}
	handler := &imapclient.UnilateralDataHandler{Mailbox: func(d *imapclient.UnilateralDataMailbox) {
		if d.NumMessages != nil {
			ring()
		}
	}}
	c, conn, err := f.dialWith(ctx, srv, handler)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	defer func() { _ = c.Close() }()
	if err := f.login(ctx, c, srv); err != nil {
		return err
	}
	if _, err := c.Select(folder, &goimap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return mailbox.ErrProtocol
	}
	for {
		_ = conn.SetDeadline(time.Now().Add(f.idleEvery + f.timeout))
		idle, err := c.Idle()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return mailbox.ErrProtocol
		}
		timer := time.NewTimer(f.idleEvery)
		restart := false
		for !restart {
			select {
			case <-ctx.Done():
				timer.Stop()
				_ = idle.Close()
				return ctx.Err()
			case <-bell:
				changed()
			case <-timer.C:
				restart = true
			}
		}
		if err := idle.Close(); err != nil {
			return mailbox.ErrConnect
		}
		if err := idle.Wait(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return mailbox.ErrConnect
		}
	}
}

func (f *Fetcher) Fetch(ctx context.Context, srv mailbox.Server, folder string, cur mailbox.Cursor, limit int) ([]mailbox.Fetched, mailbox.Cursor, error) {
	if limit <= 0 {
		limit = 50
	}
	if folder == "" {
		folder = "INBOX"
	}
	c, err := f.dial(ctx, srv)
	if err != nil {
		return nil, cur, err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	defer func() { _ = c.Close() }()
	if err := f.login(ctx, c, srv); err != nil {
		return nil, cur, err
	}
	sel, err := c.Select(folder, &goimap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return nil, cur, selectErr(ctx, err)
	}
	fresh := cur.UIDValidity == 0 || cur.UIDValidity != sel.UIDValidity
	next := mailbox.Cursor{UIDValidity: sel.UIDValidity, LastUID: cur.LastUID}
	if fresh {
		next.LastUID = 0
	}
	if sel.NumMessages == 0 {
		return nil, next, logout(c)
	}
	var set goimap.UIDSet
	set.AddRange(goimap.UID(next.LastUID+1), 0)
	data, err := c.UIDSearch(&goimap.SearchCriteria{UID: []goimap.UIDSet{set}}, nil).Wait()
	if err != nil {
		return nil, cur, mailbox.ErrProtocol
	}
	uids := make([]uint32, 0)
	for _, u := range data.AllUIDs() {
		if uint32(u) > next.LastUID {
			uids = append(uids, uint32(u))
		}
	}
	slices.Sort(uids)
	uids = slices.Compact(uids)
	if len(uids) == 0 {
		return nil, next, logout(c)
	}
	if fresh && len(uids) > limit {
		uids = uids[len(uids)-limit:]
	}
	if len(uids) > limit {
		uids = uids[:limit]
	}
	sizes, err := fetchSizes(c, uids)
	if err != nil {
		return nil, cur, err
	}
	var want goimap.UIDSet
	for _, u := range uids {
		if s, ok := sizes[u]; ok && s.size <= maxSize {
			want.AddNum(goimap.UID(u))
		}
	}
	out := make([]mailbox.Fetched, 0, len(uids))
	if len(want) > 0 {
		section := &goimap.FetchItemBodySection{Peek: true}
		msgs, err := c.Fetch(want, &goimap.FetchOptions{UID: true, BodySection: []*goimap.FetchItemBodySection{section}}).Collect()
		if err != nil {
			return nil, cur, mailbox.ErrProtocol
		}
		for _, m := range msgs {
			raw := m.FindBodySection(section)
			if raw == nil || len(raw) > maxSize {
				continue
			}
			out = append(out, mailbox.Fetched{UID: uint32(m.UID), Raw: raw, Seen: sizes[uint32(m.UID)].seen})
		}
	}
	slices.SortFunc(out, func(a, b mailbox.Fetched) int { return int(int64(a.UID) - int64(b.UID)) })
	next.LastUID = uids[len(uids)-1]
	return out, next, logout(c)
}

// selectErr tells a folder that is not there from a server or a connection that fails.
func selectErr(ctx context.Context, err error) error {
	var no *goimap.Error
	switch {
	case ctx.Err() != nil:
		return mailbox.ErrConnect
	case !errors.As(err, &no) || no.Type != goimap.StatusResponseTypeNo:
		return mailbox.ErrProtocol
	}
	switch no.Code {
	case "", goimap.ResponseCodeNonExistent, goimap.ResponseCodeTryCreate, goimap.ResponseCodeCannot, goimap.ResponseCodeNoPerm:
		return mailbox.ErrNoFolder
	}
	return mailbox.ErrProtocol
}

type meta struct {
	size int64
	seen bool
}

func fetchSizes(c *imapclient.Client, uids []uint32) (map[uint32]meta, error) {
	var set goimap.UIDSet
	for _, u := range uids {
		set.AddNum(goimap.UID(u))
	}
	msgs, err := c.Fetch(set, &goimap.FetchOptions{UID: true, RFC822Size: true, Flags: true}).Collect()
	if err != nil {
		return nil, mailbox.ErrProtocol
	}
	out := make(map[uint32]meta, len(msgs))
	for _, m := range msgs {
		out[uint32(m.UID)] = meta{size: m.RFC822Size, seen: slices.Contains(m.Flags, goimap.FlagSeen)}
	}
	return out, nil
}

func logout(c *imapclient.Client) error {
	_ = c.Logout().Wait()
	return nil
}
