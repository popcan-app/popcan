package compose

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// pages reads those beside the main one, once that and the accounts of the app are known.
func (r *reader) pages(popcan *node) {
	if w := r.complete().Web; w != nil && popcan.get("web") == nil && slices.ContainsFunc(r.plan.Parts, func(p spec.AppPart) bool { return slices.Contains(p.Services, w.Service) }) {
		r.refuse(popcan.key("parts"), spec.PageInPart, w.Service)
	}
	n := popcan.get("pages")
	if n == nil {
		return
	}
	r.each(n, r.eachName(n, func(key string, at, n *node) {
		p := spec.Page{Service: key}
		_, found := r.plan.Service(key)
		switch {
		case !spec.ValidPage(key):
			r.refuse(at, spec.BadName, key)
			return
		case !found:
			r.refuse(at, spec.UnknownService, key)
			return
		case r.plan.Web != nil && r.plan.Web.Service == key:
			r.refuse(at, spec.NameTaken, key)
			return
		case len(r.plan.Pages) == spec.MaxPages:
			r.refuse(at, spec.TooMuch, strconv.Itoa(spec.MaxPages))
			return
		}
		r.strict(n, map[string]func(*node){
			"port": func(n *node) {
				if v, ok := r.number(n, 1, 65535); ok {
					p.Port = int(v)
				}
			},
			"title": r.said(&p.Title, spec.MaxPageTitle),
			"host":  func(n *node) { p.Host, _ = r.match(n, hostForm) },
		})
		for _, name := range []string{"port", "title"} {
			if n.get(name) == nil {
				r.refuse(at, spec.Missing, name)
			}
		}
		r.plan.Pages = append(r.plan.Pages, p)
	}))
	sortBy(r.plan.Pages, func(p spec.Page) string { return p.Service })
	at := popcan.key("pages")
	if r.plan.First != spec.FirstNone {
		r.refuse(at, spec.Missing, "first: none")
	}
	switch {
	case r.plan.Web == nil:
		r.refuse(at, spec.Missing, "web")
	case r.plan.Web.Title == "" && popcan.get("web").get("title") == nil:
		r.refuse(popcan.key("web"), spec.Missing, "title")
	}
}

// noAccounts refuses what an app cannot have whose only sign-in is the door.
func (r *reader) noAccounts(popcan, pack *node) {
	if r.plan.First != spec.FirstNone {
		return
	}
	web, setup := popcan.get("web"), pack.get("setup")
	where := func(n *node, name string) *node {
		if n == nil {
			return popcan
		}
		return n.key(name)
	}
	for _, x := range []struct {
		at    *node
		there bool
		name  string
	}{
		{popcan.key("admin"), popcan.get("admin") != nil, "admin"},
		{where(setup, "signin"), r.plan.OneSignIn != nil, "signin"},
		{where(web, "signin"), r.plan.Web != nil && r.plan.Web.SignIn == spec.SignInApp, "web.signin"},
		{where(web, "outside"), r.plan.Web != nil && r.plan.Web.Outside, "web.outside"},
		{where(web, "open"), r.plan.Web != nil && len(r.plan.Web.Open) > 0, "web.open"},
	} {
		if x.there {
			r.refuse(x.at, spec.NoAccounts, x.name)
		}
	}
}

// folders reads those inside shared folders that a program wants to find.
func (r *reader) folders(n *node) {
	for _, item := range r.items(n) {
		v, ok := r.word(item)
		if !ok {
			continue
		}
		clean := path.Clean(v)
		name, fine := folderName(strings.TrimPrefix(clean, dataRoot))
		all := r.complete()
		switch {
		case climbs(v):
			r.refuse(item, spec.PathUp, v)
		case !fine || name == "." || !inside(clean, dataRoot) || inside(clean, appData):
			r.refuse(item, spec.BadValue, v)
		case all.MountsShared(name):
			r.refuse(item, spec.AlreadySo, v)
		case !all.WritesInShared(name) && r.unsure():
		case !all.WritesInShared(name):
			r.refuse(item, spec.FolderOutside, v)
		case !r.plan.WritesInShared(name):
		case slices.Contains(r.plan.Wanted, name):
			r.say(spec.Dropped, item, spec.Repeated, v)
		case len(r.plan.Wanted) == spec.MaxWanted:
			r.refuse(item, spec.TooMuch, strconv.Itoa(spec.MaxWanted))
		default:
			r.plan.Wanted = append(r.plan.Wanted, name)
		}
	}
	slices.Sort(r.plan.Wanted)
}
