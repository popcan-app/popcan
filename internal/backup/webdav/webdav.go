// Package webdav keeps backups on a WebDAV server such as Nextcloud.
package webdav

import (
	"net/http"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/engine"
)

// Server is what the owner typed. Folder is below the address.
type Server struct {
	Address  string
	User     string
	Password engine.Secret
	Folder   string
}

func Open(Server, *http.Client) clouds.Drive { return clouds.UnbuiltDrive{} }
