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
	case errors.Is(err, ErrForbidden):
		return huma.Error403Forbidden("contacts are not shared with this caller")
	}
	return api.Err(err)
}

func caller(ctx context.Context) (string, string) {
	p, _ := api.PrincipalFrom(ctx)
	if p.Kind == KindOwner {
		return KindOwner, ""
	}
	return KindToken, p.TokenID
}

func ownerOnly(ctx context.Context) error {
	if k, _ := caller(ctx); k != KindOwner {
		return huma.Error403Forbidden("only the owner can do this")
	}
	return nil
}

func (s *Service) scope(ctx context.Context) (Scope, string, string) {
	kind, actor := caller(ctx)
	return s.ScopeFor(ctx, kind), kind, actor
}

func (s *Service) reachable(ctx context.Context, id string) error {
	sc, kind, _ := s.scope(ctx)
	if kind == KindOwner {
		return nil
	}
	_, err := s.GetIn(ctx, sc, id)
	return err
}

func (s *Service) audited(ctx context.Context, kind, actor, action, target string, count int) {
	if kind != KindOwner {
		s.Audit(ctx, kind, actor, action, target, count)
	}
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
			sc, kind, actor := svc.scope(ctx)
			r, err := svc.ListIn(ctx, sc, in.Q, in.Favorites, in.Cursor, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			svc.audited(ctx, kind, actor, "read.list", "", len(r.Items))
			return &struct{ Body ContactListResult }{Body: r}, nil
		})
	api.Register(s, op("contacts-get", http.MethodGet, "/api/v1/contacts/{id}", "Get a contact", "contacts.read"),
		func(ctx context.Context, in *idIn) (*struct{ Body ContactItem }, error) {
			sc, kind, actor := svc.scope(ctx)
			it, err := svc.GetIn(ctx, sc, in.ID)
			if err != nil {
				return nil, apiErr(err)
			}
			svc.audited(ctx, kind, actor, "read.get", it.ID, 1)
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
			if err := svc.reachable(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			it, err := svc.Update(ctx, in.ID, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactItem }{Body: it}, nil
		})
	api.Register(s, op("contacts-delete", http.MethodDelete, "/api/v1/contacts/{id}", "Delete a contact", "contacts.write"),
		func(ctx context.Context, in *idIn) (*struct{}, error) {
			if err := svc.reachable(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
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
			if kind, _ := caller(ctx); svc.ScopeFor(ctx, kind).Level != LevelAll {
				return nil, apiErr(ErrForbidden)
			}
			r, err := svc.Import(ctx, []byte(in.Body.VCF))
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactImportResult }{Body: r}, nil
		})
	api.Register(s, op("contacts-export", http.MethodGet, "/api/v1/contacts-export", "Download every contact as a vCard file", "contacts.read"),
		func(ctx context.Context, _ *struct{}) (*huma.StreamResponse, error) {
			sc, kind, actor := svc.scope(ctx)
			b, n, err := svc.ExportIn(ctx, sc)
			if err != nil {
				return nil, apiErr(err)
			}
			svc.audited(ctx, kind, actor, "read.export", "", n)
			return &huma.StreamResponse{Body: func(hc huma.Context) {
				hc.SetHeader("Content-Type", "text/vcard; charset=utf-8")
				hc.SetHeader("Content-Length", strconv.Itoa(len(b)))
				hc.SetHeader("Content-Disposition", `attachment; filename="contacts.vcf"`)
				_, _ = hc.BodyWriter().Write(b)
			}}, nil
		})
	api.Register(s, op("contacts-devices", http.MethodGet, "/api/v1/contacts-devices", "Devices that can share the address book, with their sync state", "contacts.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body ContactDevicesResult }, error) {
			d, err := svc.SyncDevices(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactDevicesResult }{Body: ContactDevicesResult{Available: svc.Available(), Devices: d}}, nil
		})
	api.Register(s, op("contacts-device-set", http.MethodPut, "/api/v1/contacts-devices/{device}", "Turn address book sync on or off for a device", "contacts.write"),
		func(ctx context.Context, in *struct {
			Device string `path:"device" maxLength:"100"`
			Body   struct {
				Enabled bool `json:"enabled"`
			}
		},
		) (*struct{}, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.SetDeviceSync(ctx, in.Device, in.Body.Enabled))
		})
	api.Register(s, op("contacts-sync", http.MethodPost, "/api/v1/contacts-sync", "Sync address books with devices now", "contacts.write"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body ContactSyncResult }, error) {
			r, err := svc.SyncNow(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactSyncResult }{Body: r}, nil
		})
	api.Register(s, op("contacts-push", http.MethodPost, "/api/v1/contacts/{id}/push", "Add a contact to a device's address book now", "contacts.write"),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Device string `json:"device" maxLength:"100"`
			}
		},
		) (*struct{}, error) {
			if err := svc.reachable(ctx, in.ID); err != nil {
				return nil, apiErr(err)
			}
			return &struct{}{}, apiErr(svc.PushToDevice(ctx, in.ID, in.Body.Device))
		})
	api.Register(s, op("contacts-duplicates", http.MethodGet, "/api/v1/contacts-duplicates", "Likely duplicate contacts", "contacts.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []ContactDuplicate }, error) {
			sc, kind, actor := svc.scope(ctx)
			if sc.Level != LevelAll {
				return nil, apiErr(ErrForbidden)
			}
			d, err := svc.Duplicates(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			svc.audited(ctx, kind, actor, "read.duplicates", "", len(d))
			return &struct{ Body []ContactDuplicate }{Body: d}, nil
		})
	api.Register(s, op("contacts-merge", http.MethodPost, "/api/v1/contacts-merge", "Merge two contacts into one", "contacts.write"),
		func(ctx context.Context, in *struct{ Body ContactMergeInput }) (*struct{ Body ContactItem }, error) {
			kind, actor := caller(ctx)
			if sc := svc.ScopeFor(ctx, kind); sc.Level != LevelAll {
				return nil, apiErr(ErrForbidden)
			}
			it, err := svc.Merge(ctx, kind, actor, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactItem }{Body: it}, nil
		})
	api.Register(s, op("contacts-labels", http.MethodGet, "/api/v1/contacts-labels", "Every label used in the address book", "contacts.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body []string }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			l, err := svc.Labels(ctx)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body []string }{Body: l}, nil
		})
	api.Register(s, op("contacts-apps", http.MethodGet, "/api/v1/contacts-devices/{device}/apps", "Apps on a device and which contacts each can read", "contacts.read"),
		func(ctx context.Context, in *struct {
			Device string `path:"device" maxLength:"100"`
		},
		) (*struct{ Body ContactDeviceApps }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			r, err := svc.ContactDeviceApps(ctx, in.Device)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactDeviceApps }{Body: r}, nil
		})
	api.Register(s, op("contacts-visibility-set", http.MethodPut, "/api/v1/contacts-devices/{device}/apps/{package}", "Choose which contacts an app on a device can read", "contacts.write"),
		func(ctx context.Context, in *struct {
			Device  string `path:"device" maxLength:"100"`
			Package string `path:"package" maxLength:"255"`
			Body    ContactVisibilityInput
		},
		) (*struct{ Body ContactAppAccess }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			kind, actor := caller(ctx)
			r, err := svc.SetVisibility(ctx, kind, actor, in.Device, in.Package, in.Body)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactAppAccess }{Body: r}, nil
		})
	api.Register(s, op("contacts-audit", http.MethodGet, "/api/v1/contacts-audit", "Reads of contacts by tokens and changes to app access, newest first", "contacts.read"),
		func(ctx context.Context, in *struct {
			Before int64 `query:"before" minimum:"0"`
			Limit  int   `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*struct{ Body ContactAuditPage }, error) {
			if err := ownerOnly(ctx); err != nil {
				return nil, err
			}
			r, err := svc.AuditLog(ctx, in.Before, in.Limit)
			if err != nil {
				return nil, apiErr(err)
			}
			return &struct{ Body ContactAuditPage }{Body: r}, nil
		})
}

type ContactDevicesResult struct {
	Available bool                `json:"available"`
	Devices   []ContactSyncDevice `json:"devices"`
}
