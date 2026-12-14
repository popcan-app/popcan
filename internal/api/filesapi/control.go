package filesapi

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

type Entry struct {
	Name  string `json:"name"`
	Type  string `json:"type" enum:"file,dir,link,other"`
	Size  int64  `json:"size" doc:"Bytes; 0 for directories"`
	Mtime int64  `json:"mtime" doc:"Milliseconds since the epoch"`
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
	Path  string `json:"path"`
	Type  string `json:"type" enum:"file,dir,link,other"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

type PathQuery struct {
	Path string `query:"path" required:"true" minLength:"1" maxLength:"4096" doc:"Path relative to the storage root, starting with /"`
}

type Moved struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func entries(l deviceapi.FileList) []Entry {
	out := make([]Entry, 0, len(l.Entries))
	for _, e := range l.Entries {
		out = append(out, Entry(e))
	}
	return out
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
			Path   string `query:"path" default:"/" maxLength:"4096"`
			Offset int    `query:"offset" minimum:"0" maximum:"1000000"`
			Limit  int    `query:"limit" minimum:"0" maximum:"1000" doc:"0 means the device default (500)"`
		},
		) (*struct{ Body Listing }, error) {
			dir, err := cleanPath(in.Path)
			if err != nil {
				return nil, Err(err)
			}
			key := listingKey{dir, in.Offset, in.Limit}
			l, err := h.listFiles(ctx, dir, in.Offset, in.Limit)
			if err != nil {
				if c, ok := h.cache.get(key, err); ok {
					return &struct{ Body Listing }{Body: c}, nil
				}
				return nil, Err(err)
			}
			out := Listing{Path: l.Path, Entries: entries(l), Total: l.Total, Skipped: l.Skipped}
			h.cache.put(key, out)
			return &struct{ Body Listing }{Body: out}, nil
		})

	api.Register(s, op("files-stat", http.MethodGet, "/api/v1/files/stat", "Describe one file or folder", ScopeRead),
		func(ctx context.Context, in *PathQuery) (*struct{ Body Info }, error) {
			p, err := cleanPath(in.Path)
			if err != nil {
				return nil, Err(err)
			}
			fi, err := h.statFile(ctx, p)
			if err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Info }{Body: Info(fi)}, nil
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
				Path string `json:"path" minLength:"2" maxLength:"4096"`
				Name string `json:"name" minLength:"1" maxLength:"255"`
			}
		},
		) (*struct{ Body Moved }, error) {
			from, err := cleanItem(in.Body.Path)
			if err != nil {
				return nil, Err(err)
			}
			dir, _ := deviceapi.SplitPath(from)
			to, err := deviceapi.JoinPath(dir, in.Body.Name)
			if err != nil {
				return nil, Err(errInvalidPath)
			}
			if to == from {
				return &struct{ Body Moved }{Body: Moved{From: from, To: to}}, nil
			}
			if err := h.moveFile(ctx, from, to, false); err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Moved }{Body: Moved{From: from, To: to}}, nil
		})

	api.Register(s, op("files-move", http.MethodPost, "/api/v1/files/move", "Move a file or folder to another path", ScopeWrite),
		func(ctx context.Context, in *struct {
			Body struct {
				From      string `json:"from" minLength:"2" maxLength:"4096"`
				To        string `json:"to" minLength:"2" maxLength:"4096"`
				Overwrite bool   `json:"overwrite,omitempty"`
			}
		},
		) (*struct{ Body Moved }, error) {
			from, err := cleanItem(in.Body.From)
			if err != nil {
				return nil, Err(err)
			}
			to, err := cleanItem(in.Body.To)
			if err != nil {
				return nil, Err(err)
			}
			if err := h.moveFile(ctx, from, to, in.Body.Overwrite); err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Moved }{Body: Moved{From: from, To: to}}, nil
		})

	api.Register(s, op("files-delete", http.MethodDelete, "/api/v1/files", "Delete a file, an empty folder, or a tree with recursive", ScopeWrite),
		func(ctx context.Context, in *struct {
			PathQuery
			Recursive bool `query:"recursive"`
		}) (*struct {
			Body struct {
				Path    string `json:"path"`
				Deleted bool   `json:"deleted"`
			}
		}, error,
		) {
			p, err := cleanItem(in.Path)
			if err != nil {
				return nil, Err(err)
			}
			out := &struct {
				Body struct {
					Path    string `json:"path"`
					Deleted bool   `json:"deleted"`
				}
			}{}
			out.Body.Path = p
			n, err := h.removeFile(ctx, p, in.Recursive)
			if err != nil {
				return nil, Err(err)
			}
			out.Body.Deleted = n > 0
			return out, nil
		})
}
