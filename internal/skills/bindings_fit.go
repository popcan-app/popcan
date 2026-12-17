package skills

import (
	"context"
	_ "embed"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/widgets"
)

// fitJS is the kit's own layout and measuring of widgets (scripts/widget-fit.ts).
//
//go:embed widget-fit.gen.js
var fitJS string

// fitModule is what testWidget measures with. The runner keeps it from the skill.
func fitModule() scripthost.Module {
	return scripthost.Module{
		"check": {Call: func(_ context.Context, a []any) (any, error) {
			var def widgets.Definition
			if err := intoWidget(a, 0, &def); err != nil {
				return nil, err
			}
			v, err := def.View()
			return v, toolErr(err)
		}},
		"problems": {JS: fitJS},
	}
}
