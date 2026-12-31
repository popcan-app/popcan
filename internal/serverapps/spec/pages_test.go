package spec

import "testing"

func TestAPageOfAPartHasNothingOfTheMainOne(t *testing.T) {
	t.Parallel()
	p := Plan{Web: &Web{Service: "find", Port: 80, Path: "/ui", TLS: true, Unforwarded: true, SignIn: SignInPopcan}, Pages: []Page{{Service: "series", Port: 8989, Title: "Series", Host: "series"}}}
	if p.WebAt("") != p.Web || p.WebAt("find") != p.Web || p.WebAt("films") != nil || (Plan{}).WebAt("series") != nil || (Plan{}).Webs() != nil {
		t.Error("another page")
	}
	w := p.WebAt("series")
	if w == nil || w.Port != 8989 || w.Host != "series" || w.Path != "/" || w.SignIn != SignInPopcan || w.TLS || w.Unforwarded || w.Outside || len(w.Open) != 0 {
		t.Errorf("%+v", w)
	}
	if all := p.Webs(); len(all) != 2 || all[0].Service != "find" || all[1].Service != "series" {
		t.Errorf("%+v", all)
	}
}
