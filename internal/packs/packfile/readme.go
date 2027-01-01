package packfile

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	// Made is the first line of a README nobody edits.
	Made = "<!-- Made by Popcan from the files of this folder. Do not edit. -->"

	listBegin   = "<!-- packs: written by Popcan, do not edit -->"
	listEnd     = "<!-- end of packs -->"
	iconsBegin  = "-- icons: written by Popcan, do not edit --"
	iconsEnd    = "-- end of icons --"
	noAccounts  = "It has no accounts of its own. Whoever you let in can change everything in it. At first that is only you."
	megaInAGiga = 1000
)

var (
	// ErrMarks says that a text has no place for a made list.
	ErrMarks = errors.New("packfile: the marks around the list are missing")

	entity    = regexp.MustCompile(`&([#A-Za-z0-9])`)
	listStart = regexp.MustCompile(`^([0-9]+)([.)])( |$)`)
	inLink    = strings.NewReplacer("(", "%28", ")", "%29", "|", "%7C", "[", "%5B", "]", "%5D")
	inText    = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "|", `\|`, "~", `\~`, "$", `\$`)
)

// md writes the words of a stranger so that they stay words in Markdown.
func md(s string) string {
	s = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, s)
	s = entity.ReplaceAllString(inText.Replace(s), `\&$1`)
	if s != "" && strings.ContainsRune("#+-=", rune(s[0])) {
		return `\` + s
	}
	return listStart.ReplaceAllString(s, `$1\$2$3`)
}

func to(name, address string) string { return "[" + name + "](" + inLink.Replace(address) + ")" }

type writing struct{ strings.Builder }

func (w *writing) line(format string, args ...any) { fmt.Fprintf(w, format+"\n", args...) }

func (w *writing) section(title string, lines []string) {
	if len(lines) > 0 {
		w.line("\n## %s\n\n%s", title, strings.Join(lines, "\n"))
	}
}

// Readme is README.md of a pack. names are those of the packs beside it by their ids.
func Readme(h Header, files map[string][]byte, names map[string]string) []byte {
	s := stackOf(files[ComposeFile])
	w := &writing{}
	w.line("%s", Made)
	if _, ok := files[IconFile]; ok {
		w.line("\n<img src=\"%s\" width=\"96\" alt=\"\">", IconFile)
	}
	w.line("\n# %s\n\n%s", md(h.Name), md(h.Text))
	if h.Server != nil && len(h.Server.Does) > 0 {
		w.line("")
		for _, x := range h.Server.Does {
			w.line("- %s", md(x))
		}
	}
	w.choices(h, s)
	var steps []string
	for i, x := range h.Steps {
		steps = append(steps, fmt.Sprintf("%d. %s", i+1, md(x)))
	}
	w.section("First steps", steps)
	know := listed(h.Know)
	if h.Server != nil {
		if h.Server.Phones != "" {
			know = append(know, "- "+md(h.Server.Phones))
		}
		if s.Popcan.First == "none" {
			know = append(know, "- "+noAccounts)
		}
		w.section("Good to know", know)
		w.section("What it may reach", reaches(h.Server.Reach))
	} else {
		w.section("Good to know", know)
	}
	w.section("What it needs", needs(h, s))
	w.section("Goes well with", beside(h.GoesWith, names))
	w.section("Similar apps", beside(h.Similar, names))
	w.makers(h)
	w.inside(files, s)
	w.line("\nVersion %d.", h.Version)
	return []byte(w.String())
}

// beside are other packs with a sentence about each. names has those that are there.
func beside(packs, names map[string]string) (out []string) {
	for _, id := range slices.Sorted(maps.Keys(packs)) {
		name := id
		if names[id] != "" {
			name = to(md(names[id]), "../"+id+"/"+ReadmeFile)
		}
		out = append(out, fmt.Sprintf("- %s: %s", name, md(packs[id])))
	}
	return out
}

func listed(texts []string) (out []string) {
	for _, x := range texts {
		out = append(out, "- "+md(x))
	}
	return out
}

func (s stack) programs(h Header, has func(service string) bool) (out []string) {
	for _, m := range h.Server.MadeBy {
		if has(s.runsIn(m)) {
			out = append(out, md(m.Name))
		}
	}
	return out
}

func (w *writing) choices(h Header, s stack) {
	if h.Server == nil || len(s.Popcan.Parts.names) == 0 {
		return
	}
	w.line("\n## What you can switch on and off\n\n| | What it does | At first | Program |\n|---|---|---|---|")
	parts := s.Popcan.Parts.by
	called := func(id string) string {
		if parts[id].Name != "" {
			return md(parts[id].Name)
		}
		return md(id)
	}
	var wants []string
	for _, id := range s.Popcan.Parts.names {
		first := "off"
		if parts[id].Default {
			first = "on"
		}
		w.line("| %s | %s | %s | %s |", called(id), md(parts[id].Text), first, strings.Join(s.programs(h, func(service string) bool { return slices.Contains(s.of(service), id) }), ", "))
		if of := parts[id].Needs; len(of) > 0 {
			var others []string
			for _, o := range of {
				others = append(others, called(o))
			}
			wants = append(wants, called(id)+" needs "+either(others)+".")
		}
	}
	var last []string
	if len(wants) > 0 {
		last = append(last, strings.Join(wants, " "))
	}
	if always := s.always(h); len(h.Server.MadeBy) > 1 && len(always) > 0 {
		last = append(last, "Always there: "+strings.Join(always, ", ")+".")
	}
	if len(last) > 0 {
		w.line("\n%s", strings.Join(last, "\n"))
	}
}

// always are the pages and programs nobody can switch off.
func (s stack) always(h Header) (out []string) {
	shownAt := map[string]bool{}
	add := func(service, title string) {
		if title == "" || len(s.of(service)) > 0 {
			return
		}
		shownAt[service] = true
		if of := s.programs(h, func(x string) bool { return x == service }); len(of) > 0 && !slices.Contains(of, md(title)) {
			title = md(title) + " (" + strings.Join(of, ", ") + ")"
		} else {
			title = md(title)
		}
		out = append(out, title)
	}
	add(s.Popcan.Web.Service, s.Popcan.Web.Title)
	for _, name := range s.Popcan.Pages.names {
		add(name, s.Popcan.Pages.by[name].Title)
	}
	return append(out, s.programs(h, func(x string) bool { return x != "" && !shownAt[x] && len(s.of(x)) == 0 })...)
}

func either(of []string) string {
	if len(of) == 1 {
		return of[0]
	}
	return strings.Join(of[:len(of)-1], ", ") + " or " + of[len(of)-1]
}

func reaches(of map[string]string) (out []string) {
	add := func(key, name string) {
		if of[key] != "" {
			out = append(out, "- "+name+": "+md(of[key]))
		}
	}
	add("internet", "The internet")
	add("outside", "Visitors from outside your home, without Popcan's sign-in")
	add("own", "Its own files")
	add("shared:.", "All shared folders")
	for _, kind := range [][2]string{{"shared:", "The shared folder "}, {"app:", "The app "}} {
		for _, key := range slices.Sorted(maps.Keys(of)) {
			if name, ok := strings.CutPrefix(key, kind[0]); ok && name != "." {
				add(key, kind[1]+md(name))
			}
		}
	}
	return out
}

func size(mega int64) string {
	if mega < megaInAGiga {
		return fmt.Sprintf("%d MB", mega)
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(mega)/megaInAGiga), ".0") + " GB"
}

func needs(h Header, s stack) (out []string) {
	if h.App != nil {
		var tried []string
		for _, t := range h.App.Tried {
			tried = append(tried, md(t.Version))
		}
		out = append(out, "- The app "+md(h.App.Package)+" on the phone")
		if len(tried) > 0 {
			out = append(out, "- One of the versions it was tried with, or a newer one: "+strings.Join(tried, ", "))
		}
	}
	if h.Server == nil {
		return out
	}
	var all int64
	for _, n := range h.Server.Download {
		all += n
	}
	with := ""
	if len(s.Popcan.Parts.names) > 0 {
		with = " with everything on"
	}
	out = append(out, fmt.Sprintf("- %s to download%s, and %s on the disk to begin with", size(all), with, size(h.Server.Disk)))
	switch of := slices.Sorted(slices.Values(h.Server.Processors)); len(of) {
	case 0:
	case 1:
		out = append(out, "- A server with a processor of the type "+md(of[0]))
	default:
		out = append(out, "- Any usual server ("+md(strings.Join(of, " or "))+")")
	}
	return out
}

func (w *writing) makers(h Header) {
	if h.Server == nil || len(h.Server.MadeBy) == 0 {
		return
	}
	w.line("\n## Who makes it\n")
	links := func(m MadeBy) string {
		if m.Site == "" {
			return to("Source", m.Code)
		}
		return to("Page", m.Site) + ", " + to("source", m.Code)
	}
	belongs := "The names and logos belong to the makers of the programs. This pack only installs them and has no part in them."
	if of := h.Server.MadeBy; len(of) == 1 {
		belongs = "The name and the logo belong to the maker of the program. This pack only installs it and has no part in it."
		w.line("%s is made by %s under the licence %s. %s.", md(of[0].Name), md(of[0].Maker), md(of[0].Licence), links(of[0]))
	} else {
		w.line("| Program | Made by | Licence | |\n|---|---|---|---|")
		for _, m := range of {
			w.line("| %s | %s | %s | %s |", md(m.Name), md(m.Maker), md(m.Licence), links(m))
		}
	}
	w.line("\n%s", belongs)
}

func (w *writing) inside(files map[string][]byte, s stack) {
	runs := "What runs"
	if len(s.Popcan.Parts.names) > 0 {
		runs = "What runs, and what can be switched on and off"
	}
	w.line("\n## In this folder\n\n| File | What it is |\n|---|---|")
	for _, x := range [][2]string{
		{File, "What people see in the shop"},
		{ComposeFile, runs},
		{SetupFile, "What Popcan does in the app after the start"},
		{FilesFolder, "Files the programs start with"},
		{workspace.Apps, "Skills for an app on the phone"},
		{workspace.Sites, "Skills for websites"},
		{workspace.Workflows, "Skills that need no app of their own"},
		{workspace.Widgets, "Widgets for Home"},
		{workspace.Services, "Services for agents and programs"},
		{workspace.Public, "Pages for visitors"},
		{TakesFolder, "Recorded runs that test the code"},
		{TestFile, "How a machine tries it"},
	} {
		_, ok := files[x[0]]
		if ok || len(below(files, x[0])) > 0 {
			w.line("| %s | %s |", to(x[0], x[0]), x[1])
		}
	}
}

// List is the list of packs for the front README, by what somebody looks for.
func List(packs []Pack) string {
	groups := map[string][]string{}
	for _, p := range slices.SortedFunc(slices.Values(packs), func(a, b Pack) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) }) {
		line := "- " + to(md(p.Name), Folder+"/"+p.ID+"/"+ReadmeFile) + ": " + md(p.Text)
		group := "other"
		switch {
		case p.App != nil:
			group = "apps on the phone"
		case p.Server != nil:
			group = p.Server.Purpose
			var parts []string
			of := stackOf(p.Files[ComposeFile]).Popcan.Parts
			for _, id := range of.names {
				parts = append(parts, md(of.by[id].Name))
			}
			if len(parts) > 0 {
				line += " With parts: " + strings.Join(parts, ", ") + "."
			}
		}
		groups[group] = append(groups[group], line)
	}
	var out []string
	for _, g := range slices.Concat(Purposes, []string{"apps on the phone", "other"}) {
		if len(groups[g]) > 0 {
			out = append(out, "### "+strings.ToUpper(g[:1])+g[1:]+"\n\n"+strings.Join(groups[g], "\n")+"\n")
		}
	}
	return strings.Join(out, "\n")
}

// Icons are the lines of NOTICE that say where each icon comes from.
func Icons(packs []Pack) string {
	var out strings.Builder
	for _, p := range slices.SortedFunc(slices.Values(packs), func(a, b Pack) int { return strings.Compare(a.ID, b.ID) }) {
		if _, ok := p.Files[IconFile]; !ok {
			continue
		}
		for _, o := range p.From {
			if strings.Contains(o.What, IconFile) {
				fmt.Fprintf(&out, "%s/%s/%s\n  %s\n", Folder, p.ID, IconFile, o.Address)
			}
		}
	}
	return out.String()
}

// Lists puts both lists between their marks in the front README and in NOTICE.
func Lists(readme, notice []byte, packs []Pack) (newReadme, newNotice []byte, err error) {
	if newReadme, err = between(readme, listBegin, listEnd, "\n"+List(packs)+"\n"); err != nil {
		return nil, nil, fmt.Errorf("%w in %s: %s and %s", err, ReadmeFile, listBegin, listEnd)
	}
	if newNotice, err = between(notice, iconsBegin, iconsEnd, Icons(packs)); err != nil {
		return nil, nil, fmt.Errorf("%w in NOTICE: %s and %s", err, iconsBegin, iconsEnd)
	}
	return newReadme, newNotice, nil
}

func between(text []byte, begin, end, body string) ([]byte, error) {
	before, rest, ok := strings.Cut("\n"+string(text), "\n"+begin+"\n")
	_, after, closed := strings.Cut("\n"+rest, "\n"+end+"\n")
	if !ok || !closed {
		return nil, ErrMarks
	}
	return []byte((before + "\n" + begin + "\n" + body + end + "\n" + after)[1:]), nil
}
