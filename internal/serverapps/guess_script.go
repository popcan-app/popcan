package serverapps

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

const (
	maxScripts     = 80
	maxScriptBytes = 12 << 20
	maxAsked       = 10
	maxLogins      = 3
)

var (
	loginPath = regexp.MustCompile(`(?i)^(?:log[-_]?in|sign[-_]?in|authenticate)$`)
	makesPath = regexp.MustCompile(`(?i)^(?:register|sign[-_]?up)$`)
	// namedPath is a text of a script that looks like an address, whatever stands before it.
	namedPath = regexp.MustCompile("[\"'`](?:\\$\\{[^}\"'`]{1,40}\\})?(/?(?:[A-Za-z0-9_-]{1,40}/){0,5}[A-Za-z_-]{5,14})/?[\"'`]")
	storesIn  = regexp.MustCompile(`localStorage\.setItem\(\s*([^,()]{1,60}),([^;]{1,40})`)
	isSession = regexp.MustCompile(`(?i)(user|token|auth|jwt|session)`)
	tokenIn   = regexp.MustCompile(`(?i)"((?:access_?|auth_?)?token|jwt)"\s*:\s*"[^"]+"`)
	isWord    = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)
	imports   = regexp.MustCompile("(?:from|import)\\s*[\"'](\\.{0,2}/[^\"']{1,200}\\.m?js)[\"']")
	// loginNames are the fields for the name of an account.
	loginNames = []string{"username", "user", "login", "email"}
)

func lastPart(path string) string { return path[strings.LastIndexByte(path, '/')+1:] }

// scripts is the text of the page's own scripts and of those they begin with.
func (t *trying) scripts(ctx context.Context, g *guest, p pageAt) (string, error) {
	doc, err := html.Parse(strings.NewReader(p.body))
	if err != nil {
		return "", ErrNoPage
	}
	base, paths := p.path, []string{}
	add := func(from, src string) {
		if to, ok := t.inside(g, from, src); ok && len(paths) < maxScripts && !slices.Contains(paths, to) {
			paths = append(paths, to)
		}
	}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		src := ""
		switch rel, _ := attr(n, "rel"); {
		case n.Data == "base":
			href, _ := attr(n, "href")
			if to, ok := t.inside(g, p.path, href); ok {
				base = to
			}
		case n.Data == "script":
			src, _ = attr(n, "src")
		case n.Data == "link" && rel == "modulepreload":
			src, _ = attr(n, "href")
		}
		if src != "" {
			add(base, src)
		}
	}
	var out strings.Builder
	for i := 0; i < len(paths); i++ {
		path := paths[i]
		a, err := g.ask(ctx, shelf.Request{Method: http.MethodGet, Path: path, Status: http.StatusOK})
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if err == nil && a.status == http.StatusOK && out.Len()+len(a.body) <= maxScriptBytes {
			out.WriteString(a.body)
			out.WriteByte('\n')
			for _, m := range imports.FindAllStringSubmatch(a.body, maxScripts) {
				add(path, m[1])
			}
		}
	}
	return out.String(), nil
}

// asked are the addresses a script may send a form to: those that are whole first, then those that follow a base.
func asked(script string, last *regexp.Regexp) []string {
	var whole, parts, words []string
	for _, m := range namedPath.FindAllStringSubmatch(script, -1) {
		switch path := m[1]; {
		case !last.MatchString(lastPart(path)):
		case strings.HasPrefix(path, "/"):
			whole = append(whole, path, "/api"+path)
		case strings.Contains(path, "/"):
			parts = append(parts, "/api/"+path, "/"+path)
		default:
			words = append(words, "/api/"+path)
		}
	}
	var out []string
	for _, path := range slices.Concat(whole, parts, words) {
		if !slices.Contains(out, path) && len(out) < maxAsked {
			out = append(out, path)
		}
	}
	return out
}

// storesAs is the key a page keeps its session under, and whether that is the whole answer or its token. Two keys are none.
func storesAs(script string) (key string, whole, ok bool) {
	for _, m := range storesIn.FindAllStringSubmatch(script, -1) {
		name := strings.TrimSpace(m[1])
		is := strings.Trim(name, "\"'`")
		if is == name {
			word := name[strings.LastIndexByte(name, '.')+1:]
			// A name this short stands for something else in each script.
			if len(word) < 3 || !isWord.MatchString(word) {
				continue
			}
			given := regexp.MustCompile(`(?:^|[^\w$])` + regexp.QuoteMeta(word) + "\\s*[=:]\\s*[\"'`]([^\"'`]{1,64})[\"'`]").FindStringSubmatch(script)
			if given == nil {
				continue
			}
			is = given[1]
		}
		if !isSession.MatchString(is) || recipeWord.MatchString(is) || !plain(is) {
			continue
		}
		all := strings.HasPrefix(strings.TrimSpace(m[2]), "JSON.stringify(")
		if ok && (is != key || all != whole) {
			return "", false, false
		}
		key, whole, ok = is, all, true
	}
	return key, whole, ok
}

