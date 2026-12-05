package devicesapi

import (
	"context"
	"net/http"
	"slices"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

const FavoritesGroup = "Favorites"

type AppContacts struct {
	Mode      string   `json:"mode" enum:"everyone,none,favorites,pick" doc:"Which contacts the app can read"`
	Contacts  []string `json:"contacts" doc:"Popcan contact ids when mode is pick"`
	Installed bool     `json:"installed"`
	Visible   *int     `json:"visible,omitempty" doc:"Contacts the app can read now, as the device counts them"`
}

type AppContactsInput struct {
	Mode     string   `json:"mode" enum:"everyone,none,favorites,pick"`
	Contacts []string `json:"contacts,omitempty" maxItems:"1000" doc:"Popcan contact ids, for pick"`
}

func appContactsOf(v deviceapi.ContactsVisibility) AppContacts {
	out := AppContacts{Mode: "everyone", Contacts: []string{}, Installed: v.Installed, Visible: v.Visible}
	switch v.Mode {
	case "none":
		out.Mode = "none"
	case "some":
		if len(v.Contacts) == 0 && slices.Equal(v.Groups, []string{FavoritesGroup}) {
			out.Mode = "favorites"
		} else {
			out.Mode = "pick"
			out.Contacts = slices.Clone(v.Contacts)
		}
	}
	return out
}

func visibilityOf(pkg string, in AppContactsInput) (deviceapi.ContactsVisibility, bool) {
	v := deviceapi.ContactsVisibility{Package: pkg}
	switch in.Mode {
	case "everyone":
		v.Mode = "all"
	case "none":
		v.Mode = "none"
	case "favorites":
		v.Mode, v.Groups = "some", []string{FavoritesGroup}
	case "pick":
		v.Mode = "some"
		seen := map[string]bool{}
		for _, id := range in.Contacts {
			if !validContactID(id) {
				return v, false
			}
			if !seen[id] {
				seen[id] = true
				v.Contacts = append(v.Contacts, id)
			}
		}
		slices.Sort(v.Contacts)
		if len(v.Contacts) == 0 {
			v.Mode = "none"
		}
	default:
		return v, false
	}
	if in.Mode != "pick" && len(in.Contacts) > 0 {
		return v, false
	}
	return v, true
}

func validContactID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func (h *Handler) registerContacts(s *api.Server) {
	api.Register(s, op("devices-apps-contacts", http.MethodGet, "/api/v1/devices/{id}/apps/{package}/contacts", "Which contacts an app can see", scopeRead),
		func(ctx context.Context, in *PackagePath) (*struct{ Body AppContacts }, error) {
			var l deviceapi.ContactsVisibilityList
			if err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				l, err = c.ContactsVisibilityList(ctx)
				return err
			}); err != nil {
				return nil, err
			}
			v := deviceapi.ContactsVisibility{Package: in.Package, Mode: "all", Installed: true}
			if i := slices.IndexFunc(l.Apps, func(a deviceapi.ContactsVisibility) bool { return a.Package == in.Package }); i >= 0 {
				v = l.Apps[i]
			}
			return &struct{ Body AppContacts }{Body: appContactsOf(v)}, nil
		})

	api.Register(s, op("devices-apps-contacts-set", http.MethodPut, "/api/v1/devices/{id}/apps/{package}/contacts", "Choose which contacts an app can see", scopeWrite),
		func(ctx context.Context, in *struct {
			PackagePath
			Body AppContactsInput
		},
		) (*struct{ Body AppContacts }, error) {
			v, ok := visibilityOf(in.Package, in.Body)
			if !ok {
				return nil, Err(deviceapi.ErrInvalid)
			}
			var out deviceapi.ContactsVisibility
			if err := h.do(ctx, in.ID, func(ctx context.Context, c *deviceapi.Client) error {
				var err error
				out, err = c.ContactsVisibilitySet(ctx, v)
				return err
			}); err != nil {
				return nil, err
			}
			return &struct{ Body AppContacts }{Body: appContactsOf(out)}, nil
		})
}
