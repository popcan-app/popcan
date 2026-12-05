package contacts

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/vcard"
)

const tag = "Contacts"

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity("a contact needs a name")
	case errors.Is(err, ErrFull):
		return huma.Error422UnprocessableEntity("the address book is full")
	case errors.Is(err, vcard.ErrEmpty):
		return huma.Error422UnprocessableEntity("no contacts in the file")
	case errors.Is(err, vcard.ErrTooLarge):
		return huma.Error422UnprocessableEntity("the file is over the import limits")
	case errors.Is(err, ErrUnavailable):
		return huma.Error503ServiceUnavailable("device sync is not available yet")
	}
	return api.Err(err)
}

func op(id, method, path, summary, scope string) huma.Operation {
	return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}}, scope)
}

type idIn struct {
	ID string `path:"id" maxLength:"40"`
}

func Register(s *api.Server, svc *Service) {
	api.Register(s, op("contacts-list", http.MethodGet, "/api/v1/contacts", "List contacts by name", "contacts.read"),
		func(ctx context.Context, in *struct {
			Q         string `query:"q" maxLength:"100"`
			Favorites bool   `query:"favorites"`
			Cursor    string `query:"cursor" maxLength:"2800"`
			Limit     int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body ContactListResult }, error) {
			r, err := svc.List(ctx, in.Q, in.Favorites, in.Cursor, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactListResult }{Body: r}, nil
		})
	api.Register(s, op("contacts-get", http.MethodGet, "/api/v1/contacts/{id}", "Get a contact", "contacts.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body ContactItem }, error) {
			it, err := svc.Get(ctx, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactItem }{Body: it}, nil
		})
	api.Register(s, op("contacts-create", http.MethodPost, "/api/v1/contacts", "Create a contact", "contacts.write"),
		func(ctx context.Context, in *struct{ Body ContactInput }) (*struct{ Body ContactItem }, error) {
			it, err := svc.Create(ctx, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactItem }{Body: it}, nil
		})
	api.Register(s, op("contacts-update", http.MethodPut, "/api/v1/contacts/{id}", "Change a contact", "contacts.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body ContactInput
		},
		) (*struct{ Body ContactItem }, error) {
			it, err := svc.Update(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactItem }{Body: it}, nil
		})
	api.Register(s, op("contacts-delete", http.MethodDelete, "/api/v1/contacts/{id}", "Delete a contact", "contacts.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.Delete(ctx, in.ID))
		})
	importOp := op("contacts-import", http.MethodPost, "/api/v1/contacts-import", "Import a vCard file", "contacts.write")
	importOp.MaxBodyBytes = 3 << 20
	api.Register(s, importOp,
		func(ctx context.Context, in *struct {
			Body struct {
				VCF string `json:"vcf" maxLength:"2097152"`
			}
		},
		) (*struct{ Body ContactImportResult }, error) {
			r, err := svc.Import(ctx, []byte(in.Body.VCF))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactImportResult }{Body: r}, nil
		})
	api.Register(s, op("contacts-export", http.MethodGet, "/api/v1/contacts-export", "Download every contact as a vCard file", "contacts.read"),
		func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
			b, err := svc.Export(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				hc.SetHeader("Content-Type", "text/vcard; charset=utf-8")
				hc.SetHeader("Content-Length", strconv.Itoa(len(b)))
				hc.SetHeader("Content-Disposition", `attachment; filename="contacts.vcf"`)
				_, _ = hc.BodyWriter().Write(b)
			}}, nil
		})
	api.Register(s, op("contacts-devices", http.MethodGet, "/api/v1/contacts-devices", "Devices whose address books are synced, with counts", "contacts.read"),
		func(ctx context.Context, _ *struct{}) (*struct {
			Body struct {
				Available bool            `json:"available"`
				Devices   []ContactDevice `json:"devices"`
			}
		}, error,
		) {
			d, err := svc.Devices(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			o := &struct {
				Body struct {
					Available bool            `json:"available"`
					Devices   []ContactDevice `json:"devices"`
				}
			}{}
			o.Body.Available, o.Body.Devices = svc.sync != nil, d
			return o, nil
		})
	api.Register(s, op("contacts-sync", http.MethodPost, "/api/v1/contacts-sync", "Pull address books from devices now", "contacts.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body ContactSyncResult }, error) {
			r, err := svc.SyncNow(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactSyncResult }{Body: r}, nil
		})
	api.Register(s, op("contacts-push", http.MethodPost, "/api/v1/contacts/{id}/push", "Add a contact to a device's address book", "contacts.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Device string `json:"device" maxLength:"100"`
			}
		},
		) (*struct{}, error) {
			return &struct{}{}, apiErr(svc.PushToDevice(ctx, in.ID, in.Body.Device))
		})
}
