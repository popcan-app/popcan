package skills

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

type declBlock struct {
	module, name, kind, text string
	exported                 bool
}

var (
	declModule = regexp.MustCompile(`^declare module "([^"]+)" \{$`)
	declName   = regexp.MustCompile(`^(export\s+)?(const|function|interface|type)\s+([A-Za-z_$][\w$]*)`)
	declMember = regexp.MustCompile(`^    ([A-Za-z_$][\w$]*)\??\s*[(<:]`)
	declIdent  = regexp.MustCompile(`[A-Za-z_$][\w$]*`)
)

var declBlocks = sync.OnceValue(func() []declBlock {
	var (
		out     []declBlock
		cur     *declBlock
		module  string
		docOnly bool
	)
	flush := func() {
		if cur != nil && cur.name != "" {
			out = append(out, *cur)
		}
		cur, docOnly = nil, false
	}
	for line := range strings.SplitSeq(Declarations, "\n") {
		if m := declModule.FindStringSubmatch(line); m != nil {
			flush()
			module = m[1]
			continue
		}
		if line == "}" || !strings.HasPrefix(line, " ") {
			flush()
			if line == "}" {
				module = ""
			}
			continue
		}
		if module == "" {
			continue
		}
		t := strings.TrimSpace(line)
		top := strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ")
		switch m := declName.FindStringSubmatch(t); {
		case top && strings.HasPrefix(t, "/**"):
			flush()
			cur, docOnly = &declBlock{module: module, text: line + "\n"}, true
		case top && m != nil && docOnly:
			cur.name, cur.kind, cur.exported, cur.text = m[3], m[2], m[1] != "", cur.text+line+"\n"
			docOnly = false
		case top && m != nil:
			flush()
			cur = &declBlock{module: module, name: m[3], kind: m[2], exported: m[1] != "", text: line + "\n"}
		case cur != nil:
			cur.text += line + "\n"
		}
	}
	flush()
	return out
})

func (b declBlock) summary() string {
	first := ""
	for l := range strings.SplitSeq(b.text, "\n") {
		if t := strings.TrimSpace(l); declName.MatchString(t) {
			first = strings.TrimPrefix(t, "export ")
			break
		}
	}
	if strings.HasSuffix(first, "{") {
		var members []string
		for l := range strings.SplitSeq(b.text, "\n") {
			if m := declMember.FindStringSubmatch(l); m != nil && !slices.Contains(members, m[1]) {
				members = append(members, m[1])
			}
		}
		return first + " " + strings.Join(members, ", ") + " }"
	}
	if len(first) > 110 {
		first = first[:110] + "…"
	}
	return first
}

// TypesIndex lists what each module skills import exports, one line each.
func TypesIndex() string {
	var b strings.Builder
	b.WriteString("checkpoint, assert, step, withApp, switchTo and atomic are also globals. skills_types with names gives the declarations, e.g. names [\"db\", \"popcan/test\"].\n")
	module := ""
	for _, d := range declBlocks() {
		if !d.exported {
			continue
		}
		if d.module != module {
			module = d.module
			fmt.Fprintf(&b, "%q exports:\n", module)
		}
		b.WriteString(d.summary() + "\n")
	}
	return b.String()
}

// TypesFor is the declarations of the named exports, or of every export of a named module, with the types they use.
func TypesFor(names []string) (string, []string) {
	blocks := declBlocks()
	want := make([]bool, len(blocks))
	var unknown []string
	for _, n := range names {
		n = strings.TrimSpace(n)
		found := false
		for i, d := range blocks {
			if d.name == n || d.module == n {
				want[i], found = true, true
			}
		}
		if !found {
			unknown = append(unknown, n)
		}
	}
	byName := map[string][]int{}
	for i, d := range blocks {
		byName[d.name] = append(byName[d.name], i)
	}
	for changed := true; changed; {
		changed = false
		for i, d := range blocks {
			if !want[i] {
				continue
			}
			for _, id := range declIdent.FindAllString(d.text, -1) {
				for _, j := range byName[id] {
					if !want[j] && blocks[j].module == d.module && blocks[j].name != d.name && (blocks[j].kind == "interface" || blocks[j].kind == "type") {
						want[j], changed = true, true
					}
				}
			}
		}
	}
	var b strings.Builder
	module := ""
	for i, d := range blocks {
		if !want[i] {
			continue
		}
		if d.module != module {
			if module != "" {
				b.WriteString("}\n")
			}
			module = d.module
			fmt.Fprintf(&b, "declare module %q {\n", module)
		}
		b.WriteString(d.text)
	}
	if module != "" {
		b.WriteString("}\n")
	}
	return b.String(), unknown
}
