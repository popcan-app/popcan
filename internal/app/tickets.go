package app

import "context"

// heldBack is true while a server made from a backup waits for the owner's word whether it is the main one.
func (a *App) heldBack(context.Context) bool {
	return a.machines.service != nil && a.machines.service.Asking()
}
