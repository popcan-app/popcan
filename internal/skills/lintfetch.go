package skills

import (
	"context"
	"maps"
	"regexp"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
)

// The analyzer knows a host function by its name alone, so requests through the browser are analyzed once more under names
// of their own. The names are as long as fetch, which keeps every position.
const (
	browserReads = "reads"
	browserSends = "sends"
)

var (
	fetchCall   = regexp.MustCompile(`\bhttp\.fetch\(`)
	browserOpt  = regexp.MustCompile("[{,\\s]['\"]?via['\"]?\\s*:\\s*['\"`]browser['\"`]")
	methodOpt   = regexp.MustCompile("[{,\\s]['\"]?method['\"]?\\s*:\\s*['\"`]([A-Za-z]+)['\"`]")
	browserName = strings.NewReplacer("http."+browserReads, `http.fetch via "browser"`, "http."+browserSends, `http.fetch via "browser" with this method`)
)

func (s *Service) lintBrowser(ctx context.Context, files scripthost.Files, spec scripthost.LintSpec) ([]scripthost.Problem, error) {
	named, any := scripthost.Files{}, false
	for p, src := range files {
		named[p] = src
		if out := nameBrowserCalls(src); out != src && isCode(p) {
			named[p], any = out, true
		}
	}
	if !any {
		return nil, nil
	}
	spec.Modules = maps.Clone(spec.Modules)
	spec.Modules["http"] = map[string]scripthost.LintHost{
		"fetch": {Need: "net"}, browserReads: {Need: "web"}, browserSends: {Need: "web", Mutates: true},
	}
	found, err := s.host.Analyze(ctx, named, spec)
	var out []scripthost.Problem
	for _, p := range found {
		if m := browserName.Replace(p.Message); m != p.Message {
			p.Message = m
			out = append(out, p)
		}
	}
	return out, err
}

func nameBrowserCalls(src string) string {
	var b strings.Builder
	last := 0
	for _, at := range fetchCall.FindAllStringIndex(src, -1) {
		args := callArgs(src[at[1]:])
		if !browserOpt.MatchString(args) {
			continue
		}
		name := browserReads
		if m := methodOpt.FindStringSubmatch(args); m != nil && fetch.Changes(m[1]) {
			name = browserSends
		}
		b.WriteString(src[last:at[0]] + "http." + name + "(")
		last = at[1]
	}
	return b.String() + src[last:]
}

// callArgs is the text up to the bracket that closes a call, without comments, or nothing when the end is not clear.
func callArgs(s string) string {
	var b strings.Builder
	depth, quote := 1, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0 && c == '\\' && i+1 < len(s):
			b.WriteByte(c)
			i++
			c = s[i]
		case quote != 0:
			if c == quote {
				quote = 0
			} else if c == '\n' && quote != '`' {
				return ""
			}
		case strings.HasPrefix(s[i:], "//"), strings.HasPrefix(s[i:], "/*"):
			end := "\n"
			if s[i+1] == '*' {
				end = "*/"
			}
			n := strings.Index(s[i+2:], end)
			if n < 0 {
				return ""
			}
			i += 1 + n + len(end)
			c = ' '
		case c == '"' || c == '\'' || c == '`':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth == 0 {
				return b.String()
			}
		}
		b.WriteByte(c)
	}
	return ""
}
