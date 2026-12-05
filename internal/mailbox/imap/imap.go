package imap

import (
	"context"
	"crypto/tls"
	"net"
	"slices"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"

	"github.com/popcan-app/popcan/internal/mailbox"
)

const maxSize = 8 << 20

type Options struct {
	TLSConfig *tls.Config
	Timeout   time.Duration
}

type Fetcher struct {
	tls     *tls.Config
	timeout time.Duration
}

func New(o Options) *Fetcher {
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	return &Fetcher{tls: o.TLSConfig, timeout: o.Timeout}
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
	if !srv.Valid() {
		return nil, mailbox.ErrInvalid
	}
	d := net.Dialer{Timeout: f.timeout}
	conn, err := d.DialContext(ctx, "tcp", srv.Addr())
	if err != nil {
		return nil, mailbox.ErrConnect
	}
	deadline := time.Now().Add(4 * f.timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	opts := &imapclient.Options{TLSConfig: f.tlsFor(srv.Host)}
	var c *imapclient.Client
	switch srv.Security {
	case mailbox.SecurityTLS:
		tc := tls.Client(conn, opts.TLSConfig)
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return nil, mailbox.ErrConnect
		}
		c = imapclient.New(tc, opts)
	case mailbox.SecuritySTARTTLS:
		c, err = imapclient.NewStartTLS(conn, opts)
		if err != nil {
			_ = conn.Close()
			return nil, mailbox.ErrConnect
		}
	default:
		c = imapclient.New(conn, opts)
	}
	if err := c.WaitGreeting(); err != nil {
		_ = c.Close()
		return nil, mailbox.ErrConnect
	}
	return c, nil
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
	if err := c.Login(srv.Username, srv.Password).Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, cur, mailbox.ErrConnect
		}
		return nil, cur, mailbox.ErrAuth
	}
	sel, err := c.Select(folder, &goimap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return nil, cur, mailbox.ErrProtocol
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
