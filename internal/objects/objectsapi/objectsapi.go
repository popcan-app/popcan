package objectsapi

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps"
)

// CodeNotBuilt is what a part answers that is not there yet.
const CodeNotBuilt = "not-built"

func errHTTP(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, objects.ErrNotBuilt):
		return api.Coded(http.StatusNotImplemented, CodeNotBuilt, "this version of Popcan cannot do this yet")
	case errors.Is(err, objects.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, objects.ErrInvalid):
		return huma.Error422UnprocessableEntity("this cannot be used")
	case errors.Is(err, objects.ErrExists):
		return api.Coded(http.StatusConflict, "exists", "the name is taken")
	case errors.Is(err, objects.ErrCondition), errors.Is(err, objects.ErrChanged):
		return api.Coded(http.StatusConflict, "changed", "it changed meanwhile; look at it again")
	case errors.Is(err, objects.ErrUnsupported):
		return api.Coded(http.StatusConflict, "unsupported", "the storage cannot do this")
	case errors.Is(err, objects.ErrInUse):
		return api.Coded(http.StatusConflict, "in-use", "it is still in use")
	case errors.Is(err, objects.ErrState):
		return api.Coded(http.StatusConflict, "state", "this is not possible in the state it is in")
	case errors.Is(err, objects.ErrClosed):
		return api.Coded(http.StatusConflict, "closed", "the bucket is closed")
	case errors.Is(err, objects.ErrFull):
		return api.Coded(http.StatusConflict, "full", "there is no room")
	case errors.Is(err, objects.ErrDenied):
		return api.Coded(http.StatusConflict, "refused", "the storage refuses the key")
	case errors.Is(err, objects.ErrClock):
		return api.Coded(http.StatusConflict, "clock", "the clocks of the server and the storage differ too much")
	case errors.Is(err, objects.ErrUnclear):
		return api.Coded(http.StatusServiceUnavailable, "unclear", "the storage gave no answer, so it may have happened or not")
	case errors.Is(err, objects.ErrDiskAway):
		return api.Coded(http.StatusConflict, string(objects.DiskAway), "the disk is not connected")
	case errors.Is(err, objects.ErrAway):
		return api.Coded(http.StatusServiceUnavailable, "away", "the storage does not answer")
	case errors.Is(err, objects.ErrSlow):
		return api.Coded(http.StatusServiceUnavailable, "slow", "too much is going on; try again")
	case errors.Is(err, objects.ErrStorage):
		return api.Coded(http.StatusBadGateway, "storage", "the storage refused")
	}
	return api.Err(err)
}

type (
	body[T any] struct{ Body T }
	none        struct{}

	StoragePath struct {
		Storage string `path:"storage" maxLength:"40"`
	}
	BucketPath struct {
		Bucket string `path:"bucket" maxLength:"63"`
	}
	UploadPath struct {
		BucketPath
		ID string `path:"id" maxLength:"40"`
	}
)

func answer[T any](v T, err error) (*body[T], error) {
	if err != nil {
		return nil, errHTTP(err)
	}
	return &body[T]{v}, nil
}

type routes struct {
	s      *api.Server
	on     func(context.Context) bool
	recent func(context.Context) error
}

func (r routes) op(id, method, path, summary string) huma.Operation {
	return api.Switched(huma.Operation{OperationID: id, Method: method, Path: "/api/v1" + path, Summary: summary, Tags: []string{"Storage"}}, r.on)
}

// Register adds the operations whether the parts are built or not.
func Register(s *api.Server, by objects.Services, on func(context.Context) bool, recent func(context.Context) error) {
	r := routes{s, on, recent}
	n := unbuilt{}
	if by.Storages == nil {
		by.Storages = n
	}
	if by.Buckets == nil {
		by.Buckets = n
	}
	if by.Files == nil {
		by.Files = n
	}
	if by.Moves == nil {
		by.Moves = n
	}
	r.storages(by.Storages)
	r.buckets(by.Buckets)
	r.files(by.Files)
	r.moves(by.Moves)
}

