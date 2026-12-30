// Package google keeps backups in Google Drive.
package google

import "github.com/popcan-app/popcan/internal/backup/clouds"

func New() clouds.Provider { return clouds.Unbuilt{} }
