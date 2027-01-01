//go:build it

package shelf_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

var inApps = map[string]insides{
	"audiobookshelf": inAudiobookshelf(),
	"immich":         inImmich(),
	"karakeep":       inKarakeep(),
	"nextcloud":      inNextcloud(),
	"paperless":      inPaperless(),
}

func inAudiobookshelf() insides {
	bearer := map[string]string{"Authorization": "Bearer {token}"}
	set := func(body string) shelf.Request {
		return shelf.Request{Method: http.MethodPatch, Path: "/api/auth-settings", Heads: bearer, Body: body, Status: 200}
	}
	user := func(kind string) act {
		return sends(shelf.Request{Method: http.MethodPost, Path: "/api/users", Heads: bearer, Body: `{"username":"{login}","password":"{password}","type":"` + kind + `","isActive":true}`, Status: 200})
	}
	return insides{
		again: []shelf.Request{{Method: http.MethodPost, Path: "/auth/refresh", Status: 200, Keep: map[string]string{"token": `"accessToken":"([^"]+)"`}}},
		users: shelf.Request{Method: http.MethodGet, Path: "/api/users", Heads: bearer, Status: 200},
		people: func(body string) ([]inside, error) {
			var in struct {
				Users []struct{ ID, Username, Type string }
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in.Users {
				out = append(out, inside{u.ID, u.Username, u.Type == "root" || u.Type == "admin"})
			}
			return out, err
		},
		things: lists(shelf.Request{Method: http.MethodGet, Path: "/api/libraries", Heads: bearer, Status: 200}, func(body string) ([]string, error) {
			var in struct{ Libraries []struct{ Name string } }
			err := json.Unmarshal([]byte(body), &in)
			out := []string{}
			for _, l := range in.Libraries {
				out = append(out, l.Name)
			}
			slices.Sort(out)
			return out, err
		}),
		wanted: []string{"Audiobooks", "Podcasts"},
		admin:  user("admin"),
		member: user("user"),
		mine:   sends(shelf.Request{Method: http.MethodPost, Path: "/api/libraries", Heads: bearer, Body: `{"name":"Mine","folders":[{"fullPath":"/audiobooks"}],"mediaType":"book"}`, Status: 200}),
		mineIs: "Mine",
		signIn: says(shelf.Request{Method: http.MethodGet, Path: "/api/auth-settings", Heads: bearer, Status: 200}),
		foreign: sends(set(`{"authActiveAuthMethods":["local","openid"],"authOpenIDIssuerURL":"https://id.example.com",` +
			`"authOpenIDAuthorizationURL":"https://id.example.com/authorize","authOpenIDTokenURL":"https://id.example.com/token","authOpenIDUserInfoURL":"https://id.example.com/userinfo",` +
			`"authOpenIDJwksURL":"https://id.example.com/keys","authOpenIDClientID":"mine","authOpenIDClientSecret":"of-the-test","authOpenIDTokenSigningAlgorithm":"RS256"}`)),
		label:   sends(set(`{"authOpenIDButtonText":"The family"}`)),
		labelIs: []string{"The family"},
		off:     sends(set(`{"authActiveAuthMethods":["local"]}`)),
		live:    "/socket.io/?EIO=4&transport=websocket",
	}
}

func inImmich() insides {
	config := shelf.Request{Method: http.MethodGet, Path: "/api/admin/config", Status: 200}
	// Immich takes only the whole document.
	set := func(part, with string) act {
		return func(s *scene, v *visit) {
			s.t.Helper()
			doc, in := map[string]map[string]any{}, map[string]any{}
			if err := json.Unmarshal([]byte(v.body(config)), &doc); err != nil {
				s.t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(with), &in); err != nil {
				s.t.Fatal(err)
			}
			maps.Copy(doc[part], in)
			b, err := json.Marshal(doc)
			if err != nil {
				s.t.Fatal(err)
			}
			v.body(shelf.Request{Method: http.MethodPut, Path: config.Path, Body: string(b), Status: 200})
		}
	}
	user := func(admin string) act {
		return sends(shelf.Request{Method: http.MethodPost, Path: "/api/admin/users", Body: `{"email":"{login}","password":"{password}","name":"By hand","isAdmin":` + admin + `,"shouldChangePassword":false}`, Status: 201})
	}
	welcomed := sends(
		shelf.Request{Method: http.MethodPut, Path: "/api/users/me/onboarding", Body: `{"isOnboarded":true}`, Status: 200},
		shelf.Request{Method: http.MethodPost, Path: "/api/system-metadata/admin-onboarding", Body: `{"isOnboarded":true}`, Status: 204},
	)
	return insides{
		hand:  "maria@example.com",
		users: shelf.Request{Method: http.MethodGet, Path: "/api/admin/users", Status: 200},
		people: func(body string) ([]inside, error) {
			var in []struct {
				ID, Email string
				IsAdmin   bool
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in {
				out = append(out, inside{u.ID, u.Email, u.IsAdmin})
			}
			return out, err
		},
		things: lists(shelf.Request{Method: http.MethodGet, Path: "/api/system-metadata/admin-onboarding", Status: 200}, func(body string) ([]string, error) {
			var in struct{ IsOnboarded bool }
			err := json.Unmarshal([]byte(body), &in)
			if !in.IsOnboarded {
				return []string{}, err
			}
			return []string{"welcomed"}, err
		}),
		wanted:  []string{"welcomed"},
		hidden:  true,
		admin:   user("true"),
		member:  user("false"),
		had:     welcomed,
		mine:    welcomed,
		mineIs:  "welcomed",
		signIn:  says(config),
		foreign: set("oauth", `{"enabled":true,"issuerUrl":"https://id.example.com/.well-known/openid-configuration","clientId":"immich","clientSecret":"of-the-test"}`),
		label: func(s *scene, v *visit) {
			set("oauth", `{"buttonText":"The family"}`)(s, v)
			set("server", `{"externalDomain":"https://photos.example.com"}`)(s, v)
		},
		labelIs: []string{"The family", "https://photos.example.com"},
		off:     set("oauth", `{"enabled":false}`),
		refuses: "Error in OAuth discovery",
		live:    "/api/socket.io/?EIO=4&transport=websocket",
	}
}