func (r routes) storages(svc objects.StorageService) {
	api.Register(r.s, api.Scoped(r.op("storages-list", http.MethodGet, "/storages", "The storages apps keep their files in, how full they are and what old files moves left"), serverapps.ScopeRead),
		func(ctx context.Context, _ *none) (*body[objects.StoragesPage], error) { return answer(svc.Page(ctx)) })
	api.Register(r.s, r.op("storages-get", http.MethodGet, "/storages/{storage}", "One storage (owner only)"),
		func(ctx context.Context, in *StoragePath) (*body[objects.StorageCard], error) {
			return answer(svc.Card(ctx, in.Storage))
		})
	api.Register(r.s, r.op("storages-try", http.MethodPost, "/storages/tests", "Test an outside storage: write, change and delete small files of its own there. Answers at once (owner only)"),
		func(ctx context.Context, in *struct{ Body objects.StorageAsk }) (*body[objects.StorageTry], error) {
			return answer(svc.Try(ctx, in.Body))
		})
	type tryIn struct {
		ID string `path:"id" maxLength:"40"`
	}
	api.Register(r.s, r.op("storages-try-get", http.MethodGet, "/storages/tests/{id}", "How far a test is, or the making of a storage (owner only)"),
		func(ctx context.Context, in *tryIn) (*body[objects.StorageTry], error) {
			return answer(svc.Tried(ctx, in.ID))
		})
	api.Register(r.s, r.op("storages-try-stop", http.MethodPost, "/storages/tests/{id}/stop", "Stop it and take away what it made (owner only)"),
		func(ctx context.Context, in *tryIn) (*body[objects.StorageTry], error) {
			return answer(svc.StopTry(ctx, in.ID))
		})
	api.Register(r.s, r.op("storages-add", http.MethodPost, "/storages", "Keep an outside storage whose test passed, or make one on a server (owner only)"),
		func(ctx context.Context, in *struct{ Body objects.StorageAdd }) (*body[objects.StorageCard], error) {
			return answer(svc.Add(ctx, in.Body))
		})
	api.Register(r.s, r.op("storages-change", http.MethodPatch, "/storages/{storage}", "Rename a storage, make it the usual one or give it new keys from a test that passed, which needs a recent sign-in (owner only)"),
		func(ctx context.Context, in *struct {
			StoragePath
			Body objects.StorageChange
		},
		) (*body[objects.StorageCard], error) {
			if in.Body.Try != "" {
				if err := r.recent(ctx); err != nil {
					return nil, err
				}
			}
			return answer(svc.Change(ctx, in.Storage, in.Body))
		})
	api.Register(r.s, r.op("storages-move", http.MethodPost, "/storages/{storage}/move", "Move a storage of the owner's with all its buckets to another disk of its server. The apps go on meanwhile (owner only)"),
		func(ctx context.Context, in *struct {
			StoragePath
			Body objects.StorageTo
		},
		) (*body[objects.StorageCard], error) {
			return answer(svc.MoveStorage(ctx, in.Storage, in.Body))
		})
	api.Register(r.s, r.op("storages-remove", http.MethodDelete, "/storages/{storage}", "Forget an outside storage, or delete one on a server. 409 in-use while buckets or old files are in it (owner only, recent sign-in)"),
		func(ctx context.Context, in *StoragePath) (*none, error) {
			if err := r.recent(ctx); err != nil {
				return nil, err
			}
			return nil, errHTTP(svc.RemoveStorage(ctx, in.Storage))
		})
}

