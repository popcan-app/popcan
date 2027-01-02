//go:build it

package shelf_test

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

func init() { inApps["papra"] = inPapra() }

func inPapra() insides {
	const roll = `const{DatabaseSync:D}=require("node:sqlite");console.log(JSON.stringify(new D("/app/app-data/db/db.sqlite",{readOnly:true,timeout:10000})` +
		`.prepare("SELECT u.id ID, u.email Email, EXISTS(SELECT 1 FROM user_roles r WHERE r.user_id=u.id AND r.role='admin') Admin FROM users u").all()))`
	who := shelf.Request{Method: http.MethodGet, Path: "/api/users/me", Status: 200, Keep: map[string]string{"who": `"id":"([^"]+)"`}}
	json_ := map[string]string{"Content-Type": "application/json"}
	return insides{
		who: who, again: []shelf.Request{who},
		roll: func(s *scene) string {
			s.t.Helper()
			_, out, _ := strings.Cut(s.inside("web", "nonroot", "node", "-e", roll), "[")
			return "[" + out
		},
		people: func(body string) ([]inside, error) {
			var in []struct {
				ID, Email string
				Admin     int
			}
			err := json.Unmarshal([]byte(body), &in)
			out := []inside{}
			for _, u := range in {
				name, _, _ := strings.Cut(u.Email, "@")
				out = append(out, inside{u.ID, name, u.Admin == 1})
			}
			return out, err
		},
		hand: "maria",
		admin: func(s *scene, v *visit) {
			s.t.Helper()
			s.insideWith(v.words["password"], "web", "nonroot", "node", "/popcan/accounts.mjs", "person", v.words["login"], "By hand")
		},
		remove: func(s *scene, v *visit) {
			s.t.Helper()
			const owned = `const{DatabaseSync:D}=require("node:sqlite");console.log(new D("/app/app-data/db/db.sqlite",{readOnly:true,timeout:10000})` +
				`.prepare("SELECT organization_id o FROM organization_members WHERE role='owner' AND user_id=?").all(process.argv[1]).map(x=>x.o).join(" "))`
			for place := range strings.FieldsSeq(s.inside("web", "nonroot", "node", "-e", owned, v.words["who"])) {
				if strings.HasPrefix(place, "org_") {
					v.must("the papers go", []shelf.Request{{Method: http.MethodDelete, Path: "/api/admin/organizations/" + place, Status: 204}})
				}
			}
			v.must("the account goes", []shelf.Request{{Method: http.MethodDelete, Path: "/api/admin/users/{who}", Status: 204}})
		},
		changes:   sends(shelf.Request{Method: http.MethodPost, Path: "/api/auth/change-password", Heads: json_, Body: `{"currentPassword":"{password}","newPassword":"{new}"}`, Status: 200}),
		private:   shelf.Request{Method: http.MethodGet, Path: "/api/organizations", Status: 200},
		privateIs: `"name":"Papers"`,
		may: []shelf.Request{
			{Method: http.MethodGet, Path: "/api/organizations", Status: 200, Keep: map[string]string{"place": `"id":"(org_[a-z0-9]+)","name":"Papers of `}},
			{
				Method: http.MethodPost, Path: "/api/organizations/{place}/documents", Status: 200, Heads: map[string]string{"Content-Type": "multipart/form-data; boundary=x"},
				Body: "--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{now}.txt\"\r\nContent-Type: text/plain\r\n\r\n{now}\r\n--x--\r\n",
			},
		},
		mayNot: []shelf.Request{{Method: http.MethodGet, Path: "/api/admin/users", Status: 401}},
	}
}
