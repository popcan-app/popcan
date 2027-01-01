//go:build it

package shelf_test

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

// zone is that of the server in these tests, theirZone what an owner set up before.
const (
	zone      = "Europe/Berlin"
	theirZone = "Asia/Tokyo"
)

// inside runs a program in a container of the app.
func (m *machine) inside(service, user string, args ...string) string {
	m.t.Helper()
	return m.insideWith("", service, user, args...)
}

// insideWith gives the program something to read.
func (m *machine) insideWith(input, service, user string, args ...string) string {
	m.t.Helper()
	m.until("the service "+service, 5*time.Minute, func() (bool, string) {
		d := m.detail()
		i := slices.IndexFunc(d.Services, func(x serverapps.ServerAppService) bool { return x.Name == service })
		return i >= 0 && d.Services[i].State == run.Healthy, d.Code
	})
	name := ""
	for line := range strings.Lines(m.run("podman", "--url", appsEngine, "ps", "--format", "{{.Names}}")) {
		if line = strings.TrimSpace(line); strings.Contains(line, *app+"-") && strings.HasSuffix(line, "-"+service) {
			name = line
		}
	}
	c := exec.CommandContext(m.t.Context(), "podman", append([]string{"--url", appsEngine, "exec", "-i", "-u", user, name}, args...)...)
	c.Stdin = strings.NewReader(input)
	out, err := c.CombinedOutput()
	if err != nil {
		m.t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// environment is what a service was started with about its sign-in.
func environment(service, begins string) func(*scene, *visit) string {
	return func(s *scene, _ *visit) string {
		s.t.Helper()
		out := slices.DeleteFunc(strings.Split(s.inside(service, "0:0", "printenv"), "\n"), func(line string) bool { return !strings.HasPrefix(line, begins) })
		slices.Sort(out)
		return strings.Join(out, "\n")
	}
}

func inKarakeep() insides {
	zoned := func(to string) act {
		return sends(shelf.Request{Method: http.MethodPost, Path: "/api/trpc/users.updateSettings", Body: `{"json":{"timezone":"` + to + `"}}`, Status: 200})
	}
	register := func(s *scene, v *visit) {
		s.t.Helper()
		other := s.enter(v.words)
		other.must("somebody signs up", []shelf.Request{{Method: http.MethodPost, Path: "/api/auth/sign-up/email", Body: `{"name":"By hand","email":"{login}","password":"{password}"}`, Status: 200}})
	}
	return insides{
		hand:  "maria@example.com",
		users: shelf.Request{Method: http.MethodGet, Path: "/api/trpc/users.list", Status: 200},
		people: func(body string) ([]inside, error) {
			var in struct {
				Result struct {
					Data struct {
						JSON struct {
							Users []struct{ ID, Email, Role string }
						}
					}
				}
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in.Result.Data.JSON.Users {
				out = append(out, inside{u.ID, u.Email, u.Role == "admin"})
			}
			return out, err
		},
		admin:  register,
		member: register,
		things: lists(shelf.Request{Method: http.MethodGet, Path: "/api/trpc/users.settings", Status: 200}, func(body string) ([]string, error) {
			var in struct {
				Result struct {
					Data struct{ JSON struct{ Timezone string } }
				}
			}
			err := json.Unmarshal([]byte(body), &in)
			if in.Result.Data.JSON.Timezone == "UTC" {
				return []string{}, err
			}
			return []string{in.Result.Data.JSON.Timezone}, err
		}),
		wanted: []string{zone},
		hidden: true,
		had:    zoned(theirZone),
		mine:   zoned(theirZone),
		mineIs: theirZone,
		signIn: environment("web", "OAUTH_"),
		override: "services:\n  web:\n    environment:\n      OAUTH_WELLKNOWN_URL: https://id.example.com/.well-known/openid-configuration\n" +
			"      OAUTH_CLIENT_ID: mine\n      OAUTH_CLIENT_SECRET: of-the-test\n",
	}
}

func occ(s *scene, args ...string) string {
	s.t.Helper()
	return strings.TrimSpace(s.inside("web", "www-data", append([]string{"php", "occ"}, args...)...))
}

func occs(all ...[]string) act {
	return func(s *scene, _ *visit) {
		s.t.Helper()
		for _, args := range all {
			occ(s, args...)
		}
	}
}

func inNextcloud() insides {
	heads := map[string]string{"OCS-APIRequest": "true", "requesttoken": "{token}"}
	user := func(groups string) act {
		return sends(shelf.Request{Method: http.MethodPost, Path: "/ocs/v2.php/cloud/users?format=json", Heads: heads, Body: `{"userid":"{login}","password":"{password}","groups":[` + groups + `]}`, Status: 200})
	}
	had := occs([]string{"config:system:set", "default_timezone", "--value=" + theirZone}, []string{"config:system:set", "maintenance_window_start", "--type=integer", "--value=3"})
	return insides{
		users: shelf.Request{Method: http.MethodGet, Path: "/ocs/v2.php/cloud/users/details?format=json", Heads: heads, Status: 200},
		people: func(body string) ([]inside, error) {
			var in struct {
				OCS struct {
					Data struct {
						Users map[string]struct {
							ID     string
							Groups []string
						}
					}
				}
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in.OCS.Data.Users {
				out = append(out, inside{u.ID, u.ID, slices.Contains(u.Groups, "admin")})
			}
			return out, err
		},
		things: func(s *scene, _ *visit) ([]string, error) {
			s.t.Helper()
			out := []string{}
			for _, name := range []string{"default_timezone", "maintenance_window_start"} {
				if x := occ(s, "config:system:get", name, "--default-value=unset"); x != "unset" {
					out = append(out, x)
				}
			}
			return out, nil
		},
		wanted: []string{zone, "1"},
		hidden: true,
		admin:  user(`"admin"`),
		member: user(""),
		had:    had,
		mine:   had,
		mineIs: theirZone,
		signIn: func(s *scene, _ *visit) string {
			s.t.Helper()
			on := occ(s, "app:list", "--enabled", "--output=json")
			if !strings.Contains(on, `"user_oidc"`) {
				return "off"
			}
			return occ(s, "user_oidc:provider", "--output=json") + occ(s, "config:system:get", "user_oidc", "--output=json", "--default-value=none")
		},
		foreign: func(s *scene, v *visit) {
			s.t.Helper()
			if !strings.Contains(occ(s, "app:list", "--output=json"), `"user_oidc"`) {
				occ(s, "app:install", "user_oidc", "--keep-disabled")
			}
			occs([]string{"app:enable", "user_oidc"}, []string{"user_oidc:provider", "family", "--clientid=mine", "--clientsecret=of-the-test", "--discoveryuri=https://id.example.com/.well-known/openid-configuration"})(s, v)
		},
		cutOff:  occs([]string{"config:system:set", "appstoreenabled", "--type=boolean", "--value=false"}),
		online:  occs([]string{"config:system:delete", "appstoreenabled"}),
		gone:    occs([]string{"user_oidc:provider:delete", "family", "--force"}),
		label:   occs([]string{"config:system:set", "user_oidc", "login_label", "--value=The family"}),
		labelIs: []string{"The family"},
		off:     occs([]string{"app:disable", "user_oidc"}),
	}
}

func inPaperless() insides {
	heads := map[string]string{"Authorization": "Basic {basic}", "Accept": "application/json"}
	user := func(admin bool) act {
		return sends(shelf.Request{Method: http.MethodPost, Path: "/api/users/", Heads: heads, Status: 201, Body: `{"username":"{login}","password":"{password}","is_active":true,"is_staff":` + strconv.FormatBool(admin) +
			`,"is_superuser":` + strconv.FormatBool(admin) + `,"user_permissions":["view_uisettings","view_document"],"groups":[]}`})
	}
	people := sends(shelf.Request{Method: http.MethodPost, Path: "/api/groups/", Heads: heads, Body: `{"name":"People","permissions":["view_uisettings"]}`, Status: 201})
	return insides{
		users: shelf.Request{Method: http.MethodGet, Path: "/api/users/?page_size=100", Heads: heads, Status: 200},
		people: func(body string) ([]inside, error) {
			var in struct {
				Results []struct {
					ID          int
					Username    string
					IsSuperuser bool `json:"is_superuser"`
				}
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in.Results {
				out = append(out, inside{strconv.Itoa(u.ID), u.Username, u.IsSuperuser})
			}
			return out, err
		},
		things: lists(shelf.Request{Method: http.MethodGet, Path: "/api/groups/", Heads: map[string]string{"Accept": "application/json"}, Status: 200}, func(body string) ([]string, error) {
			var in struct{ Results []struct{ Name string } }
			err := json.Unmarshal([]byte(body), &in)
			out := []string{}
			for _, g := range in.Results {
				out = append(out, g.Name)
			}
			return out, err
		}),
		wanted: []string{"People"},
		hidden: true,
		admin:  user(true),
		member: user(false),
		had:    people,
		mine:   people,
		mineIs: "People",
		signIn: environment("web", "PAPERLESS_SOCIAL"),
		basic:  true,
		override: "services:\n  web:\n    environment:\n      PAPERLESS_APPS: allauth.socialaccount.providers.openid_connect\n" +
			`      PAPERLESS_SOCIALACCOUNT_PROVIDERS: '{"openid_connect":{"APPS":[{"provider_id":"family","name":"Family","client_id":"mine","secret":"of-the-test","settings":{"server_url":"https://id.example.com"}}]}}'` + "\n",
		refuses: "POST /accounts/oidc/popcan/login/: 500",
		live:    "/ws/status/",
		family: func(s *scene, v *visit) {
			s.t.Helper()
			owner := s.byPassword()
			owner.must("a paper of nobody", []shelf.Request{
				{
					Method: http.MethodPost, Path: "/api/documents/post_document/", Status: 200, Heads: map[string]string{"Authorization": "Basic {basic}", "Content-Type": "multipart/form-data; boundary=shelf"},
					Body: "--shelf\r\nContent-Disposition: form-data; name=\"document\"; filename=\"shelf.txt\"\r\nContent-Type: text/plain\r\n\r\nPopcan shelf\r\n--shelf--\r\n",
				},
			})
			list := shelf.Request{Method: http.MethodGet, Path: "/api/documents/", Heads: heads, Status: 200, Keep: map[string]string{"paper": `"results":\[\{"id":([0-9]+)`}}
			s.until("the paper", 3*time.Minute, func() (bool, string) {
				err := owner.steps([]shelf.Request{list})
				return err == nil, "no paper is there"
			})
			owner.must("it belongs to nobody", []shelf.Request{{Method: http.MethodPatch, Path: "/api/documents/{paper}/", Heads: heads, Body: `{"owner":null}`, Status: 200}})
			v.words["paper"] = owner.words["paper"]
			v.must("somebody of the family opens it", []shelf.Request{
				{Method: http.MethodGet, Path: "/api/documents/{paper}/", Status: 200, Has: []string{"shelf"}},
				{Method: http.MethodGet, Path: "/api/documents/{paper}/download/", Status: 200, Has: []string{"Popcan shelf"}},
				{Method: http.MethodGet, Path: "/api/tags/", Status: 200},
			})
		},
	}
}
