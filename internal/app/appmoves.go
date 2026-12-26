package app

import "context"

// lineSpeed is what the line between two machines was measured with, in bits a second. Empty is this machine, and 0 a
// line that never was.
func (a *App) lineSpeed(context.Context, string, string) int64 { return 0 }
