package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	CanPays    = "pays"
	CanSends   = "sends"
	CanDeletes = "deletes"
	CanPair    = "pair"
	CanApp     = "app"
	CanHost    = "host"
	CanSlot    = "slot"
	CanSkill   = "skill"
	CanMCP     = "mcp"
	CanHook    = "hook"
	CanRight   = "right"
	CanPage    = "page"

	stashOTPNeed = "stash.otp:"
)

// canOrder is the order of the owner's card: what costs or cannot be taken back, then what may leak, then what is reached.
var canOrder = []string{CanPays, CanSends, CanDeletes, CanPair, CanApp, CanHost, CanSlot, CanSkill, CanMCP, CanHook, CanRight, CanPage}

// privateNeeds read what is about the owner and not about the skill's own app.
var privateNeeds = []string{"codes", "mail", "sms", "calls", "notifications", "wallet.read", "wallet", "files.read", "calendar.read"}

// canModule is a skill of a pack as it was read.
type canModule struct {
	slug string
	meta Meta
	fns  []scripthost.FnSpec
}

func (m canModule) needs() []string {
	needs := slices.Clone(m.meta.Needs)
	for _, f := range m.fns {
		needs = append(needs, f.Needs...)
	}
	return sortedSet(needs)
}

func (m canModule) private(own map[string]bool) []string {
	var out []string
	for _, n := range m.needs() {
		other, reads := strings.CutPrefix(n, DBReadNeed)
		switch {
		case slices.Contains(privateNeeds, n), strings.HasPrefix(n, stashOTPNeed), reads && !own[other]:
			out = append(out, n)
		case strings.HasPrefix(n, "appdata:") && n != "appdata:"+m.meta.App:
			out = append(out, n)
		}
	}
	return out
}

// ways are where a skill can send what it read.
func (m canModule) ways() []string {
	out := slices.Clone(m.meta.Hosts)
	for _, n := range m.needs() {
		if n == "mail.send" || n == "sms.send" || strings.HasPrefix(n, MCPNeed) {
			out = append(out, n)
		}
	}
	return out
}

// pairs join what is private with every way out of the same skill and of the skills of the pack that read its database.
func pairs(mods []canModule) []CanLine {
	at := map[string]canModule{}
	own := map[string]bool{}
	for _, m := range mods {
		at[m.slug], own[m.slug] = m, true
	}
	var out []CanLine
	for _, m := range mods {
		seen, queue := map[string]bool{m.slug: true}, []string{m.slug}
		private := []string{}
		for len(queue) > 0 {
			from := at[queue[0]]
			queue = queue[1:]
			private = append(private, from.private(own)...)
			for _, n := range from.needs() {
				if other, ok := strings.CutPrefix(n, DBReadNeed); ok && own[other] && !seen[other] {
					seen[other] = true
					queue = append(queue, other)
				}
			}
		}
		for _, what := range sortedSet(private) {
			for _, to := range sortedSet(m.ways()) {
				out = append(out, CanLine{Kind: CanPair, What: what, To: to})
			}
		}
	}
	return out
}

func (m canModule) lines() []CanLine {
	var out []CanLine
	add := func(kind, what, to string) { out = append(out, CanLine{Kind: kind, What: what, To: to}) }
	for _, f := range m.fns {
		ref := m.slug + "#" + f.Name
		for _, r := range f.Risk {
			if r == "signsIn" {
				add(CanRight, "signsIn", ref)
			} else {
				add(r, ref, "")
			}
		}
		if slices.Contains(f.Needs, "mail.send") || slices.Contains(f.Needs, "sms.send") {
			add(CanSends, ref, "")
		}
	}
	for _, a := range runApps(m.meta, m.needs()) {
		add(CanApp, a, "")
	}
	for _, h := range m.meta.Hosts {
		add(CanHost, h, "")
	}
	d := m.meta.declared()
	for _, sl := range d.Slots {
		add(CanSlot, sl.Key, strings.Join(slices.Concat(sl.Apps, sl.Sites), ", "))
	}
	for _, n := range m.needs() {
		pkg, isApp := strings.CutPrefix(n, "apps:")
		switch {
		case isApp && agenttools.ValidPackage(pkg):
		case strings.HasPrefix(n, stashOTPNeed):
			add(CanSlot, strings.TrimPrefix(n, stashOTPNeed), "")
		case strings.HasPrefix(n, DBReadNeed):
			add(CanSkill, strings.TrimPrefix(n, DBReadNeed), "")
		case strings.HasPrefix(n, MCPNeed):
			add(CanMCP, strings.TrimPrefix(n, MCPNeed), "")
		default:
			add(CanRight, n, "")
		}
	}
	for _, h := range d.Hooks {
		add(CanHook, m.slug+"#"+h.Run, declare.Declared{Hooks: []declare.DeclaredHook{h}}.Words()[0])
	}
	for _, w := range (declare.Declared{Networks: d.Networks, Media: d.Media, Backup: d.Backup}).Words() {
		add(CanRight, w, "")
	}
	if m.meta.Service != nil {
		add(CanRight, "service", m.slug)
	}
	return out
}

// canOf says what skills can do together. The hash covers it all: the lines, and which function has which right.
func canOf(mods []canModule, pages []string) Can {
	c := Can{Lines: pairs(mods), Functions: []string{}}
	rights := map[string]FunctionRights{}
	declared := map[string]string{}
	for _, m := range mods {
		c.Lines = append(c.Lines, m.lines()...)
		declared[m.slug] = m.meta.declared().Encode()
		for _, f := range m.fns {
			ref := m.slug + "#" + f.Name
			c.Functions = append(c.Functions, ref)
			rights[ref] = FunctionRights{Needs: sortedSet(f.Needs), Hosts: sortedSet(m.meta.Hosts), Risk: sortedSet(f.Risk), Mutates: f.Mutates}
		}
	}
	for _, p := range pages {
		c.Lines = append(c.Lines, CanLine{Kind: CanPage, What: p})
	}
	slices.SortFunc(c.Lines, func(a, b CanLine) int {
		if d := slices.Index(canOrder, a.Kind) - slices.Index(canOrder, b.Kind); d != 0 {
			return d
		}
		return strings.Compare(a.What+"\x00"+a.To, b.What+"\x00"+b.To)
	})
	c.Lines = slices.Compact(c.Lines)
	slices.Sort(c.Functions)
	b, _ := json.Marshal([]any{c.Lines, c.Functions, rights, declared})
	sum := sha256.Sum256(b)
	c.Hash = hex.EncodeToString(sum[:])
	return c
}

// packModules splits files of the workspace into the skills they make and the pages for visitors among them.
func packModules(files map[string]string) (mods map[workspace.Module]scripthost.Files, pages []string) {
	mods = map[workspace.Module]scripthost.Files{}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if pr, ok := workspace.ProgramAt(p); ok && pr.Kind == workspace.PublicPage {
			pages = append(pages, pr.Name)
			continue
		}
		m, rest, ok := workspace.Split(p)
		if !ok {
			continue
		}
		if mods[m] == nil {
			mods[m] = scripthost.Files{}
		}
		mods[m][rest] = files[p]
	}
	return mods, pages
}

func sortedModules[T any](of map[workspace.Module]T) []workspace.Module {
	return slices.SortedFunc(maps.Keys(of), func(a, b workspace.Module) int { return strings.Compare(a.Dir(), b.Dir()) })
}
