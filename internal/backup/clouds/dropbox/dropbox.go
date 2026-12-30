// Package dropbox keeps backups in Dropbox.
package dropbox

import "github.com/popcan-app/popcan/internal/backup/clouds"

func New() clouds.Provider { return clouds.Unbuilt{} }
