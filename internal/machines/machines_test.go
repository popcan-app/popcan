package machines

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/settings"
)

func TestTheSwitchIsOffAndTheOwners(t *testing.T) {
	i := slices.IndexFunc(settings.Builtin, func(d settings.Def) bool { return d.Key == Setting })
	if i < 0 {
		t.Fatal("there is no such setting")
	}
	if d := settings.Builtin[i]; d.Kind != settings.Bool || d.Default != "false" || !d.Owner || d.Fresh == nil || !d.Fresh("true") || d.Fresh("false") {
		t.Fatalf("%+v", d)
	}
}
