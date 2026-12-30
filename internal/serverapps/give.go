package serverapps

import (
	"errors"
)

var (
	ErrTakesNone = errors.New("serverapps: the app takes no files")
	// ErrElsewhere: only the machine of the server can take a file for now.
	ErrElsewhere = errors.New("serverapps: the app is on another machine")
)

// ServerAppTaker is an app with a folder for new files.
type ServerAppTaker struct {
	App      string `json:"app"`
	Title    string `json:"title"`
	IconPath string `json:"iconPath,omitempty" doc:"Its icon as WebP, a path of this server"`
}

type ServerAppGiven struct {
	Name  string `json:"name"`
	Taken bool   `json:"taken"`
}
