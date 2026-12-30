package serverapps

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxForms  = 5
	maxFields = 40
	maxName   = 64
)

// usualPages are where a login is when the page of the app does not lead to it.
var usualPages = []string{"/login", "/signin", "/auth/login", "/users/sign_in", "/user/login", "/accounts/login/"}

type formAt struct {
	method, action string
	fields         []fieldAt
}

type fieldAt struct {
	name, kind, value string
	on                bool
}

func attr(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}

// formsOf reads the forms of a page as a browser without scripts sees them.
func formsOf(page string) []formAt {
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return nil
	}
	var out []formAt
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.Data != "form" || len(out) >= maxForms {
			continue
		}
		f := formAt{method: http.MethodGet}
		if m, _ := attr(n, "method"); strings.EqualFold(strings.TrimSpace(m), "post") {
			f.method = http.MethodPost
		}
		f.action, _ = attr(n, "action")
		for x := range n.Descendants() {
			if x.Type != html.ElementNode || !slices.Contains([]string{"input", "select", "textarea", "button"}, x.Data) || len(f.fields) >= maxFields {
				continue
			}
			name, _ := attr(x, "name")
			kind, _ := attr(x, "type")
			value, given := attr(x, "value")
			_, on := attr(x, "checked")
			if kind = strings.ToLower(kind); kind == "" {
				kind = map[string]string{"input": "text", "button": "submit"}[x.Data]
			}
			if name == "" || len(name) > maxName || !plain(name) {
				continue
			}
			if kind == "checkbox" && !given {
				value = "on"
			}
			f.fields = append(f.fields, fieldAt{name, cmp.Or(kind, x.Data), value, on})
		}
		out = append(out, f)
	}
	return out
}

// SetupForms lists the forms of a page as somebody sees it who is not signed in.
func (m *Manager) SetupForms(ctx context.Context, app, page string) ([]ServerAppForm, error) {
	if !pathOK(page, nil) {
		return nil, ErrInvalid
	}
	r, err := m.runningPage(ctx, app)
	if err != nil {
		return nil, err
	}
	if err := m.oftenOf(m.reads, app, maxPagesAnHour); err != nil {
		return nil, err
	}
	ctx, done := context.WithTimeout(ctx, enterFor)
	defer done()
	t := &trying{m: m, app: app, r: r, web: *r.runs.plan.Web, address: m.o.Address(ctx, app)}
	g, err := t.guest("")
	if err != nil {
		return nil, err
	}
	defer g.leave()
	p, err := t.follow(ctx, g, page)
	if err != nil {
		return nil, ErrNoPage
	}
	out := []ServerAppForm{}
	for _, f := range formsOf(p.body) {
		to, ok := t.inside(g, p.path, f.action)
		if !ok {
			continue
		}
		to, _, _ = strings.Cut(to, "?")
		x := ServerAppForm{Method: f.method, Path: to, Page: p.path, Fields: []ServerAppField{}}
		x.Page, _, _ = strings.Cut(x.Page, "?")
		for _, q := range f.fields {
			x.Fields = append(x.Fields, ServerAppField{Name: textcap.Line(q.name, maxName), Type: textcap.Line(q.kind, 20)})
		}
		out = append(out, x)
	}
	return out, nil
}

// asksFor is what a form is for: one password signs in, two make an account.
type asksFor struct {
	form          formAt
	page, action  string
	login, second string
	words         []string
	makes         bool
}

var (
	makesOne = regexp.MustCompile(`(?i)(regist|sign-?_?up|setup|install|create|init|first|onboard)`)
	isMail   = regexp.MustCompile(`(?i)mail`)
	isName   = regexp.MustCompile(`(?i)(user|login|name|account|identifier|mail)`)
	isCode   = regexp.MustCompile(`(?i)(otp|totp|2fa|mfa|captcha|invite|token_code)`)
)

