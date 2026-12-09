package app

import (
	"context"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/appdataapi"
	"github.com/popcan-app/popcan/internal/appdata"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (a *App) wireAppData() {
	q := a.Store.Q
	st := appdata.New(appdata.Options{
		Dir: filepath.Join(a.Config.DataDir, "appdata"),
		Log: a.Log,
		Audit: func(ctx context.Context, action, target, detail string) {
			actor := "system"
			if p, ok := api.PrincipalFrom(ctx); ok {
				actor = p.Kind
				if p.TokenID != "" {
					actor += ":" + p.TokenID
				}
			}
			_ = q.AddAudit(context.WithoutCancel(ctx), db.AddAuditParams{At: time.Now().Unix(), Actor: actor, Action: action, Target: target, Detail: detail})
		},
	})
	forgetCopiesOnDelete(a.Fleet, st)
	appdataapi.Register(a.API, a.Fleet, st, appdataapi.Options{Log: a.Log})
	appdataapi.Register(a.Node.API, a.Fleet, st, appdataapi.Options{Log: a.Log})
}

func forgetCopiesOnDelete(m *fleet.Manager, st *appdata.Store) {
	m.OnDelete(func(_ context.Context, id string) { _ = st.Forget(id) })
}
