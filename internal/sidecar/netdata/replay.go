package netdata

import (
	"context"
	"errors"
	"net/netip"
	"slices"

	"github.com/popcan-app/popcan/internal/mitm"
	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

const maxReplays = 4

var (
	ErrNoConfig    = errors.New("netdata: no network config yet")
	ErrReplayBusy  = errors.New("netdata: too many replays at once")
	ErrReplayAgain = errors.New("netdata: the app's traffic is not decrypted now")
)

// Replay sends a request the server took from an app's decrypted flow, as that app: through
// the exit the app's rules choose for it now, only while its traffic is still decrypted. The
// flow is returned, not emitted, so the server records it once.
func (p *Plane) Replay(ctx context.Context, req traffic.ReplayRequest) (traffic.Flow, error) {
	if req.Validate() != nil {
		return traffic.Flow{}, traffic.ErrReplayRequest
	}
	st := p.cur.Load()
	if st == nil {
		return traffic.Flow{}, ErrNoConfig
	}
	dst, err := netip.ParseAddrPort(req.Dst)
	if err != nil {
		return traffic.Flow{}, traffic.ErrReplayRequest
	}
	pkgs, _ := st.ix.Packages(req.UID)
	if !slices.Contains(pkgs, req.Package) {
		return traffic.Flow{}, traffic.ErrReplayRefused
	}
	if !p.decrypt(st, req.UID, pkgs, traffic.PinHost(req.Host, req.Dst)).Decrypt {
		return traffic.Flow{}, ErrReplayAgain
	}
	if !p.acquire(p.replays) {
		return traffic.Flow{}, ErrReplayBusy
	}
	defer func() { <-p.replays }()
	if !p.uids.take(req.UID, p.o.MaxPerUID) {
		return traffic.Flow{}, ErrReplayBusy
	}
	defer p.uids.release(req.UID)
	ctx, cancel := context.WithTimeout(ctx, traffic.ReplayTimeout)
	defer cancel()
	start := p.now()
	nc := netplan.Conn{UID: req.UID, Addr: dst.Addr().Unmap(), Host: req.Host, Time: start}
	dctx, dcancel := context.WithTimeout(ctx, p.o.Timeout)
	r, up := p.connect(dctx, st, nc, dst)
	dcancel()
	f := traffic.Flow{
		UID: req.UID, Package: req.Package, Host: req.Host, Dst: dst.String(), Decrypted: true, Replay: true,
		Exit: r.exit, Rule: r.d.Rule, Reason: reasonOf(r) + ":replay", Method: req.Method, URL: req.URL, ReqHead: req.Header, Start: start,
	}
	if up == nil {
		f.Error = "dial"
		if r.exit == routing.ExitBlock {
			f.Error = traffic.ReplayBlocked
		}
	} else {
		mitm.Replay(ctx, up, p.o.Roots, req, &f)
	}
	f.Duration = min(max(p.now().Sub(start), 0), traffic.ReplayTimeout)
	if len(f.Reason) > 64 {
		f.Reason = f.Reason[:64]
	}
	return f, nil
}
