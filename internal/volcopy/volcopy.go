package volcopy

import "errors"

var (
	ErrUnsupported = errors.New("volcopy: needs linux")
	ErrPath        = errors.New("volcopy: source and destination must be distinct absolute directories")
)

type Stats struct {
	Dirs        int   `json:"dirs"`
	Files       int   `json:"files"`
	Links       int   `json:"links"`
	Symlinks    int   `json:"symlinks"`
	Special     int   `json:"special"`
	Skipped     int   `json:"skipped"`
	XattrErrors int   `json:"xattrErrors"`
	Bytes       int64 `json:"bytes"`
}
