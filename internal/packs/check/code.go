package check

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/popcan-app/popcan/internal/takes"
)

const (
	longLine   = 1000
	manyTokens = 100
	maxLabel   = 40
)

var (
	word     = regexp.MustCompile(`[\p{L}]+`)
	riskySay = strings.Fields(`pay buy order purchase checkout subscribe send submit confirm delete remove transfer
		bezahlen kaufen bestellen senden absenden bestätigen löschen überweisen
		payer acheter commander envoyer confirmer supprimer pagar comprar pedir enviar confirmar eliminar paga acquista ordina invia conferma elimina
		оплатить купить заказать отправить подтвердить удалить перевести`)
	labels = []string{"text", "desc", "name", "label", "contains"}
)

// wide says whether a pattern of hosts lets in the pages of anybody.
func wide(host string) bool {
	rest, ok := strings.CutPrefix(host, "*")
	if !ok {
		return false
	}
	rest = strings.TrimPrefix(rest, ".")
	if rest == "" || !strings.Contains(host, ".") {
		return true
	}
	suffix, _ := publicsuffix.PublicSuffix(rest)
	return suffix == rest
}

func isScript(file string) bool {
	return slices.Contains([]string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"}, path.Ext(file))
}

// code looks at the text of the code, which needs no engine.
func (c *checking) code() {
	for _, at := range sorted(c.pack.Installed()) {
		if !isScript(at) {
			continue
		}
		src, file := string(c.pack.Installed()[at]), path.Join("files", at)
		line := func(at int) int { return 1 + strings.Count(src[:min(at, len(src))], "\n") }
		perLine := map[int]int{}
		takes.Lex(src, func(t takes.Token) {
			n := line(t.From)
			perLine[n]++
			switch t.Kind {
			case takes.TokName:
				c.name(file, n, t, strings.TrimSpace(src[t.To:min(len(src), t.To+200)]))
			case takes.TokString:
				if wide(t.Text) && !strings.ContainsAny(t.Text, " \n/") && (strings.HasPrefix(t.Text, "*.") || t.Before == "[") {
					c.refuse(file, n, codeHosts, "%s lets in the pages of anybody. Name the hosts of the app.", t.Text)
				}
				if (t.Before == "from" || t.Before == "import") && strings.Contains(t.Text, "://") {
					c.refuse(file, n, codeFetched, "Code from an address is not allowed. Put it into the pack.")
				}
				if strings.Contains(strings.ToLower(t.Text), "<script") {
					c.refuse(file, n, codeFetched, "A script inside a text runs unseen. Write it as code of the pack.")
				}
			default:
			}
		})
		n := 0
		for l := range strings.Lines(src) {
			if n++; len(l) > longLine && perLine[n] > manyTokens {
				c.refuse(file, n, codeMinified, "This line is code nobody can read. Bring the source as it was written.")
				break
			}
		}
	}
}

func (c *checking) name(file string, line int, t takes.Token, after string) {
	if t.Before == "." && t.Text != "constructor" || strings.HasPrefix(after, ":") {
		return
	}
	switch t.Text {
	case "eval", "importScripts":
		if strings.HasPrefix(after, "(") {
			c.refuse(file, line, codeFetched, "%s runs a text as code. Write the code itself.", t.Text)
		}
	case "Function":
		if t.Before == "new" || strings.HasPrefix(after, "(") {
			c.refuse(file, line, codeFetched, "Function runs a text as code. Write the code itself.")
		}
	case "WebAssembly":
		c.refuse(file, line, codeFetched, "WebAssembly cannot be read. Write TypeScript.")
	case "import":
		if arg, ok := strings.CutPrefix(after, "("); ok {
			arg = strings.TrimSpace(arg)
			if len(arg) < 3 || !strings.ContainsRune(`"'`, rune(arg[0])) || arg[1] != '.' {
				c.refuse(file, line, codeFetched, "import() may load a file of the pack only, named by a plain text.")
			}
		}
	}
}

// taps are the words on buttons the code asks for that sound like paying, sending or deleting.
func taps(files map[string]string) []string {
	var out []string
	for _, file := range sorted(files) {
		if !isScript(file) || !takes.IsCode(file) {
			continue
		}
		takes.Lex(files[file], func(t takes.Token) {
			if t.Kind != takes.TokString || !slices.Contains(labels, t.Field) || len(t.Text) > maxLabel || slices.Contains(out, t.Text) {
				return
			}
			if slices.ContainsFunc(word.FindAllString(strings.ToLower(t.Text), -1), func(w string) bool { return slices.Contains(riskySay, w) }) {
				out = append(out, t.Text)
			}
		})
	}
	return out
}

func sorted[T any](files map[string]T) []string {
	out := make([]string, 0, len(files))
	for f := range files {
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}
