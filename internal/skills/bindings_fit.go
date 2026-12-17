package skills

import (
	"context"
	_ "embed"
	"encoding/json"

	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/widgets"
)

// fitJS is the kit's own layout and measuring of widgets (scripts/widget-fit.ts).
//
//go:embed widget-fit.gen.js
var fitJS string

// fitModule is what testWidget and testPage check with. The runner keeps it from the skill.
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
		"page": {Call: func(_ context.Context, a []any) (any, error) {
			if len(a) == 0 {
				return nil, errArgs
			}
			raw, err := json.Marshal(a[0])
			if err != nil {
				return nil, errArgs
			}
			p, _, err := pagedef.Decode(raw, "")
			if err != nil {
				return nil, toolErr(err)
			}
			shown, _, err := p.Show("", nil)
			return shown, toolErr(err)
		}},
		"problems": {JS: fitJS},
	}
}
