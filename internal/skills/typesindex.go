package skills

import (
	"fmt"
	"maps"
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
	if len(first) > 90 {
		first = first[:90] + "…"
	}
	return first
}

// typeTopics cut the declarations into parts an agent reads one at a time. Each begins at the block named by from and
// goes on to the next one, so a new declaration is always in some part.
var typeTopics = []struct{ from, topic string }{
	{"popcan#Schema", "skill"},
	{"popcan#BrowserSession", "http"},
	{"popcan#fn", "skill"},
	{"popcan#Image", "phone"},
	{"popcan#http", "http"},
	{"popcan#MCPTools", "mcp"},
	{"popcan#image", "images"},
	{"popcan#kv", "database"},
	{"popcan#TableColumn", "views"},
	{"popcan#WidgetIcon", "widgets"},
	{"popcan#WalletKind", "wallet"},
	{"popcan#CalendarEvent", "calendar"},
	{"popcan#ai", "ai"},
	{"popcan#notify", "results"},
	{"popcan#SendResult", "messages"},
	{"popcan#CodeQuery", "signin"},
	{"popcan#Declared", "declarations"},
	{"popcan#StoredFile", "files"},
	{"popcan#HookEvent", "hooks"},
	{"popcan#task", "tasks"},
	{"popcan#Flow", "traffic"},
	{"popcan/test#test", "test"},
	{"*.mdx#page", "pages"},
	{"popcan/widgets#Words", "widget-modules"},
	{"popcan/service#Service", "services"},
	{"popcan/jsx-runtime#jsx", "pages"},
}

var topicHelp = map[string]string{
	"skill":          "meta, functions, parameters, logs, checkpoints",
	"phone":          "screen, taps, apps, databases of apps",
	"http":           "requests to the network, sessions, keys",
	"mcp":            "tools of the owner's MCP servers",
	"images":         "crop, compare, read codes, save for widgets",
	"database":       "the skill's own tables and small values",
	"views":          "widgets, Wallet items and pages drawn from the database",
	"widgets":        "what a widget can hold",
	"wallet":         "cards, offers, orders, tickets",
	"calendar":       "events, free times, bookings",
	"ai":             "models",
	"results":        "notices and artifacts of a run",
	"messages":       "mail, SMS, calls",
	"signin":         "one-time codes and sign-ins",
	"declarations":   "stash.ts, network.ts, media.ts",
	"files":          "stored files, backup.ts",
	"hooks":          "runs started by mail, SMS, calls, notifications",
	"tasks":          "snapshots between runs, handing over, asking the owner",
	"traffic":        "requests of apps: capture, read, replay",
	"test":           "tests",
	"pages":          "tags of pages/<name>.mdx",
	"widget-modules": "widgets/<name>/: sources, actions, hooks, tags",
	"services":       "services/<name>/: tools for other programs",
}

// typePart is one topic with its declarations as they are in the whole file.
type typePart struct {
	topic  string
	blocks []declBlock
}

var typeParts = sync.OnceValue(func() []typePart {
	var out []typePart
	at := -1
	for _, d := range declBlocks() {
		for _, t := range typeTopics {
			if t.from != d.module+"#"+d.name {
				continue
			}
			if at = slices.IndexFunc(out, func(p typePart) bool { return p.topic == t.topic }); at < 0 {
				at, out = len(out), append(out, typePart{topic: t.topic})
			}
		}
		if at >= 0 {
			out[at].blocks = append(out[at].blocks, d)
		}
	}
	return out
})

func declared(blocks []declBlock) string {
	var b strings.Builder
	module := ""
	for _, d := range blocks {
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
	return b.String()
}

func isType(d declBlock) bool { return d.kind == "interface" || d.kind == "type" }

func (p typePart) text() string {
	elsewhere := map[string]string{}
	for _, o := range typeParts() {
		for _, d := range o.blocks {
			if isType(d) && o.topic != p.topic {
				elsewhere[d.name] = o.topic
			}
		}
	}
	for _, d := range p.blocks {
		delete(elsewhere, d.name)
	}
	used := map[string][]string{}
	body := declared(p.blocks)
	for _, id := range declIdent.FindAllString(body, -1) {
		if t := elsewhere[id]; t != "" && !slices.Contains(used[t], id) {
			used[t] = append(used[t], id)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s\n\n", p.topic, topicHelp[p.topic])
	for _, t := range slices.Sorted(maps.Keys(used)) {
		fmt.Fprintf(&b, "From %s.md: %s\n", t, strings.Join(used[t], ", "))
	}
	b.WriteString("\n```ts\n" + body + "```\n")
	return b.String()
}

// typeFiles are the index and the parts as files of .popcan/types/. They are no .d.ts: the compiler has the whole file.
func typeFiles() map[string]string {
	out := map[string]string{"index.md": TypesIndex()}
	for _, p := range typeParts() {
		out[p.topic+".md"] = p.text()
	}
	return out
}

// TypesIndex lists what skills import by topic: values one line each, types by name.
func TypesIndex() string {
	var b strings.Builder
	b.WriteString("What code of the workspace imports, by topic. Read only the topics you need: the file .popcan/types/<topic>.md, or skills_types with names of topics, exports or modules, e.g. [\"db\", \"popcan/test\"]. Imports are from \"popcan\" unless a module is named. checkpoint, assert, step, withApp, switchTo and atomic are also globals.\n")
	for _, p := range typeParts() {
		fmt.Fprintf(&b, "\n## %s: %s\n", p.topic, topicHelp[p.topic])
		module, types, tags := "popcan", []string{}, []string{}
		rest := func() {
			if len(tags) > 0 {
				b.WriteString("tags: " + strings.Join(tags, ", ") + "\n")
			}
			if len(types) > 0 {
				b.WriteString("types: " + strings.Join(types, ", ") + "\n")
			}
			types, tags = nil, nil
		}
		for _, d := range p.blocks {
			if !d.exported {
				continue
			}
			if d.module != module {
				rest()
				module = d.module
				fmt.Fprintf(&b, "%q:\n", module)
			}
			switch {
			case isType(d):
				types = append(types, d.name)
			case d.kind == "function" && strings.Contains(d.text, "function "+d.name+"(props: "):
				tags = append(tags, d.name)
			default:
				b.WriteString(d.summary() + "\n")
			}
		}
		rest()
	}
	return b.String()
}

// TypesFor is the declarations of the named exports, or of every export of a named module or topic, with the types they use.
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
		for _, p := range typeParts() {
			if found || p.topic != n {
				continue
			}
			for i, d := range blocks {
				want[i] = want[i] || slices.Contains(p.blocks, d)
			}
			found = true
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
					if !want[j] && blocks[j].module == d.module && blocks[j].name != d.name && isType(blocks[j]) {
						want[j], changed = true, true
					}
				}
			}
		}
	}
	var picked []declBlock
	for i, d := range blocks {
		if want[i] {
			picked = append(picked, d)
		}
	}
	return declared(picked), unknown
}
