package serverapps

import (
	"slices"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func about(p spec.Plan, says shelf.About) ServerAppAbout {
	out := ServerAppAbout{
		Does: append([]string{}, says.Does...), Phones: says.Phones, Site: says.Site, Code: says.Code, Licence: says.Licence, Reach: reach(p),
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
