package app

import (
	"context"
	"os"
	"time"

	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/typecheck"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

// pagesTick is how often pages that could not be built when they landed are tried again.
const pagesTick = time.Hour

// wirePublicPages checks, builds and keeps the pages for visitors in the workspace (DECISIONS 283).
func (a *App) wirePublicPages(ctx context.Context, engine scripthost.Engine, packages *npmget.Service, now func() time.Time) {
	builder, _ := engine.(publicpage.Builder)
	types := typecheck.Checker{Decls: skills.Declarations}
	if a.scriptContainer {
		self, _ := os.Executable()
		wd, _ := os.Getwd()
		types.Bin, types.React = typecheck.Find(self, wd), typecheck.FindReact(self, wd)
	}
	sk := a.Agents.Skills
	sk.SetPrograms(workspace.PublicPage, publicpage.New(publicpage.Options{Q: a.Store.Q, Builder: builder, Packages: packages, Skills: sk, Types: types, Now: now, Kept: a.published.Follow, Gone: a.published.Gone}))
	if a.skillsRead == nil {
		return
	}
	a.background(ctx, func(ctx context.Context) {
		select {
		case <-ctx.Done():
			return
		case <-a.skillsRead:
		}
		t := time.NewTicker(pagesTick)
		defer t.Stop()
		for {
			if err := sk.SyncPrograms(ctx); err != nil && ctx.Err() == nil {
				a.Log.Warn("some pages for visitors are not built; they are tried again within the hour")
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	})
}
