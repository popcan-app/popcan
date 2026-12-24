package app

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store"
)

// PrintLink opens nothing but the database, which a running server may be using.
func PrintLink(ctx context.Context, cfg config.Config, out io.Writer, purpose string) error {
	st, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	return printLink(ctx, auth.New(st.Q, time.Now), settings.New(st.Q, time.Now, settings.Builtin), cfg.Listen, out, purpose)
}

func (a *App) PrintLink(ctx context.Context, out io.Writer, purpose string) error {
	return printLink(ctx, a.Auth, a.Settings, a.Config.Listen, out, purpose)
}

func printLink(ctx context.Context, au *auth.Service, set *settings.Store, listen string, out io.Writer, purpose string) error {
	tok, err := au.NewSetupToken(ctx, purpose, 24*time.Hour)
	if err != nil {
		return err
	}
	base := set.Get(ctx, "server.origin")
	if base == "" {
		host := listen
		if strings.HasPrefix(host, ":") {
			host = "localhost" + host
		}
		base = "http://" + host
	}
	_, err = fmt.Fprintf(out, "Open this link within 24 hours to %s:\n  %s/%s#%s\n", map[string]string{auth.PurposeSetup: "create the owner", auth.PurposeRecover: "set a new password"}[purpose], strings.TrimRight(base, "/"), purpose, tok)
	return err
}
