package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/admin"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store"
)

var hostName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)

// PrintLink opens nothing but the database, which a running server may be using.
func PrintLink(ctx context.Context, cfg config.Config, out io.Writer, purpose string) error {
	if err := mainOnly(cfg); err != nil {
		return err
	}
	st, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	if left, err := admin.ResetUnfinished(ctx, st.Q, cfg.DataDir); err != nil {
		return err
	} else if left {
		return errEraseLeft
	}
	return printLink(ctx, auth.New(st.Q, time.Now), settings.New(st.Q, time.Now, settings.Builtin), cfg, out, purpose)
}

func (a *App) PrintLink(ctx context.Context, out io.Writer, purpose string) error {
	return printLink(ctx, a.Auth, a.Settings, a.Config, out, purpose)
}

func printLink(ctx context.Context, au *auth.Service, set *settings.Store, cfg config.Config, out io.Writer, purpose string) error {
	st, err := au.State(ctx)
	if err != nil {
		return err
	}
	if purpose == auth.PurposeSetup && st.HasOwner {
		return errors.New("the owner exists already; to set a new password run: popcan recover-link")
	}
	if purpose == auth.PurposeRecover && !st.HasOwner {
		return errors.New("there is no owner yet; to create one run: popcan setup-link")
	}
	tok, err := au.NewSetupToken(ctx, purpose, 24*time.Hour)
	if err != nil {
		return err
	}
	base := set.Get(ctx, "server.origin")
	if base == "" {
		base = localAddress(cfg.Listen, config.AddressFile, inContainer(os.Stat), routedIP)
	}
	_, err = fmt.Fprintf(out, "Open this link within 24 hours to %s:\n  %s/%s#%s\n", map[string]string{auth.PurposeSetup: "create the owner", auth.PurposeRecover: "set a new password"}[purpose], strings.TrimRight(base, "/"), purpose, tok)
	return err
}

// localAddress is where the panel opens in the home network. In a container only the machine around it knows that.
func localAddress(listen, file string, contained bool, routed func() netip.Addr) string {
	if u, ok := writtenAddress(file); ok {
		return u
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen
	}
	if ip, err := netip.ParseAddr(host); host == "" || err == nil && ip.IsUnspecified() {
		host = "localhost"
		if ip := routed(); !contained && ip.IsValid() {
			host = ip.String()
		}
	}
	return "http://" + net.JoinHostPort(host, port)
}

func writtenAddress(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, 256))
	if err != nil {
		return "", false
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(string(b)))
	if err != nil {
		return "", false
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return "", false
	}
	if _, err := netip.ParseAddr(host); err != nil && !hostName.MatchString(host) {
		return "", false
	}
	return "http://" + net.JoinHostPort(host, port), true
}

// routedIP is the address of this machine that its default route uses. It sends nothing.
func routedIP() netip.Addr {
	c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 9})
	if err != nil {
		return netip.Addr{}
	}
	defer func() { _ = c.Close() }()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr()
}
