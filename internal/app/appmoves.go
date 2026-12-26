package app

import "context"

// lineSpeed is what the line between two machines was measured with, in bits a second. Empty is this machine, and 0 a
// line that never was.
func (a *App) lineSpeed(ctx context.Context, from, to string) int64 {
	if a.machines.service == nil {
		return 0
	}
	return a.machines.service.LineSpeed(ctx, from, to)
}
