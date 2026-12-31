package spec

// WebAt is the page of a service, the main one without a service. An app without that page has none.
func (p Plan) WebAt(service string) *Web {
	if p.Web == nil || service == "" || p.Web.Service == service {
		return p.Web
	}
	for _, x := range p.Pages {
		if x.Service == service {
			return &Web{Service: x.Service, Port: x.Port, Path: "/", Host: x.Host, Title: x.Title, SignIn: SignInPopcan, Open: []string{}}
		}
	}
	return nil
}

// Webs are all pages, the main one first.
func (p Plan) Webs() []Web {
	if p.Web == nil {
		return nil
	}
	out := []Web{*p.Web}
	for _, x := range p.Pages {
		out = append(out, *p.WebAt(x.Service))
	}
	return out
}