func (r routes) buckets(svc objects.BucketService) {
	api.Register(r.s, api.Scoped(r.op("buckets-list", http.MethodGet, "/buckets", "The buckets of the apps"), serverapps.ScopeRead),
		func(ctx context.Context, _ *none) (*body[[]objects.BucketCard], error) { return answer(svc.Cards(ctx)) })
	api.Register(r.s, r.op("buckets-get", http.MethodGet, "/buckets/{bucket}", "One bucket, who can open it, its backup and where it can move (owner only)"),
		func(ctx context.Context, in *BucketPath) (*body[objects.BucketDetail], error) {
			return answer(svc.Detail(ctx, in.Bucket))
		})
	api.Register(r.s, r.op("buckets-change", http.MethodPatch, "/buckets/{bucket}", "Turn its backup on or off, or say which side holds after an old backup of Popcan (owner only)"),
		func(ctx context.Context, in *struct {
			BucketPath
			Body objects.BucketChange
		},
		) (*body[objects.BucketDetail], error) {
			return answer(svc.ChangeBucket(ctx, in.Bucket, in.Body))
		})
	api.Register(r.s, r.op("buckets-remove", http.MethodDelete, "/buckets/{bucket}", "Delete a bucket no app uses with all its files (owner only, recent sign-in)"),
		func(ctx context.Context, in *BucketPath) (*none, error) {
			if err := r.recent(ctx); err != nil {
				return nil, err
			}
			return nil, errHTTP(svc.RemoveBucket(ctx, in.Bucket))
		})
}

func (r routes) moves(svc objects.MoveService) {
	at := func(id, method, path, summary string) huma.Operation {
		return r.op(id, method, "/buckets/{bucket}/move"+path, summary)
	}
	api.Register(r.s, at("bucket-move-look", http.MethodPost, "/look", "Look at what a move to another storage means. Nothing is copied (owner only)"),
		func(ctx context.Context, in *struct {
			BucketPath
			Body struct {
				To string `json:"to" minLength:"1" maxLength:"40"`
			}
		},
		) (*body[objects.BucketMove], error) {
			return answer(svc.Look(ctx, in.Bucket, in.Body.To))
		})
	api.Register(r.s, at("bucket-move-start", http.MethodPost, "/start", "Begin the move that was looked at. The app goes on meanwhile (owner only)"),
		func(ctx context.Context, in *struct {
			BucketPath
			Body struct {
				Move string `json:"move" minLength:"1" maxLength:"40"`
			}
		},
		) (*body[objects.BucketMove], error) {
			return answer(svc.Start(ctx, in.Bucket, in.Body.Move))
		})
	api.Register(r.s, at("bucket-move-get", http.MethodGet, "", "The latest move of a bucket (owner only)"),
		func(ctx context.Context, in *BucketPath) (*body[objects.BucketMove], error) {
			return answer(svc.Get(ctx, in.Bucket))
		})
	api.Register(r.s, at("bucket-move-pause", http.MethodPost, "/pause", "Stop copying for a while, or go on (owner only)"),
		func(ctx context.Context, in *struct {
			BucketPath
			Body struct {
				Paused bool `json:"paused"`
			}
		},
		) (*body[objects.BucketMove], error) {
			return answer(svc.Pause(ctx, in.Bucket, in.Body.Paused))
		})
	api.Register(r.s, at("bucket-move-now", http.MethodPost, "/now", "Switch although the app is not quiet. What it uploads in parts it has to send again (owner only)"),
		func(ctx context.Context, in *BucketPath) (*body[objects.BucketMove], error) {
			return answer(svc.Now(ctx, in.Bucket))
		})
	api.Register(r.s, at("bucket-move-stop", http.MethodPost, "/stop", "End a move before its switch and delete what was copied (owner only)"),
		func(ctx context.Context, in *BucketPath) (*body[objects.BucketMove], error) {
			return answer(svc.Stop(ctx, in.Bucket))
		})
	api.Register(r.s, at("bucket-move-back-look", http.MethodGet, "/back", "What going back means (owner only)"),
		func(ctx context.Context, in *BucketPath) (*body[objects.BucketMoveBack], error) {
			return answer(svc.LookBack(ctx, in.Bucket))
		})
	list := at("bucket-move-back-list", http.MethodGet, "/back/list", "The names of the files that going back is about, one on a line (owner only)")
	list.Responses = raw("text/plain")
	api.Register(r.s, list, func(ctx context.Context, in *BucketPath) (*huma.StreamResponse, error) {
		if _, err := svc.LookBack(ctx, in.Bucket); err != nil {
			return nil, errHTTP(err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			headers(hc, "text/plain; charset=utf-8", "files.txt")
			_ = svc.Lost(hc.Context(), in.Bucket, hc.BodyWriter())
		}}, nil
	})
	api.Register(r.s, at("bucket-move-back", http.MethodPost, "/back", "Go back to the side it was moved from, within seven days. With lossy, while the side it is on is dead, which needs a recent sign-in (owner only)"),
		func(ctx context.Context, in *struct {
			BucketPath
			Body struct {
				Lossy bool `json:"lossy,omitempty"`
			}
		},
		) (*body[objects.BucketMove], error) {
			if in.Body.Lossy {
				if err := r.recent(ctx); err != nil {
					return nil, err
				}
			}
			return answer(svc.Back(ctx, in.Bucket, in.Body.Lossy))
		})
	api.Register(r.s, at("bucket-move-clean", http.MethodPost, "/clean", "Delete the old files of a move, which ends the way back, or keep them for good (owner only)"),
		func(ctx context.Context, in *struct {
			BucketPath
			Body struct {
				Move   string `json:"move" minLength:"1" maxLength:"64"`
				Remove bool   `json:"remove"`
			}
		},
		) (*body[objects.BucketMove], error) {
			return answer(svc.Clean(ctx, in.Bucket, in.Body.Move, in.Body.Remove))
		})
}

