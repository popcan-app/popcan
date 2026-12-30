// Package rest speaks the protocol of restic's REST server in front of whatever keeps files.
package rest

import (
	"context"
	"io"
)

// Host and Port are what a run asks for. No name server knows the host and no port is open: the connection of a run ends in
// this process.
const (
	Host = "cloud.popcan.invalid"
	Port = 8000
)

// File is one object of an area. Name is its path below the area, such as data/0a/0a12.
type File struct {
	Name string
	Size int64
}

// Files are the objects of one area. Errors are those of engine; ErrNotFound is an object that is not there.
// Implementations are safe for concurrent use and wait out the limits of their cloud themselves.
type Files interface {
	// List answers what is in a folder of the area, for data in all of its folders.
	List(ctx context.Context, folder string) ([]File, error)
	Stat(ctx context.Context, name string) (File, error)
	// Open answers exactly length bytes from offset on, all that follow for a length of 0.
	Open(ctx context.Context, name string, offset, length int64) (io.ReadCloser, error)
	// Put keeps an object whole or not at all. What is there already stays, and is no error with the same size.
	Put(ctx context.Context, name string, size int64, from io.Reader) error
	// Remove is no error for an object that is gone.
	Remove(ctx context.Context, name string) error
}
