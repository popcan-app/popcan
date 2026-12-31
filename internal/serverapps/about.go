package serverapps

import (
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// about joins what we say of a checked app with what the list and its makers say. Ours comes first.
func about(title string, p spec.Plan, says shelf.About, facts shelf.Facts) ServerAppAbout {
	out := ServerAppAbout{
		Does: append([]string{}, says.Does...), Phones: says.Phones, Reach: reach(p),
		Packager: facts.Packager, Docs: facts.Docs, Support: facts.Support, MadeBy: []ServerAppMadeBy{},
	}
	for _, by := range says.MadeBy {
		x := ServerAppMadeBy{Name: by.Name, Site: by.Site, Code: by.Code, Maker: by.Maker, Licence: by.Licence}
		if _, ok := p.Service(by.RunsIn()); ok {
			x.Service = by.RunsIn()
		}
		out.MadeBy = append(out.MadeBy, x)
	}
	if len(says.MadeBy) == 0 && (facts.Maker != "" || facts.Site != "" || facts.Code != "" || facts.Licence != "") {
		out.MadeBy = append(out.MadeBy, ServerAppMadeBy{Name: title, Site: facts.Site, Code: facts.Code, Maker: facts.Maker, Licence: facts.Licence})
		out.LicenceAt, out.LicenceRead = facts.LicenceAt, facts.LicenceRead
	}
	for i, r := range out.Reach {
		at := string(r.Kind)
		if r.Subject != "" {
			at += ":" + r.Subject
		}
		out.Reach[i].Text = says.Reach[at]
	}
	if p.Web != nil {
		s, _ := p.Service(p.Web.Service)
		out.Version = s.Image.Tag
	}
	return out
}

// reach is what the plan lets an app get at, each thing once.
func reach(p spec.Plan) []ServerAppReach {
	out := []ServerAppReach{}
	add := func(kind ReachKind, subject string, write bool) {
		i := slices.IndexFunc(out, func(r ServerAppReach) bool { return r.Kind == kind && r.Subject == subject })
		if i < 0 {
			out = append(out, ServerAppReach{Kind: kind, Subject: subject, Write: write})
			return
		}
		out[i].Write = out[i].Write || write
	}
	if slices.ContainsFunc(p.Folders, func(f spec.Folder) bool { return f.Kind == spec.Own }) {
		add(ReachOwn, "", true)
	}
	for _, w := range p.Wishes() {
		if w.Code == spec.SharedFolder || w.Code == spec.AllShared {
			add(ReachShared, w.Subject, w.Write)
		}
	}
	if p.Network.Exit != spec.NoExit {
		add(ReachInternet, "", true)
	}
	for _, c := range p.Connect {
		add(ReachApp, c.App, true)
	}
	if p.Web != nil && p.Web.Outside {
		add(ReachOutside, "", false)
	}
	return out
}
