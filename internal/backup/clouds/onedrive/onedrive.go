// Package onedrive keeps backups in OneDrive.
package onedrive

import "github.com/popcan-app/popcan/internal/backup/clouds"

func New() clouds.Provider { return clouds.Unbuilt{} }
