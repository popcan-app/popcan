package filesapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/savedfiles"
	"github.com/popcan-app/popcan/internal/serverapps"
)

type Entry struct {
	Name  string `json:"name"`
	Type  string `json:"type" enum:"file,dir,link,other"`
	Size  int64  `json:"size" doc:"Bytes; 0 for directories"`
	Mtime int64  `json:"mtime" doc:"Milliseconds since the epoch"`
	// Saved is there for a file an app saved or printed.
	Saved *Source `json:"saved,omitempty"`
}

// Source is where a file came from. It stays with the file when Popcan renames or moves it.
type Source struct {
	App     string `json:"app" doc:"The app that saved it; empty when the phone could not tell"`
	Profile int    `json:"profile" doc:"The Android profile of the app"`
	Kind    string `json:"kind" enum:"print,download,saved"`
	Type    string `json:"type" doc:"Its MIME type as the app said it; empty when it said none"`
	At      int64  `json:"at" doc:"When it was saved, milliseconds since the epoch"`
}

type Listing struct {
	Path     string  `json:"path"`
	Entries  []Entry `json:"entries"`
	Total    int     `json:"total" doc:"Entries in the folder, including ones not on this page"`
	Skipped  int     `json:"skipped" doc:"Entries left out because their names are unsafe or the folder is restricted"`
	Cached   bool    `json:"cached,omitempty" doc:"The phone is not running; this is the last listing the server saw"`
	CachedAt int64   `json:"cachedAt,omitempty" doc:"When the cached listing was taken, milliseconds since the epoch"`
}

type Info struct {
	Path  string  `json:"path"`
	Type  string  `json:"type" enum:"file,dir,link,other"`
	Size  int64   `json:"size"`
	Mtime int64   `json:"mtime"`
	Saved *Source `json:"saved,omitempty"`
}

type PathQuery struct {
	Path string `query:"path" required:"true" minLength:"1" maxLength:"4096" doc:"Path relative to the storage root, starting with /"`
}

type ProfileQuery struct {
	Profile int `query:"profile" minimum:"0" maximum:"999" doc:"The Android profile whose storage is meant; 0 is the main one"`
}

type Moved struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type SavedList struct {
	Files []savedfiles.File `json:"files" doc:"The newest first. A file an app deleted since may still be here"`
	Apps  []savedfiles.App  `json:"apps" doc:"Every app that has files, the one with most first"`
	Next  int64             `json:"next,omitempty" doc:"Pass it as before for older ones; absent at the end"`
}

type SendRequest struct {
	Path        string `json:"path" minLength:"2" maxLength:"4096"`
	App         string `json:"app" minLength:"1" maxLength:"40" doc:"An app of files-takers"`
	Profile     int    `json:"profile,omitempty" minimum:"0" maximum:"999" doc:"The Android profile whose storage is meant"`
	WaitSeconds int    `json:"waitSeconds,omitempty" minimum:"0" maximum:"120" doc:"Wait until the app took it out of its folder"`
}

type Sent struct {
	Path  string `json:"path"`
	App   string `json:"app"`
	Name  string `json:"name" doc:"Its name in the folder of the app; another one when the name was taken there"`
	Taken bool   `json:"taken" doc:"The app took it within the time to wait. An app that leaves files in its folder never does"`
}

type Usage struct {
	Known bool  `json:"known" doc:"False when the phone cannot tell its usage"`
	Used  int64 `json:"used"`
	Total int64 `json:"total" doc:"0 when unknown"`
}

