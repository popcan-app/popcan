package serverapps

import (
	"cmp"
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// about joins what we say of a checked app with what the list and its makers say. Ours comes first.
func about(p spec.Plan, says shelf.About, facts shelf.Facts) ServerAppAbout {
	out := ServerAppAbout{
		Does: append([]string{}, says.Does...), Phones: says.Phones, Reach: reach(p),
		Maker: cmp.Or(says.Maker, facts.Maker), Packager: facts.Packager, Site: cmp.Or(says.Site, facts.Site), Code: cmp.Or(says.Code, facts.Code), Docs: facts.Docs, Support: facts.Support,
		Licence: cmp.Or(says.Licence, facts.Licence),
	}
	if out.Licence == facts.Licence {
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
