package toolbox

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

var errClientButton = errors.New("toolbox: an API client asked for this, so a button may not run a function that pays, sends, deletes or signs in")

// buttons checks the functions behind what an API client's chat puts before the owner. A press runs with the owner's
// rights and automatic approvals, so a function has to be one the client may use and free of risk.
func (d Deps) buttons(ctx context.Context, c Caller, refs []string) error {
	if c.Client == "" {
		return nil
	}
	for _, ref := range refs {
		if ref == "" || ref == widgetdef.ActionAnswer || widgetdef.IsOpen(ref) || widgetdef.IsState(ref) || widgetdef.ValidRun(ref) {
			continue
		}
		slug, fn, err := skills.ParseRef(ref)
		if err != nil || d.Skills == nil {
			return ErrArgs
		}
		if !c.can("skills.run") {
			return ErrDenied
		}
		g, err := d.Skills.Authorize(ctx, c.Skills(), slug, fn)
		if err != nil {
			return err
		}
		if len(g.Function.Risk) > 0 {
			return errClientButton
		}
	}
	return nil
}
