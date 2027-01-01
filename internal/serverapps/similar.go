package serverapps

import (
	"context"
	"slices"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

// ServerAppSimilar is another app of the shop that does the same job.
type ServerAppSimilar struct {
	Pack     string `json:"pack"`
	Title    string `json:"title"`
	IconPath string `json:"iconPath,omitempty"`
	Text     string `json:"text,omitempty" doc:"How the app asked about differs from this one, in the words of its own pack; absent when that says nothing"`
	Here     bool   `json:"here" doc:"It is installed"`
	Checked  bool   `json:"checked" doc:"Popcan checked it. Any other is from a source the owner added"`
}

// similarTo has the apps Popcan checked before those of strangers, who can name any app.
func (m *Manager) similarTo(ctx context.Context, a shelf.App) ([]ServerAppSimilar, error) {
	out, apps := []ServerAppSimilar{}, m.packApps(ctx)
	slices.SortStableFunc(apps, func(a, b PackApp) int {
		switch {
		case a.Trusted == b.Trusted:
			return 0
		case a.Trusted:
			return -1
		}
		return 1
	})
	all := []packfile.Header{}
	for _, k := range apps {
		all = append(all, packfile.Header{ID: k.App.Name, Similar: k.App.Similar})
	}
	for _, x := range packfile.Alternatives(packfile.Header{ID: a.Name, Similar: a.Similar}, all) {
		k := apps[slices.IndexFunc(apps, func(k PackApp) bool { return k.App.Name == x.ID })]
		here, _, err := m.here(ctx, x.ID)
		if err != nil {
			return out, err
		}
		out = append(out, ServerAppSimilar{Pack: k.Pack, Title: k.App.Title, IconPath: m.iconPath(ctx, x.ID), Text: x.Text, Here: here, Checked: k.Trusted})
	}
	return out, nil
}
