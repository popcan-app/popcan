package serverapps

import (
	"context"

	"github.com/popcan-app/popcan/internal/store/db"
)

func (m *Manager) History(ctx context.Context, app, before string) (ServerAppHistory, error) {
	row, err := found(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return ServerAppHistory{}, err
	}
	all, more, err := m.o.Files.History(ctx, app, before, maxVersions)
	if err != nil {
		return ServerAppHistory{}, err
	}
	plans, err := m.o.Store.Q.ServerAppPlanTrees(ctx, app)
	if err != nil {
		return ServerAppHistory{}, err
	}
	runs, ran := map[string]bool{}, map[string]bool{}
	for _, p := range plans {
		runs[p.Tree] = runs[p.Tree] || row.Plan != "" && p.Hash == row.Plan
		ran[p.Tree] = ran[p.Tree] || p.ApprovedAt > 0
	}
	out := ServerAppHistory{Versions: make([]ServerAppVersionOf, 0, len(all)), More: more}
	for i, v := range all {
		v.Newest = before == "" && i == 0
		v.Runs, v.Ran = runs[v.Tree], ran[v.Tree]
		out.Versions = append(out.Versions, v.ServerAppVersionOf)
	}
	return out, nil
}

func (m *Manager) Differences(ctx context.Context, app, from, to string) (ServerAppDiff, error) {
	then := from
	if from == VersionRuns {
		row, err := found(m.o.Store.Q.ServerAppGet(ctx, app))
		if err != nil {
			return ServerAppDiff{}, err
		}
		then = VersionNothing
		if row.Plan != "" {
			p, err := found(m.o.Store.Q.ServerAppPlanGet(ctx, db.ServerAppPlanGetParams{App: app, Hash: row.Plan}))
			if err != nil {
				return ServerAppDiff{}, err
			}
			then = p.Tree
		}
	}
	files, err := m.o.Files.Differences(ctx, app, then, to)
	if err != nil {
		return ServerAppDiff{}, err
	}
	return ServerAppDiff{From: from, To: to, Files: files}, nil
}

func (m *Manager) PutBack(ctx context.Context, app, version string, by By) (ServerAppCheck, error) {
	if version == "" {
		return ServerAppCheck{}, ErrInvalid
	}
	trees, err := m.o.Files.Newest(ctx)
	if err != nil {
		return ServerAppCheck{}, err
	}
	if trees[app] == "" {
		return ServerAppCheck{}, ErrNotFound
	}
	f, err := m.o.Files.Get(ctx, app, version)
	if err != nil {
		return ServerAppCheck{}, err
	}
	if f.Own == nil {
		f.Own = map[string]OwnFile{}
	}
	return m.putDraft(ctx, app, f, by, trees[app])
}
