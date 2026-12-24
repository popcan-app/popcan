package skills_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

func pageFn(name, route string, params scripthost.PageParams) scripthost.FnSpec {
	return scripthost.FnSpec{Name: name, Needs: []string{"db", "widgets"}, View: &scripthost.ViewSpec{Kind: scripthost.ViewPage, Name: route, Params: params}}
}

var modes = scripthost.PageParams{"mode": {Values: []string{"document", "qr"}}, "id": {Any: true}}

func TestAPageDeclaresItsNameAndParams(t *testing.T) {
	t.Parallel()
	if err := skills.CheckViews([]scripthost.FnSpec{pageFn("page_all", "", nil), pageFn("scanPage", "scan", modes)}); err != nil {
		t.Fatal(err)
	}
	widget := scripthost.FnSpec{Name: "w", Needs: []string{"db", "widgets"}, View: &scripthost.ViewSpec{Kind: scripthost.ViewWidget, Sizes: []string{"s"}, Params: modes}}
	for name, fns := range map[string][]scripthost.FnSpec{
		"a widget with params":              {widget},
		"a bad name":                        {pageFn("p", "a b", nil)},
		"a bad param":                       {pageFn("p", "", scripthost.PageParams{"Mode": {Any: true}})},
		"an empty list":                     {pageFn("p", "", scripthost.PageParams{"mode": {}})},
		"a bad value":                       {pageFn("p", "", scripthost.PageParams{"mode": {Values: []string{"a/b"}}})},
		"nine params":                       {pageFn("p", "", scripthost.PageParams{"a": {Any: true}, "b": {Any: true}, "c": {Any: true}, "d": {Any: true}, "e": {Any: true}, "f": {Any: true}, "g": {Any: true}, "h": {Any: true}, "i": {Any: true}})},
		"two pages, one name":               {pageFn("page_scan", "", nil), pageFn("other", "scan", nil)},
		"a name of another page's function": {pageFn("page_scan", "", nil), pageFn("scan", "other", nil)},
		"the same, the other way round":     {pageFn("scan", "other", nil), pageFn("page_scan", "", nil)},
	} {
		if err := skills.CheckViews(fns); !errors.Is(err, skills.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestALinkOpensOnlyADeclaredPage(t *testing.T) {
	t.Parallel()
	sk := skills.Skill{Slug: "docs"}
	for _, f := range []scripthost.FnSpec{pageFn("page_all", "", nil), pageFn("scanPage", "scan", modes), {Name: "save"}} {
		sk.Functions = append(sk.Functions, skills.Function{FnSpec: f})
	}
	for link, fn := range map[string]string{
		"open:page:docs/all":                 "page_all",
		"open:page:docs/page_all":            "page_all",
		"open:page:docs/scan":                "scanPage",
		"open:page:docs/scanPage?mode=qr":    "scanPage",
		"open:page:docs/scan?id=x&mode=qr":   "scanPage",
		"open:page:docs/scan?id=anything.at": "scanPage",
	} {
		l, err := widgetdef.ParseLink(link)
		if err != nil {
			t.Fatal(link, err)
		}
		f, err := sk.PageLink(l)
		if err != nil || f.Name != fn {
			t.Errorf("%s: %v %s", link, err, f.Name)
		}
	}
	for _, link := range []string{
		"open:page:docs/save",
		"open:page:docs/none",
		"open:page:bank/scan",
		"open:page:docs/all?mode=qr",
		"open:page:docs/scan?mode=photo",
		"open:page:docs/scan?page=2",
	} {
		l, _ := widgetdef.ParseLink(link)
		if _, err := sk.PageLink(l); !errors.Is(err, skills.ErrNoPage) || strings.Contains(err.Error(), "photo") {
			t.Errorf("%s: %v", link, err)
		}
	}
}
