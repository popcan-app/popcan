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

	maxObject = 200 << 20
	maxNote   = 64 << 10
	maxNotes  = 64
	// maxAtOnce is far more than one main machine asks at the same time.
	maxAtOnce = 32
	// quiet is how long a request may move nothing.
	quiet = 2 * time.Minute
)

var errName = errors.New("shelf: this is no name for it")

// Facts are what a machine says of its shelf.
type Facts struct {
	Bytes int64 `json:"bytes"`
	// Gone is what was deleted and still lies there.
	Gone int64 `json:"gone"`
	// Free is what may still be added.
	Free int64 `json:"free"`
}

// Shelves are the ways of the main machine to the shelves of others, over the present link.
type Shelves interface {
	Facts(ctx context.Context, machine string) (Facts, error)
	Open(machine string) clouds.Drive
}
