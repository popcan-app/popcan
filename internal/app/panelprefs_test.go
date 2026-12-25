package app

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/settings"
)

func TestThePanelGetsOnlySettingsThatExist(t *testing.T) {
	t.Parallel()
	for _, k := range panelPrefs {
		if !slices.ContainsFunc(settings.Builtin, func(d settings.Def) bool { return d.Key == k && !d.Secret }) {
			t.Errorf("%s is no setting the panel may read", k)
		}
	}
	for _, k := range []string{"agents.work", "panel.pinned", "panel.openOn", "appearance.sidebarWidth", "backups.savedKey", "develop.side", "develop.sideWidth"} {
		if !slices.Contains(panelPrefs, k) {
			t.Errorf("the panel does not get %s", k)
		}
	}
}
