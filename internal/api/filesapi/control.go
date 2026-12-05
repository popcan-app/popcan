package filesapi

import (
	"context"
	"net/http"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

type Entry struct {
	Name  string `json:"name"`
	Type  string `json:"type" enum:"file,dir,link,other"`
	Size  int64  `json:"size" doc:"Bytes; 0 for directories"`
	Mtime int64  `json:"mtime" doc:"Milliseconds since the epoch"`
}

type Listing struct {
	Path    string  `json:"path"`
	Entries []Entry `json:"entries"`
	Total   int     `json:"total" doc:"Entries in the folder, including ones not on this page"`
	Skipped int     `json:"skipped" doc:"Entries left out because their names are unsafe or the folder is restricted"`
}

type Info struct {
	Path  string `json:"path"`
	Type  string `json:"type" enum:"file,dir,link,other"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"`
}

type PathQuery struct {
	devicesapi.DeviceID
	Path string `query:"path" required:"true" minLength:"1" maxLength:"4096" doc:"Path relative to the shared storage root, starting with /"`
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

func (h *Handler) registerControl(s *api.Server) {
	api.Register(s, op("files-list", http.MethodGet, "/api/v1/devices/{id}/files", "List a folder of the device's shared storage", ScopeRead),
		func(ctx context.Context, in *struct {
			devicesapi.DeviceID
			Path   string `query:"path" default:"/" maxLength:"4096"`
			Offset int    `query:"offset" minimum:"0" maximum:"1000000"`
			Limit  int    `query:"limit" minimum:"0" maximum:"1000" doc:"0 means the device default (500)"`
		},
		) (*struct{ Body Listing }, error) {
			dir, err := cleanPath(in.Path)
			if err != nil {
				return nil, Err(err)
			}
			var l deviceapi.FileList
			if err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				l, err = c.Files(ctx, dir, in.Offset, in.Limit)
				return err
			}); err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Listing }{Body: Listing{Path: l.Path, Entries: entries(l), Total: l.Total, Skipped: l.Skipped}}, nil
		})

	api.Register(s, op("files-stat", http.MethodGet, "/api/v1/devices/{id}/files/stat", "Describe one file or folder", ScopeRead),
		func(ctx context.Context, in *PathQuery) (*struct{ Body Info }, error) {
			p, err := cleanPath(in.Path)
			if err != nil {
				return nil, Err(err)
			}
			var fi deviceapi.FileInfo
			if err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				fi, err = c.StatFile(ctx, p)
				return err
			}); err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Info }{Body: Info(fi)}, nil
		})

	api.Register(s, op("files-mkdir", http.MethodPost, "/api/v1/devices/{id}/files/folders", "Create a folder with its parents", ScopeWrite),
		func(ctx context.Context, in *struct {
			devicesapi.DeviceID
			Body struct {
				Path string `json:"path" minLength:"2" maxLength:"4096"`
			}
		},
		) (*struct {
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
			err = h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out.Body.Created, err = c.Mkdir(ctx, p)
				return err
			})
			if err != nil {
				return nil, Err(err)
			}
			return out, nil
		})

	api.Register(s, op("files-rename", http.MethodPost, "/api/v1/devices/{id}/files/rename", "Rename a file or folder in place; never overwrites", ScopeWrite),
		func(ctx context.Context, in *struct {
			devicesapi.DeviceID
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
			if err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error { return c.MoveFile(ctx, from, to, false) }); err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Moved }{Body: Moved{From: from, To: to}}, nil
		})

	api.Register(s, op("files-move", http.MethodPost, "/api/v1/devices/{id}/files/move", "Move a file or folder to another path on the same device", ScopeWrite),
		func(ctx context.Context, in *struct {
			devicesapi.DeviceID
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
			if err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				return c.MoveFile(ctx, from, to, in.Body.Overwrite)
			}); err != nil {
				return nil, Err(err)
			}
			return &struct{ Body Moved }{Body: Moved{From: from, To: to}}, nil
		})

	api.Register(s, op("files-delete", http.MethodDelete, "/api/v1/devices/{id}/files", "Delete a file, an empty folder, or a tree with recursive", ScopeWrite),
		func(ctx context.Context, in *struct {
			PathQuery
			Recursive bool `query:"recursive"`
		},
		) (*struct {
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
			if err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out.Body.Deleted, err = c.DeleteFile(ctx, p, in.Recursive)
				return err
			}); err != nil {
				return nil, Err(err)
			}
			return out, nil
		})
}
