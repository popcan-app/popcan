package app

import "github.com/popcan-app/popcan/internal/serverapps"

// appCopier keeps the copies of server apps with the other backups. Without one there are none.
func (a *App) appCopier() serverapps.Copier { return nil }
