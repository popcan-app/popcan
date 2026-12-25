package backup

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/filesapi"
)

func registerMove(s *api.Server, own Own, recent func(context.Context) error) {
	const path = "/api/v1/backups-move"
	route(s, op("backups-move-get", http.MethodGet, path, "How far the file for another server is", "backups.read"), func(context.Context) error { return nil },
		func(ctx context.Context, _ *none) (*ownBody[BackupMove], error) { return answer(own.Move(ctx)) })
	route(s, op("backups-move-start", http.MethodPost, path, "Make one file of a backup for another server, in the background; without the backup key nobody can open it (owner session signed in recently)", "backups.write"), recent,
		func(ctx context.Context, in *struct {
			Body struct {
				Backup string `json:"backup,omitempty" maxLength:"40" doc:"Absent for the newest, which is made first when it is older than an hour"`
				Phone  bool   `json:"phone,omitempty" doc:"The phone too. It is off while its newest backup is made, unless that is younger than an hour"`
			}
		},
		) (*ownBody[BackupMove], error) {
			return answer(own.StartMove(ctx, in.Body.Backup, in.Body.Phone))
		})
	route(s, op("backups-move-drop", http.MethodDelete, path, "Delete the file for another server, or stop making it (owner session)", "backups.write"), api.OwnerOnly,
		func(ctx context.Context, _ *none) (*none, error) { return &none{}, ownErr(own.DropMove(ctx)) })

	dl := op("backups-move-download", http.MethodGet, path+"/{id}/file", "Download the file for another server; ranges are answered, so that a download can go on after a line broke (owner session)", "backups.read")
	dl.Parameters = []*huma.Param{{Name: "id", In: "path", Required: true, Schema: &huma.Schema{Type: "string", MaxLength: new(40)}}}
	dl.Responses = map[string]*huma.Response{"200": {Description: "A tar of the areas", Content: map[string]*huma.MediaType{"application/octet-stream": {}}}}
	s.API.OpenAPI().AddOperation(&dl)
	s.Mux.Handle("GET "+path+"/{id}/file", s.Raw("", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f, err := own.OpenMove(id)
		if err != nil {
			http.Error(w, "this file is no longer here", http.StatusNotFound)
			return
		}
		defer f.Close()
		h := w.Header()
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", filesapi.Attachment(f.Name))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("ETag", `"`+id+`"`)
		http.ServeContent(w, r, "", time.Time{}, f)
	}))
}
