package sidecar

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/netplan"
	"github.com/popcan-app/popcan/internal/sidecar/netdata"
)

const (
	DefaultListen    = ":7300"
	DefaultTokenFile = "/run/popcan/token"
)

var ErrToken = errors.New("sidecar: token file missing or too short")

type Config struct {
	Listen    string
	TokenFile string
	Net       netplan.Listeners
}

func ParseFlags(args []string, stderr io.Writer) (Config, error) {
	fs := flag.NewFlagSet("sidecar", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfg := Config{Net: netplan.Listeners{TCP: netplan.PortTCP, DNS: netplan.PortDNS, RouteDNS: netplan.PortRouteDNS, Mitm: netplan.PortMitm}}
	fs.StringVar(&cfg.Listen, "listen", DefaultListen, "address to serve the sidecar API on")
	fs.StringVar(&cfg.TokenFile, "token-file", DefaultTokenFile, "file holding the bearer token")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func ReadToken(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", ErrToken
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return "", ErrToken
	}
	tok := strings.TrimSpace(string(b))
	if len(tok) < MinTokenLen {
		return "", ErrToken
	}
	return tok, nil
}

func Run(ctx context.Context, cfg Config, d Dialer, log *slog.Logger) error {
	tok, err := ReadToken(cfg.TokenFile)
	if err != nil {
		return err
	}
	limitRuntime()
	s := &Server{Token: tok, Dialer: d, Log: log}
	plane := netdata.New(netdata.Options{Emit: s.Emit, Log: log, Listen: cfg.Net})
	defer plane.Close()
	s.Net = plane
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Listen)
	if err != nil {
		return err
	}
	log.Info("sidecar listening", "addr", ln.Addr().String())
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(sctx)
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
