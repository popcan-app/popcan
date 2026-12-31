package fritzboxtest

import (
	"encoding/base32"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/totp"
)

var goodName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._ -]{1,31}$`)

// takes a code once.
func (b *Box) takes(p *Person, code string) bool {
	want, at := totp.Code(p.Secret, b.now)
	key := p.Name + at.String()
	if !p.Ready || want != code || b.used[key] {
		return false
	}
	b.used[key] = true
	return true
}

func (b *Box) confirmed(sid string) bool {
	at, ok := b.open[sid]
	return ok && b.sids[sid] != "" && b.now.Sub(at) < time.Hour
}

func (b *Box) confirmedBy(name string) bool {
	for sid, who := range b.sids {
		if who == name && b.confirmed(sid) {
			return true
		}
	}
	return false
}

func (b *Box) serveREST(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	refuse := func(status, code int) {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"errors":[{"message":"refused","code":%d,"field":""}]}`, code)
	}
	sid := strings.TrimPrefix(r.Header.Get("Authorization"), "AVM-SID ")
	path := strings.TrimPrefix(r.URL.Path, "/api/v0/generic/")
	if b.sids[sid] == "" || b.faults.NoUsers {
		refuse(http.StatusUnauthorized, 3001)
		return
	}
	in := map[string]any{}
	if body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16)); len(body) > 0 && json.Unmarshal(body, &in) != nil {
		refuse(http.StatusBadRequest, 2001)
		return
	}
	b.settle()
	out := map[string]any{}
	uid, one := strings.CutPrefix(path, "boxusers/user")
	switch {
	case path == "box" && r.Method == http.MethodGet:
		out["localtime"] = b.now.Add(time.Hour).Format("15:04:05 02.01.2006")
		if b.faults.WrongClock {
			out["localtime"] = ""
		}
	case path == "rights" && r.Method == http.MethodGet:
		out = map[string]any{"twofactor_auth_active": "0", "twofactor_auth_state": "", "twofactor_auth_start_error": b.startErr}
		if b.confirmed(sid) {
			out["twofactor_auth_active"] = "1"
		} else if c := b.confirm; c != nil && c.state == "waiting" && c.sid == sid {
			out["twofactor_auth_state"] = "button,dtmf,googleauth;" + strings.TrimPrefix(c.code, "*1")
		}
	case path == "rights" && r.Method == http.MethodPut:
		if in["twofactor_auth_cancel"] == "1" && b.confirm != nil && b.confirm.sid == sid && b.confirm.state == "waiting" {
			b.end()
		}
		if in["twofactor_auth_start"] == "1" {
			_, refused := b.begin("session " + sid)
			b.startErr = map[string]string{"868": "91", "867": "92"}[refused]
			if refused == "" {
				b.confirm.sid = sid
			}
		}
	case path == "boxusers" && r.Method == http.MethodGet:
		var l []map[string]any
		for _, p := range b.people {
			u := map[string]any{"UID": p.UID, "name": p.Name, "password": "****", "enabled": bit(p.Enabled), "is_myself": bit(p.Name == b.sids[sid]), "box_admin_rights": strconv.Itoa(p.Admin), "phone_rights": strconv.Itoa(p.Phone), "googleauth_sharedsecret": ""}
			if p.Secret != nil && !p.Ready {
				u["googleauth_sharedsecret"] = base32.StdEncoding.EncodeToString(p.Secret)
			}
			l = append(l, u)
		}
		out["user"] = l
	case one:
		b.change(w, refuse, sid, r.Method, strings.TrimPrefix(uid, "/"), in)
		return
	default:
		refuse(http.StatusNotFound, 3001)
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}

func bit(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func (b *Box) change(w http.ResponseWriter, refuse func(status, code int), sid, method, uid string, in map[string]any) {
	text := func(field string) string {
		s, _ := in[field].(string)
		return s
	}
	i := slices.IndexFunc(b.people, func(p Person) bool { return p.UID == uid })
	me := b.sids[sid]
	switch {
	case i < 0 && method != http.MethodPost:
		refuse(http.StatusNotFound, 3002)
		return
	case b.faults.UsersRefused && method == http.MethodPost:
		refuse(http.StatusBadRequest, 13180)
		return
	case b.faults.UsersFull && method == http.MethodPost:
		refuse(http.StatusBadRequest, 13184)
		return
	case b.faults.Stays && method == http.MethodDelete,
		b.faults.CodesBySelf && in["googleauth_sharedsecret"] != nil && b.people[i].Name != me:
		refuse(http.StatusForbidden, 2002)
		return
	case !b.confirmed(sid):
		if b.faults.Begins {
			if _, refused := b.begin("session " + sid); refused == "" {
				b.confirm.sid = sid
			}
		}
		refuse(http.StatusForbidden, 3008)
		return
	}
	switch method {
	case http.MethodPost:
		name, password := text("name"), text("password")
		if !goodName.MatchString(name) || password == name || len(password) > 32 || b.person(name) != nil {
			refuse(http.StatusBadRequest, 13183)
			return
		}
		p := Person{UID: b.freeUID(), Name: name, Password: password, Enabled: text("enabled") == "1"}
		p.rights(in)
		b.people = append(b.people, p)
		if b.faults.Made != nil {
			b.faults.Made()
		}
		_, _ = fmt.Fprintf(w, `{"newUids":[{"newUid":%q}]}`, p.UID)
		return
	case http.MethodDelete:
		name := b.people[i].Name
		b.people = slices.Delete(b.people, i, i+1)
		b.signOut(name, "")
	case http.MethodPut:
		p := &b.people[i]
		p.rights(in)
		if v := text("password"); v != "" {
			p.Password = v
			b.signOut(p.Name, sid)
		}
		if text("enabled") == "1" {
			p.Enabled = true
		}
		if in["googleauth_sharedsecret"] == "1" {
			p.Ready, p.Secret = false, fmt.Appendf(nil, "secret-of-app-%06d", b.n)
			b.n++
		}
		if code := text("googleauth_check_token"); code != "" {
			p.Ready = true
			if b.faults.NoCodes || !b.takes(p, code) {
				p.Ready = false
				refuse(http.StatusBadRequest, 10000)
				return
			}
		}
	}
	_, _ = io.WriteString(w, `{}`)
}

func (p *Person) rights(in map[string]any) {
	if v, ok := in["box_admin_rights"].(float64); ok {
		p.Admin = int(v)
	}
	if v, ok := in["phone_rights"].(float64); ok {
		p.Phone = int(v)
	}
}

func (b *Box) signOut(name, but string) {
	for sid, who := range b.sids {
		if who == name && sid != but {
			delete(b.sids, sid)
		}
	}
}