// wants are the fields an app misses, as many answer it: {"errors": {"Field": [...]}}.
func wants(body string, sent map[string]any) bool {
	var said struct {
		Errors map[string]json.RawMessage `json:"errors"`
	}
	if json.Unmarshal([]byte(body), &said) != nil {
		return false
	}
	more := false
	for name := range said.Errors {
		if name = strings.TrimPrefix(name, "$."); name == "" {
			continue
		}
		name = strings.ToLower(name[:1]) + name[1:]
		if _, has := sent[name]; !has && recipeName.MatchString(name) && !secretField(name) && len(sent) < maxRecipeMap {
			sent[name], more = "", true
		}
	}
	return more
}

func (t *trying) posts(ctx context.Context, path string, sent map[string]any, password string) (answered, error) {
	g, err := t.guest(password)
	if err != nil {
		return answered{}, err
	}
	defer g.leave()
	return g.ask(ctx, RecipeStep{Method: http.MethodPost, Path: path, JSON: sent, Status: http.StatusOK}.request())
}

// sendsAs sends a body, and once more with what the app misses in it.
func (t *trying) sendsAs(ctx context.Context, path string, sent map[string]any) (a answered, took bool) {
	for range 2 {
		var err error
		if a, err = t.posts(ctx, path, sent, t.own.password); err != nil {
			return a, false
		}
		if a.status < 300 && !isPage.MatchString(a.body) {
			return a, true
		}
		if a.status != http.StatusBadRequest || !wants(a.body, sent) {
			return a, false
		}
	}
	return a, false
}

// byScript is a guess for a page that its scripts draw. They name the address of the login, and an account nobody has gets no
// password there before that address refused one that is made up.
func (t *trying) byScript(ctx context.Context) (*Recipe, error) {
	g, err := t.guest("")
	if err != nil {
		return nil, err
	}
	defer g.leave()
	p, err := t.follow(ctx, g, t.web.Path)
	if err != nil || p.status != http.StatusOK || !isPage.MatchString(p.body) {
		return nil, cmp.Or(ctx.Err(), ErrNoPage)
	}
	script, err := t.scripts(ctx, g, p)
	if err != nil {
		return nil, err
	}
	paths := asked(script, loginPath)
	if at, _, _ := strings.Cut(p.path, "?"); loginPath.MatchString(lastPart(at)) {
		paths = slices.Insert(slices.DeleteFunc(paths, func(x string) bool { return x == at }), 0, at)
	}
	found := 0
	for _, path := range paths {
		if found == maxLogins || !pathOK(path, nil) {
			break
		}
		nobody := rand.Text()
		a, err := t.posts(ctx, path, map[string]any{"username": nobody, "user": nobody, "login": nobody, "email": nobody + "@example.com", "password": "{password}"}, rand.Text())
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil || !refuses(a.status) && a.status != http.StatusUnprocessableEntity || isPage.MatchString(a.body) {
			continue
		}
		found++
		if !t.owned() {
			t.registers(ctx, script, path)
		}
		for _, name := range loginNames {
			if name == "email" && !strings.Contains(t.own.login, "@") {
				continue
			}
			sent := map[string]any{name: "{login}", "password": "{password}"}
			if a, took := t.sendsAs(ctx, path, sent); took {
				return t.scripted(ctx, script, RecipeStep{Method: http.MethodPost, Path: path, JSON: sent, Status: a.status}, a)
			}
		}
	}
	return nil, cmp.Or(ctx.Err(), ErrNoPage)
}

// registers makes the first account at the address beside that of the login. Whether it worked is seen at the login.
func (t *trying) registers(ctx context.Context, script, login string) {
	beside := strings.TrimSuffix(login, lastPart(login))
	for _, path := range asked(script, makesPath) {
		if strings.TrimSuffix(path, lastPart(path)) != beside {
			continue
		}
		if _, took := t.sendsAs(ctx, path, map[string]any{"username": "{login}", "email": ownersMail, "password": "{password}"}); took {
			return
		}
	}
}

// scripted is the recipe of a login that took the password: its session is a cookie, or what its page keeps in the browser.
func (t *trying) scripted(ctx context.Context, script string, post RecipeStep, a answered) (*Recipe, error) {
	out, err := t.proven(ctx, []RecipeStep{post})
	if err != nil {
		return nil, err
	}
	token := tokenIn.FindStringSubmatch(a.body)
	if token == nil {
		if len(a.heads.Values("Set-Cookie")) == 0 {
			return nil, ErrNoPage
		}
		return out, nil
	}
	key, whole, ok := storesAs(script)
	switch {
	case !ok && len(a.heads.Values("Set-Cookie")) > 0:
		return out, nil
	case !ok:
		return nil, ErrNoPage
	case whole:
		out.Steps[0].Keep = map[string]string{"answer": `(?s)^\s*(\{.+\})\s*$`}
		out.Store = map[string]string{key: "{answer}"}
	default:
		out.Steps[0].Keep = map[string]string{"token": `"` + token[1] + `"\s*:\s*"([^"]+)"`}
		out.Store = map[string]string{key: "{token}"}
	}
	return out, nil
}
