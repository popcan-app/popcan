// Package first is the copy of Community inside the binary: what a server offers before it ever read the repository.
package first

import (
	"embed"
	"io/fs"
)

//go:embed all:community
var files embed.FS

// Packs has a folder for each pack below packs/, and none before the repository exists.
func Packs() fs.FS {
	sub, err := fs.Sub(files, "community")
	if err != nil {
		return files
	}
	return sub
}