func (h *Handler) registerControl(s *api.Server) {
	api.Register(s, op("files-usage", http.MethodGet, "/api/v1/files/usage", "How much of the phone's storage is used", ScopeRead),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Usage }, error) {
			u, err := h.usage(ctx)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Usage }{Body: u}, nil
		})

	api.Register(s, op("files-list", http.MethodGet, "/api/v1/files", "List a folder of the phone's storage", ScopeRead),
		func(ctx context.Context, in *struct {
			ProfileQuery
			Path   string `query:"path" default:"/" maxLength:"4096"`
			Offset int    `query:"offset" minimum:"0" maximum:"1000000"`
			Limit  int    `query:"limit" minimum:"0" maximum:"1000" doc:"0 means the device default (500)"`
			App    string `query:"app" maxLength:"259" doc:"Only files this app saved: a package, or package@profile"`
			Kind   string `query:"kind" enum:",print,download,saved" doc:"Only files that came this way"`
		},
		) (*struct{ Body Listing }, error) {
			dir, err := cleanPath(in.Path)
			if err != nil {
				return nil, Err(err)
			}
			ctx = InProfile(ctx, in.Profile)
			key := listingKey{dir, in.App, in.Kind, in.Offset, in.Limit, in.Profile}
			out, err := h.List(ctx, dir, in.Offset, in.Limit, in.App, in.Kind)
			if err != nil {
				if c, ok := h.cache.get(key, err); ok {
					return &struct{ Body Listing }{Body: c}, nil
				}
				return nil, Err(err)
			}
			h.cache.put(key, out)
			return &struct{ Body Listing }{Body: out}, nil
		})

	api.Register(s, op("files-stat", http.MethodGet, "/api/v1/files/stat", "Describe one file or folder", ScopeRead),
		func(ctx context.Context, in *struct {
			PathQuery
			ProfileQuery
		},
		) (*struct{ Body Info }, error) {
			fi, err := h.Stat(InProfile(ctx, in.Profile), in.Path)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Info }{Body: fi}, nil
		})

	api.Register(s, op("files-mkdir", http.MethodPost, "/api/v1/files/folders", "Create a folder with its parents", ScopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				Path string `json:"path" minLength:"2" maxLength:"4096"`
			}
		}) (*struct {
			Body struct {
				Path    string `json:"path"`
				Created bool   `json:"created"`
			}
		}, error,
		) {
			p, err := cleanItem(in.Body.Path)
			if err != nil {
				return nil, Err(err)
			}
			out := &struct {
				Body struct {
					Path    string `json:"path"`
					Created bool   `json:"created"`
				}
			}{}
			out.Body.Path = p
			if out.Body.Created, err = h.mkdir(ctx, p); err != nil {
				return nil, Err(err)
			}
			return out, nil
		})

	api.Register(s, op("files-rename", http.MethodPost, "/api/v1/files/rename", "Rename a file or folder in place; never overwrites", ScopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				Path    string `json:"path" minLength:"2" maxLength:"4096"`
				Name    string `json:"name" minLength:"1" maxLength:"255"`
				Profile int    `json:"profile,omitempty" minimum:"0" maximum:"999" doc:"The Android profile whose storage is meant"`
			}
		},
		) (*struct{ Body Moved }, error) {
			m, err := h.Rename(InProfile(ctx, in.Body.Profile), in.Body.Path, in.Body.Name)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Moved }{Body: m}, nil
		})

	api.Register(s, op("files-move", http.MethodPost, "/api/v1/files/move", "Move a file or folder to another path", ScopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				From      string `json:"from" minLength:"2" maxLength:"4096"`
				To        string `json:"to" minLength:"2" maxLength:"4096"`
				Overwrite bool   `json:"overwrite,omitempty"`
				Profile   int    `json:"profile,omitempty" minimum:"0" maximum:"999" doc:"The Android profile whose storage is meant"`
			}
		},
		) (*struct{ Body Moved }, error) {
			m, err := h.Move(InProfile(ctx, in.Body.Profile), in.Body.From, in.Body.To, in.Body.Overwrite)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Moved }{Body: m}, nil
		})

	api.Register(s, op("files-delete", http.MethodDelete, "/api/v1/files", "Delete a file, an empty folder, or a tree with recursive", ScopeWrite),
		func(ctx context.Context, in *struct {
			PathQuery
			ProfileQuery
			Recursive bool `query:"recursive"`
		}) (*struct {
			Body struct {
				Path    string `json:"path"`
				Deleted bool   `json:"deleted"`
			}
		}, error,
		) {
			p, gone, err := h.Remove(InProfile(ctx, in.Profile), in.Path, in.Recursive)
			if err != nil {
				return nil, Err(err)
			}
			out := &struct {
				Body struct {
					Path    string `json:"path"`
					Deleted bool   `json:"deleted"`
				}
			}{}
			out.Body.Path, out.Body.Deleted = p, gone
			return out, nil
		})
}

func (h *Handler) registerSaved(s *api.Server) {
	api.Register(s, op("files-saved", http.MethodGet, "/api/v1/files/saved", "Files that apps saved, downloaded or printed, in all folders", ScopeRead),
		func(ctx context.Context, in *struct {
			App    string `query:"app" maxLength:"259" doc:"A package, or package@profile"`
			Kind   string `query:"kind" enum:",print,download,saved"`
			Before int64  `query:"before" minimum:"0" doc:"Only older ones, milliseconds since the epoch"`
			Limit  int    `query:"limit" minimum:"1" maximum:"500" default:"100"`
		},
		) (*struct{ Body SavedList }, error) {
			l, err := h.Saved(ctx, savedfiles.Query{App: in.App, Kind: in.Kind, Before: in.Before, Limit: in.Limit})
			if err != nil {
				return nil, Err(err)
			}
			out := SavedList{Files: l, Apps: []savedfiles.App{}}
			if len(l) == in.Limit {
				out.Next = l[len(l)-1].At
			}
			if h.o.Saved != nil {
				if out.Apps, err = h.o.Saved.Apps(ctx); err != nil {
					return nil, Err(err)
				}
			}
			return &struct{ Body SavedList }{Body: out}, nil
		})

	api.Register(s, op("files-takers", http.MethodGet, "/api/v1/files/takers", "Apps on the server that take new files", ScopeRead),
		func(ctx context.Context, _ *struct{}) (*struct {
			Body []serverapps.ServerAppTaker
		}, error,
		) {
			l, err := h.Takers(ctx)
			if err != nil {
				return nil, SendErr(err)
			}
			return &struct {
				Body []serverapps.ServerAppTaker
			}{Body: l}, nil
		})

	api.Register(s, op("files-send", http.MethodPost, "/api/v1/files/send", "Give a copy of a file to an app on the server", ScopeWrite),
		func(ctx context.Context, in *struct{ Body SendRequest }) (*struct{ Body Sent }, error) {
			out, err := h.Send(InProfile(ctx, in.Body.Profile), in.Body.Path, in.Body.App, time.Duration(in.Body.WaitSeconds)*time.Second)
			if err != nil {
				return nil, SendErr(err)
			}
			return &struct{ Body Sent }{Body: out}, nil
		})
}

// SendErr is Err for what sending a file to a server app answers.
func SendErr(err error) error {
	if se, ok := errors.AsType[huma.StatusError](serverapps.HTTPError(err)); ok && se.GetStatus() != http.StatusInternalServerError {
		return se
	}
	return Err(err)
}