func raw(kind string) map[string]*huma.Response {
	return map[string]*huma.Response{"200": {Description: "Raw bytes", Content: map[string]*huma.MediaType{kind: {}}}}
}

// headers let no browser show what a stranger wrote as a page.
func headers(hc huma.Context, kind, name string) {
	hc.SetHeader("Content-Type", kind)
	hc.SetHeader("X-Content-Type-Options", "nosniff")
	hc.SetHeader("Content-Security-Policy", "sandbox; default-src 'none'")
	hc.SetHeader("Cache-Control", "private, no-store")
	if d := mime.FormatMediaType("attachment", map[string]string{"filename": name}); d != "" {
		hc.SetHeader("Content-Disposition", d)
	} else {
		hc.SetHeader("Content-Disposition", "attachment")
	}
}

func (r routes) files(svc objects.FileService) {
	const bytes = "application/octet-stream"
	at := func(id, method, path, summary string) huma.Operation {
		return r.op(id, method, "/buckets/{bucket}/files"+path, summary)
	}
	upTo := func(o huma.Operation) huma.Operation {
		o.MaxBodyBytes = objects.MaxPart
		return o
	}
	api.Register(r.s, at("bucket-files-list", http.MethodGet, "", "What is in a folder of a bucket (owner only)"),
		func(ctx context.Context, in *struct {
			BucketPath
			Folder string `query:"folder" maxLength:"1024" doc:"Empty, or with a slash at the end"`
			Begins string `query:"begins" maxLength:"1024" doc:"Only names in the folder that begin with this"`
			Next   string `query:"next" maxLength:"4096" doc:"From the page before"`
			Most   int    `query:"most" minimum:"1" maximum:"1000" default:"200"`
		},
		) (*body[objects.BucketFiles], error) {
			return answer(svc.Files(ctx, in.Bucket, objects.BucketFilesAsk{Folder: in.Folder, Begins: in.Begins, Next: in.Next, Most: in.Most}))
		})
	api.Register(r.s, at("bucket-files-count", http.MethodPost, "/count", "How many files these are, and how large, before they are deleted (owner only)"),
		func(ctx context.Context, in *struct {
			BucketPath
			Body objects.BucketNames
		},
		) (*body[objects.BucketCount], error) {
			return answer(svc.Count(ctx, in.Bucket, in.Body))
		})
	get := at("bucket-files-get", http.MethodGet, "/content", "A file, always as a download (owner only)")
	get.Responses = raw(bytes)
	api.Register(r.s, get, func(ctx context.Context, in *struct {
		BucketPath
		Name  string `query:"name" required:"true" maxLength:"1024"`
		Small bool   `query:"small" doc:"A little picture of one that is a picture"`
	},
	) (*huma.StreamResponse, error) {
		f, o, err := svc.Open(ctx, in.Bucket, in.Name, in.Small)
		if err != nil {
			return nil, errHTTP(err)
		}
		return &huma.StreamResponse{Body: func(hc huma.Context) {
			defer func() { _ = f.Close() }()
			kind := bytes
			if in.Small && strings.HasPrefix(o.Type, "image/") && !strings.HasPrefix(o.Type, "image/svg") {
				kind = o.Type
			}
			headers(hc, kind, path.Base(in.Name))
			hc.SetHeader("Content-Length", strconv.FormatInt(o.Size, 10))
			_, _ = io.Copy(hc.BodyWriter(), f)
		}}, nil
	})
	api.Register(r.s, upTo(at("bucket-files-put", http.MethodPut, "/content", "Send a file of up to 16 MiB; the body is its bytes. 409 exists when one is there and over is not set (owner only)")),
		func(ctx context.Context, in *struct {
			BucketPath
			Name    string `query:"name" required:"true" maxLength:"1024"`
			Type    string `query:"type" maxLength:"200"`
			Over    bool   `query:"over"`
			RawBody []byte
		},
		) (*body[objects.BucketFile], error) {
			return answer(svc.Put(ctx, in.Bucket, objects.BucketUploadStart{Name: in.Name, Size: int64(len(in.RawBody)), Type: in.Type, Over: in.Over}, in.RawBody))
		})
	api.Register(r.s, at("bucket-files-delete", http.MethodPost, "/delete", "Delete files and whole folders. 409 state for a folder of more than 10,000 files without large (owner only)"),
		func(ctx context.Context, in *struct {
			BucketPath
			Body objects.BucketDelete
		},
		) (*body[objects.BucketDeleted], error) {
			return answer(svc.Delete(ctx, in.Bucket, in.Body))
		})

	up := func(id, method, path, summary string) huma.Operation {
		return r.op(id, method, "/buckets/{bucket}/uploads"+path, summary)
	}
	api.Register(r.s, up("bucket-upload-start", http.MethodPost, "", "Begin to send a large file (owner only)"),
		func(ctx context.Context, in *struct {
			BucketPath
			Body objects.BucketUploadStart
		},
		) (*body[objects.BucketUpload], error) {
			return answer(svc.StartUpload(ctx, in.Bucket, in.Body))
		})
	api.Register(r.s, up("bucket-upload-get", http.MethodGet, "/{id}", "How much of it is there, to go on after a break (owner only)"),
		func(ctx context.Context, in *UploadPath) (*body[objects.BucketUpload], error) {
			return answer(svc.Uploading(ctx, in.Bucket, in.ID))
		})
	api.Register(r.s, upTo(up("bucket-upload-part", http.MethodPatch, "/{id}", "Send the next part; the body is its bytes (owner only)")),
		func(ctx context.Context, in *struct {
			UploadPath
			At      int64 `query:"at" minimum:"0" doc:"Where in the file it begins; 409 changed when that is not where the last one ended"`
			RawBody []byte
		},
		) (*body[objects.BucketUpload], error) {
			return answer(svc.PutPart(ctx, in.Bucket, in.ID, in.At, in.RawBody))
		})
	api.Register(r.s, up("bucket-upload-finish", http.MethodPost, "/{id}/finish", "Make a file of what was sent (owner only)"),
		func(ctx context.Context, in *UploadPath) (*body[objects.BucketFile], error) {
			return answer(svc.FinishUpload(ctx, in.Bucket, in.ID))
		})
	api.Register(r.s, up("bucket-upload-stop", http.MethodDelete, "/{id}", "Stop sending and drop what is there (owner only)"),
		func(ctx context.Context, in *UploadPath) (*none, error) {
			return nil, errHTTP(svc.StopUpload(ctx, in.Bucket, in.ID))
		})
}