func (t *trying) reads(g *guest, p pageAt) (asksFor, bool) {
	for _, f := range formsOf(p.body) {
		x := asksFor{form: f, page: p.path}
		to, ok := t.inside(g, p.path, f.action)
		if !ok || f.method != http.MethodPost {
			continue
		}
		x.action = to
		odd := false
		for _, q := range f.fields {
			switch {
			case q.kind == "password":
				x.words = append(x.words, q.name)
				odd = odd || !secretField(q.name) && !repeatField.MatchString(q.name)
			case q.kind == "hidden" || q.kind == "submit" || q.kind == "checkbox" || q.kind == "button":
			case isCode.MatchString(q.name):
				odd = true
			case isMail.MatchString(q.name) && x.login != "" && !isMail.MatchString(x.login):
				x.second = q.name
			case x.login == "" && isName.MatchString(q.name):
				x.login = q.name
			case x.login != "" && x.second == "" && isName.MatchString(q.name):
				x.second = q.name
			}
		}
		if odd || x.login == "" || len(x.words) == 0 || len(x.words) > 2 {
			continue
		}
		x.makes = len(x.words) == 2 || makesOne.MatchString(x.action) || makesOne.MatchString(p.path)
		return x, true
	}
	return asksFor{}, false
}

var (
	leadsIn = regexp.MustCompile(`(?i)(^|[^a-z])(log|sign)[-_ ]?in($|[^a-z])`)
	leadsUp = regexp.MustCompile(`(?i)(^|[^a-z])(sign[-_ ]?up|register)($|[^a-z])`)
)

// leads are the links of a page whose address or text says where they go.
func (t *trying) leads(g *guest, p pageAt, to *regexp.Regexp) (out []string) {
	doc, err := html.Parse(strings.NewReader(p.body))
	if err != nil {
		return nil
	}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.Data != "a" {
			continue
		}
		href, _ := attr(n, "href")
		var text strings.Builder
		for x := range n.Descendants() {
			if x.Type == html.TextNode && text.Len() < maxName {
				text.WriteString(x.Data)
			}
		}
		if path, ok := t.inside(g, p.path, href); href != "" && ok && (to.MatchString(path) || to.MatchString(text.String())) && !slices.Contains(out, path) && len(out) < maxLeads {
			out = append(out, path)
		}
	}
	return out
}

// finds looks for a form with a password, at the page of the app first and where it leads to a login.
func (t *trying) finds(ctx context.Context, pages []string) (asksFor, error) {
	pages = slices.Clone(pages)
	for i := 0; i < len(pages); i++ {
		page := pages[i]
		g, err := t.guest("")
		if err != nil {
			return asksFor{}, err
		}
		p, err := t.follow(ctx, g, page)
		x, ok := asksFor{}, false
		if err == nil && p.status == http.StatusOK {
			if x, ok = t.reads(g, p); !ok && i == 0 {
				more := slices.DeleteFunc(t.leads(g, p, leadsIn), func(x string) bool { return slices.Contains(pages, x) })
				pages = slices.Insert(pages, 1, more...)
			}
		}
		g.leave()
		if ctx.Err() != nil {
			return asksFor{}, ctx.Err()
		}
		if ok {
			return x, nil
		}
	}
	return asksFor{}, ErrNoPage
}

