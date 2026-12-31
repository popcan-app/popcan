package packs

import (
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/takes"
)

// constant is the beginning of a constant of a file that has nothing but a text.
var constant = regexp.MustCompile(`(?:^|\n)const\s+([A-Za-z_$][\w$]*)(?:\s*:\s*string)?\s*=\s*$`)

// spot is where a token of code stands.
type spot struct {
	takes.Token
	// later says that the code there runs when a function is called and not when the file is read.
	later bool
	// in is the bracket around it, 0 for none, and next the sign after it.
	in, next byte
}

type bracket struct {
	sign         byte
	later, arrow bool
	function     bool
}

// spots reads the brackets between the tokens. It knows as much of TypeScript as that needs; the check compiles what comes of it.
func spots(src string) []spot {
	var out []spot
	stack := []bracket{{}}
	between := func(s string) {
		for i := 0; i < len(s); i++ {
			top := &stack[len(stack)-1]
			switch {
			case strings.HasPrefix(s[i:], "//"):
				end := strings.IndexByte(s[i:], '\n')
				if end < 0 {
					return
				}
				i += end
			case strings.HasPrefix(s[i:], "/*"):
				end := strings.Index(s[i+2:], "*/")
				if end < 0 {
					return
				}
				i += end + 3
			case strings.HasPrefix(s[i:], "=>"):
				top.arrow = true
				i++
			case strings.IndexByte("([{", s[i]) >= 0:
				stack = append(stack, bracket{sign: s[i], later: top.later || top.arrow || s[i] == '{' && top.function})
			case strings.IndexByte(")]}", s[i]) >= 0 && len(stack) > 1:
				stack = stack[:len(stack)-1]
				if s[i] == '}' {
					stack[len(stack)-1].function = false
				}
			case s[i] == ',' || s[i] == ';':
				top.arrow = false
			}
		}
	}
	last := 0
	takes.Lex(src, func(t takes.Token) {
		if t.From >= last {
			between(src[last:t.From])
			last = t.To
		}
		top := &stack[len(stack)-1]
		if t.Kind == takes.TokName {
			switch t.Text {
			case "const", "let", "export", "import", "type", "interface":
				if len(stack) == 1 {
					top.arrow, top.function = false, false
				}
			case "function":
				top.function = true
			}
		}
		x := spot{Token: t, later: top.later || top.arrow, in: top.sign}
		if rest := strings.TrimLeft(src[min(t.To, len(src)):], " \t\r\n"); rest != "" {
			x.next = rest[0]
		}
		out = append(out, x)
	})
	return out
}

type swap struct {
	from, to int
	with     string
}

// asSetting puts the setting where a text of the code has the known one, alone or inside a longer text. A setting has a value only
// while a function runs: a constant of the file becomes a function, and other texts read before that stay as they are.
func (p *private) asSetting(src, known, settings, name string, hook bool) (string, bool) {
	get, ref := settings+`.get("`+name+`")`, settings+`.ref("`+name+`")`
	all := spots(src)
	var swaps []swap
	for _, x := range all {
		if x.Kind != takes.TokString || x.From < 1 || x.To >= len(src) || x.Before == "from" || x.Before == "import" {
			continue
		}
		text := src[x.From:x.To]
		if len(p.places(text, known)) == 0 {
			continue
		}
		open, end := src[x.From-1], src[x.To]
		quoted := open == end && strings.IndexByte("\"'`", open) >= 0
		whole := quoted && strings.EqualFold(strings.TrimSpace(text), strings.TrimSpace(known))
		switch {
		case hook && whole:
			swaps = append(swaps, swap{x.From - 1, x.To + 1, ref})
		case hook:
		case !x.later:
			m := constant.FindStringSubmatch(src[:x.From-1])
			if !whole || m == nil {
				continue
			}
			if uses, ok := calls(all, m[1]); ok {
				begin := x.From - 1 - (len(m[0]) - strings.Index(m[0], "const"))
				swaps = append(append(swaps, swap{begin, x.To + 1, "const " + m[1] + " = () => " + get}), uses...)
			}
		case whole:
			swaps = append(swaps, swap{x.From - 1, x.To + 1, get})
		case quoted && open != '`':
			swaps = append(swaps, swap{x.From - 1, x.To + 1, "`" + p.replaced(strings.NewReplacer("`", "\\`", "${", "\\${").Replace(text), known, "${"+get+"}") + "`"})
		default:
			swaps = append(swaps, swap{x.From, x.To, p.replaced(text, known, "${"+get+"}")})
		}
	}
	return swapped(src, swaps), len(swaps) > 0
}

// calls makes a call of every use of a constant that became a function. It fails when one is read before a function runs.
func calls(all []spot, name string) ([]swap, bool) {
	var out []swap
	for _, x := range all {
		module := name == "from" && (x.next == '"' || x.next == '\'')
		if x.Kind != takes.TokName || x.Text != name || x.Before == "const" || x.Before == "." || module {
			continue
		}
		first := x.in == '{' && (x.Before == "{" || x.Before == ",")
		switch {
		case first && x.next == ':':
		case !x.later:
			return nil, false
		case first && (x.next == ',' || x.next == '}'):
			out = append(out, swap{x.From, x.To, name + ": " + name + "()"})
		default:
			out = append(out, swap{x.From, x.To, name + "()"})
		}
	}
	return out, true
}

func swapped(src string, swaps []swap) string {
	slices.SortFunc(swaps, func(a, b swap) int { return a.from - b.from })
	b, last := strings.Builder{}, 0
	for _, x := range swaps {
		if x.from < last {
			continue
		}
		b.WriteString(src[last:x.from] + x.with)
		last = x.to
	}
	return b.String() + src[last:]
}
