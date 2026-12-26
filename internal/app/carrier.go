package app

import "github.com/popcan-app/popcan/internal/serverapps/carry"

// carrier copies the data of an app or of the phone between two machines. Without one a move fails as not built.
func (a *App) carrier() carry.Opener { return nil }
