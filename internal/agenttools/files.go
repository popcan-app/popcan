package agenttools

import (
	"context"
	"fmt"
	"io"
	"time"
)

// PhoneFile is a file or a folder in the phone's shared storage. Name, Path and Type come from apps and strangers.
type PhoneFile struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Folder   bool   `json:"folder,omitempty"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified,omitempty"`
	// App saved the file, in the way of Saved: print, download or saved.
	App     string `json:"app,omitempty"`
	Saved   string `json:"saved,omitempty"`
	Type    string `json:"type,omitempty"`
	SavedAt int64  `json:"savedAt,omitempty"`
	Profile int    `json:"profile,omitempty"`
}

type PhoneFolder struct {
	Path  string      `json:"path"`
	Files []PhoneFile `json:"files"`
	Total int         `json:"total"`
	Next  int         `json:"next,omitempty"`
}

// FileQuery narrows a list to an app and a kind. Before is for the files of all folders, Offset for one folder.
type FileQuery struct {
	App    string
	Kind   string
	Offset int
	Before int64
	Limit  int
}

type FileTaker struct {
	App   string `json:"app"`
	Title string `json:"title"`
}

type FileSent struct {
	App  string `json:"app"`
	Name string `json:"name"`
	// Taken says that the app took the file away within the time to wait.
	Taken bool `json:"taken"`
}

// OpenFile is the content of a file from the offset that was asked for. Total is the size of all of it.
type OpenFile struct {
	Body  io.ReadCloser
	Size  int64
	Total int64
}

// Files are the files of the phone's shared storage, in the storage of an Android profile. Nothing here overwrites.
type Files interface {
	List(ctx context.Context, profile int, folder string, q FileQuery) (PhoneFolder, error)
	Saved(ctx context.Context, q FileQuery) ([]PhoneFile, error)
	Stat(ctx context.Context, profile int, path string) (PhoneFile, error)
	Open(ctx context.Context, profile int, path string, offset, size int64) (OpenFile, error)
	Rename(ctx context.Context, profile int, path, name string) (string, error)
	Move(ctx context.Context, profile int, path, to string) (string, error)
	Remove(ctx context.Context, profile int, path string) error
	Takers(ctx context.Context) ([]FileTaker, error)
	Send(ctx context.Context, profile int, path, app string, wait time.Duration) (FileSent, error)
}

var errNoFiles = fmt.Errorf("%w: the files of the phone are not wired to the agent tools", ErrUnavailable)

func FilesOr(f Files) Files {
	if f == nil {
		return noFiles{}
	}
	return f
}

type noFiles struct{}

func (noFiles) List(context.Context, int, string, FileQuery) (PhoneFolder, error) {
	return PhoneFolder{}, errNoFiles
}
func (noFiles) Saved(context.Context, FileQuery) ([]PhoneFile, error) { return nil, errNoFiles }
func (noFiles) Stat(context.Context, int, string) (PhoneFile, error)  { return PhoneFile{}, errNoFiles }
func (noFiles) Open(context.Context, int, string, int64, int64) (OpenFile, error) {
	return OpenFile{}, errNoFiles
}
func (noFiles) Rename(context.Context, int, string, string) (string, error) { return "", errNoFiles }
func (noFiles) Move(context.Context, int, string, string) (string, error)   { return "", errNoFiles }
func (noFiles) Remove(context.Context, int, string) error                   { return errNoFiles }
func (noFiles) Takers(context.Context) ([]FileTaker, error)                 { return nil, errNoFiles }
func (noFiles) Send(context.Context, int, string, string, time.Duration) (FileSent, error) {
	return FileSent{}, errNoFiles
}