// guess makes a recipe of the forms of the app. What an app without an account asks for is sent once, with a password that
// is kept before.
func (t *trying) guess(ctx context.Context) (*Recipe, error) {
	if t.known != nil && t.r.OwnedAt == 0 {
		return nil, ErrNoPage
	}
	if err := t.account(ctx, ""); err != nil {
		return nil, err
	}
	pages := append([]string{t.web.Path}, usualPages...)
	x, err := t.finds(ctx, pages)
	if errors.Is(err, ErrNoPage) {
		return t.byScript(ctx)
	}
	if err != nil {
		return nil, err
	}
	if !x.makes && !t.owned() {
		if y, err := t.signsUp(ctx, x.page); err == nil {
			x = y
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if x.makes && !t.owned() {
		login := ownersLogin
		if isMail.MatchString(x.login) || x.second == "" && t.wantsMail(x) {
			login = ownersMail
		}
		if err := t.account(ctx, login); err != nil {
			return nil, err
		}
		if err := t.sends(ctx, x); err != nil {
			return nil, err
		}
		if x, err = t.finds(ctx, pages); err != nil {
			return nil, err
		}
	}
	if x.makes {
		return nil, ErrNoPage
	}
	return t.recipe(ctx, x)
}

// signsUp is the form for a new account that the page of a login leads to.
func (t *trying) signsUp(ctx context.Context, login string) (asksFor, error) {
	g, err := t.guest("")
	if err != nil {
		return asksFor{}, err
	}
	defer g.leave()
	p, err := t.follow(ctx, g, login)
	if err != nil {
		return asksFor{}, err
	}
	for _, page := range t.leads(g, p, leadsUp) {
		if x, err := t.finds(ctx, []string{page}); err == nil && x.makes {
			return x, nil
		}
	}
	return asksFor{}, ErrNoPage
}

// ownersMail is the name of the owner's account in an app that wants an address. Nothing is ever sent there.
const ownersMail = "owner@example.com"

func (t *trying) wantsMail(x asksFor) bool {
	return slices.ContainsFunc(x.form.fields, func(f fieldAt) bool { return f.name == x.login && f.kind == "email" })
}

// sends fills in the form that makes the first account.
func (t *trying) sends(ctx context.Context, x asksFor) error {
	g, err := t.guest(t.own.password)
	if err != nil {
		return err
	}
	defer g.leave()
	steps, err := t.steps(ctx, x, true)
	if err != nil {
		return err
	}
	for i, q := range steps {
		a, err := g.ask(ctx, q)
		if err != nil {
			return &triedErr{RecipeTried{Code: TriedSilent, Part: PartFirst, Step: i + 1}}
		}
		if t.hide.Holds(a.body) {
			return &triedErr{RecipeTried{Code: TriedTells, Part: PartFirst, Step: i + 1}}
		}
		if q.Method == http.MethodGet {
			if q.Takes(a.status, a.body, g.words) != nil {
				return ErrNoPage
			}
		} else if a.status > 399 {
			return &triedErr{RecipeTried{Code: TriedStatus, Part: PartFirst, Step: i + 1, Status: a.status}}
		}
	}
	return nil
}

// steps read the page of a form and send it. A value that changes from one look to the next is taken from the page each time.
func (t *trying) steps(ctx context.Context, x asksFor, whole bool) ([]shelf.Request, error) {
	r, err := t.recipeSteps(ctx, x, whole)
	if err != nil {
		return nil, err
	}
	out := make([]shelf.Request, 0, len(r))
	for _, q := range r {
		out = append(out, q.request())
	}
	return out, nil
}

func (t *trying) recipeSteps(ctx context.Context, x asksFor, whole bool) ([]RecipeStep, error) {
	other, page, err := t.again(ctx, x)
	if err != nil {
		return nil, err
	}
	get := RecipeStep{Method: http.MethodGet, Path: x.page, Status: http.StatusOK, Keep: map[string]string{}}
	post := RecipeStep{Method: http.MethodPost, Path: x.action, Status: http.StatusFound, Form: map[string]string{}}
	for i, f := range x.form.fields {
		switch {
		case f.name == x.login:
			post.Form[f.name] = "{login}"
		case f.name == x.second && whole:
			post.Form[f.name] = "{login}"
			if isMail.MatchString(f.name) && !strings.Contains(t.own.login, "@") {
				post.Form[f.name] = ownersMail
			}
		case f.kind == "password":
			post.Form[f.name] = "{password}"
		case f.kind == "hidden":
			same := i < len(other.fields) && other.fields[i].name == f.name && other.fields[i].value == f.value
			if same || f.value == "" {
				if !secretField(f.name) {
					post.Form[f.name] = f.value
				}
				continue
			}
			is := keeps(page, f.name)
			if is == "" {
				return nil, ErrNoPage
			}
			name := "k" + strconv.Itoa(i)
			get.Keep[name], post.Form[f.name] = is, "{"+name+"}"
		case f.kind == "checkbox" && f.on, f.kind == "submit" && f.value != "" && !secretField(f.name):
			post.Form[f.name] = f.value
		}
	}
	if len(get.Keep) == 0 {
		get.Keep = nil
	}
	return []RecipeStep{get, post}, nil
}

func (t *trying) again(ctx context.Context, x asksFor) (formAt, string, error) {
	g, err := t.guest("")
	if err != nil {
		return formAt{}, "", err
	}
	defer g.leave()
	p, err := t.follow(ctx, g, x.page)
	if err != nil {
		return formAt{}, "", err
	}
	y, ok := t.reads(g, p)
	if !ok {
		return formAt{}, "", ErrNoPage
	}
	return y.form, p.body, nil
}

// keeps is an expression that finds the value of a field in this page, whichever way round it is written.
func keeps(page, name string) string {
	n := regexp.QuoteMeta(name)
	for _, is := range []string{
		`name="` + n + `"[^>]*?\svalue="([^"]+)"`, `value="([^"]+)"[^>]*?\sname="` + n + `"`,
		`name='` + n + `'[^>]*?\svalue='([^']+)'`, `value='([^']+)'[^>]*?\sname='` + n + `'`,
		`name=["']?` + n + `["']?[^>]*?\svalue=["']?([^"'\s>]+)`,
	} {
		if len(is) <= maxRecipeText && regexp.MustCompile(is).MatchString(page) {
			return is
		}
	}
	return ""
}

// signsOut are what a page has for somebody who is signed in, and for nobody else.
var signsOut = []string{"logout", "log-out", "log_out", "signout", "sign-out", "sign_out", "Log out", "Sign out", "Logout"}

// recipe looks what tells a right password from a wrong one, which the try afterwards has to prove.
func (t *trying) recipe(ctx context.Context, x asksFor) (*Recipe, error) {
	steps, err := t.recipeSteps(ctx, x, false)
	if err != nil {
		return nil, err
	}
	return t.proven(ctx, steps)
}

func (t *trying) proven(ctx context.Context, steps []RecipeStep) (*Recipe, error) {
	wrong, home, err := t.sees(ctx, steps, rand.Text())
	if err != nil {
		return nil, err
	}
	right, in, err := t.sees(ctx, steps, t.own.password)
	if err != nil {
		return nil, err
	}
	post := &steps[len(steps)-1]
	post.Status = right.status
	if right.status > 399 {
		return nil, &triedErr{RecipeTried{Code: TriedRefused, Part: PartSteps, Step: len(steps), Status: right.status}}
	}
	alive := RecipeStep{Method: http.MethodGet, Path: cmp.Or(t.web.Path, "/"), Status: in.status}
	telling := in.status != home.status
	if !telling || in.status > 299 {
		i := slices.IndexFunc(signsOut, func(s string) bool { return strings.Contains(in.body, s) && !strings.Contains(home.body, s) })
		if i >= 0 {
			alive.Has, telling = []string{signsOut[i]}, true
		}
	}
	if !telling && right.status == wrong.status {
		return nil, ErrNoPage
	}
	out := &Recipe{Steps: steps}
	if telling && in.status < 400 && pathOK(alive.Path, nil) {
		out.Steps, out.Alive = append(out.Steps, alive), &alive
	}
	return out, nil
}

// sees is what the login answers to a password, and the page of the app after it.
func (t *trying) sees(ctx context.Context, steps []RecipeStep, password string) (said, home answered, err error) {
	g, err := t.guest(password)
	if err != nil {
		return said, home, err
	}
	defer g.leave()
	for i, q := range steps {
		if said, err = g.ask(ctx, q.request()); err != nil {
			return said, home, &triedErr{RecipeTried{Code: TriedSilent, Part: PartSteps, Step: i + 1}}
		}
		if q.Method == http.MethodGet && q.request().Takes(said.status, said.body, g.words) != nil {
			return said, home, ErrNoPage
		}
	}
	home, err = g.ask(ctx, shelf.Request{Method: http.MethodGet, Path: cmp.Or(t.web.Path, "/"), Status: http.StatusOK})
	if err != nil {
		err = &triedErr{RecipeTried{Code: TriedSilent, Part: PartAlive, Step: 1}}
	}
	return said, home, err
}
