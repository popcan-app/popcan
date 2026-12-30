// Package shelf keeps backups of the main machine on another one, which alone decides what is deleted.
package shelf

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
)

const (
	// Stays is how long the machine keeps what the main one deleted.
	Stays = 30 * 24 * time.Hour
	// FreePart is the part of the disk that stays free, one of so many.
	FreePart = 5
)

var ErrNotBuilt = errors.New("shelf: not built yet")

// Facts are what a machine says of its shelf.
type Facts struct {
	Bytes int64 `json:"bytes"`
	// Gone is what was deleted and still lies there.
	Gone int64 `json:"gone"`
	Free int64 `json:"free"`
}

// Shelves are the ways of the main machine to the shelves of others, over the present link.
type Shelves interface {
	Facts(ctx context.Context, machine string) (Facts, error)
	Open(machine string) clouds.Drive
}

// Unbuilt stands where that is not built yet.
type Unbuilt struct{}

func (Unbuilt) Facts(context.Context, string) (Facts, error) { return Facts{}, ErrNotBuilt }
func (Unbuilt) Open(string) clouds.Drive                     { return clouds.UnbuiltDrive{} }
