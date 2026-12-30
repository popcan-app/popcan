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
	byTree := map[string]db.ServerAppPlanTreesRow{}
	for _, p := range plans {
		byTree[p.Tree] = p
	}
	out := ServerAppHistory{Versions: make([]ServerAppVersionOf, 0, len(all)), More: more}
	for i, v := range all {
		p, ok := byTree[v.Tree]
		v.Newest = before == "" && i == 0
		v.Runs = ok && row.Plan != "" && p.Hash == row.Plan
		v.Ran = ok && p.ApprovedAt > 0
		out.Versions = append(out.Versions, v.ServerAppVersionOf)
	}
	return out, nil
}

func (m *Manager) Differences(ctx context.Context, app, from, to string) (ServerAppDiff, error) {
	files, err := m.o.Files.Differences(ctx, app, from, to)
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
