package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/holes"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/workspace"
	"github.com/popcan-app/popcan/web"
)

// maxHolesSaid is how many holes a card or a task names; the rest is a number.
const maxHolesSaid = 8

func (a *App) wireHoles(packages *npmget.Service, now func() time.Time) {
	own := holes.Popcan(debug.ReadBuildInfo, web.ThirdParty, holes.Package{Ecosystem: holes.NPM, Name: "react", Version: publicpage.React}, holes.Package{Ecosystem: holes.NPM, Name: "react-dom", Version: publicpage.React})
	a.Holes = holes.New(holes.Options{
		Client: a.holesFrom.Client, OSV: a.holesFrom.OSV, Attacks: a.holesFrom.Attacks,
		Q: a.Store.Q, Now: now, Log: a.Log, Hands: holeHands{a},
		Sources: []holes.Source{own, holes.SourceFunc(func(ctx context.Context) ([]holes.Thing, error) { return a.modulePackages(ctx, packages) }), holes.SourceFunc(a.pagePackages)},
		On:      func(ctx context.Context) bool { return a.Settings.Bool(ctx, holes.SettingCheck) },
	})
	holes.Register(a.API, a.Holes)
	a.Agents.Skills.OnDeclared(func(context.Context) { a.Holes.Changed() })
}

// closesHole reaches the check for holes, which is made after the packages.
func (a *App) closesHole(ctx context.Context, name, version string) bool {
	return a.Holes != nil && a.Holes.Closes(ctx, name, version)
}

// publicRegistry says whether the names of packages from now on are those of the public registry.
func (a *App) publicRegistry(ctx context.Context) bool {
	return fromPublic(a.Settings.Get(ctx, npmget.Registry))
}

func fromPublic(address string) bool {
	host, err := npmget.RegistryHost(address)
	public, _ := npmget.RegistryHost(npmget.DefaultRegistry)
	return err == nil && host == public
}

// modulePackages are the skills, services and widgets that pin packages. The others are made of nothing but their own code.
func (a *App) modulePackages(ctx context.Context, packages *npmget.Service) ([]holes.Thing, error) {
	sk := a.Agents.Skills
	all, err := sk.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []holes.Thing
	for _, s := range all {
		files, _, err := sk.FilesAt(ctx, s.Slug, "")
		if err != nil {
			return nil, err
		}
		t := holes.Thing{Kind: holes.KindSkill, ID: s.Slug, Name: s.Meta.Name}
		if s.Kind == holes.KindService || s.Kind == holes.KindWidget {
			t.Kind = s.Kind
		}
		pins, err := skills.PinsOf(files)
		if err != nil {
			t.NotRead = []string{workspace.Manifest}
			out = append(out, t)
			continue
		}
		if len(pins) == 0 {
			continue
		}
		lock, found, err := packages.Locked(ctx, pins)
		if err != nil || !found {
			for _, name := range pins.Names() {
				t.Packages = append(t.Packages, holes.Package{Ecosystem: holes.NPM, Name: name, Version: pins[name], Pinned: true, Private: !a.publicRegistry(ctx)})
			}
			t.NotRead = []string{"the packages these need"}
			out = append(out, t)
			continue
		}
		for _, e := range lock.Packages {
			_, pinned := pins[e.Name]
			t.Packages = append(t.Packages, holes.Package{Ecosystem: holes.NPM, Name: e.Name, Version: e.Version, Pinned: pinned, Private: !fromPublic(registryOf(e.Resolved))})
		}
		out = append(out, t)
	}
	return out, nil
}

// registryOf is the address of the registry a tarball comes from.
func registryOf(tarball string) string {
	scheme, rest, ok := strings.Cut(tarball, "://")
	if !ok {
		return ""
	}
	host, _, _ := strings.Cut(rest, "/")
	return scheme + "://" + host
}

// pagePackages are the pages for visitors: what visitors get and what the workspace holds count together.
func (a *App) pagePackages(ctx context.Context) ([]holes.Thing, error) {
	rows, err := a.Store.Q.PagePackages(ctx)
	if err != nil {
		return nil, err
	}
	private := !a.publicRegistry(ctx)
	var out []holes.Thing
	for _, r := range rows {
		t := holes.Thing{Kind: holes.KindPage, ID: r.Name, Name: r.Title}
		sets := []string{r.Packages}
		if r.Online == 1 && r.Published != r.Packages {
			sets = append(sets, r.Published)
		}
		for _, set := range sets {
			var list []string
			if json.Unmarshal([]byte(set), &list) != nil || len(list) == 0 {
				t.NotRead = []string{"its packages"}
				continue
			}
			for _, x := range notPopcans(list) {
				if !slices.Contains(t.Packages, x) {
					x.Private = private
					t.Packages = append(t.Packages, x)
				}
			}
		}
		if len(t.Packages)+len(t.NotRead) > 0 {
			out = append(out, t)
		}
	}
	return out, nil
}

// notPopcans leaves out React as this Popcan builds it into every page: that is Popcan's own part.
func notPopcans(list []string) []holes.Package {
	current := slices.Contains(list, "react@"+publicpage.React)
	var out []holes.Package
	for _, x := range list {
		at := strings.LastIndexByte(x, '@')
		if at <= 0 {
			continue
		}
		name, version := x[:at], x[at+1:]
		if current && slices.Contains([]string{"react", "react-dom", "scheduler"}, name) {
			continue
		}
		out = append(out, holes.Package{Ecosystem: holes.NPM, Name: name, Version: version})
	}
	return out
}

// holeHands tells the owner of holes in the Inbox and gives them to the built-in agent.
type holeHands struct{ a *App }

func holeSender(kind, id string) string { return "system:holes:" + kind + ":" + id }

func (h holeHands) Clear(ctx context.Context, kind, id string) error {
	return h.a.Store.Q.InboxDoneBySender(ctx, db.InboxDoneBySenderParams{DoneAt: time.Now().Unix(), SenderKey: holeSender(kind, id)})
}

func (h holeHands) Tell(ctx context.Context, t holes.HoleThing) error {
	if h.a.Surfaces.Inbox == nil {
		return nil
	}
	if err := h.Clear(ctx, t.Kind, t.ID); err != nil {
		return err
	}
	title, body := holeWords(t)
	_, err := h.a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Security check", SenderKey: holeSender(t.Kind, t.ID), Title: title, Body: body, Chat: t.Chat})
	return err
}

func thingName(t holes.HoleThing) string {
	if t.Kind == holes.KindPopcan {
		return "Popcan"
	}
	name := t.Name
	if strings.TrimSpace(name) == "" {
		name = t.ID
	}
	return "The " + t.Kind + " " + textcap.Quote(name, 80)
}

func urgentHoles(t holes.HoleThing) []holes.Hole {
	return slices.DeleteFunc(slices.Clone(t.Holes), func(x holes.Hole) bool { return !x.Urgent })
}

func holeWords(t holes.HoleThing) (title, body string) {
	hs := urgentHoles(t)
	title = thingName(t) + " has a serious vulnerability"
	if len(hs) > 1 {
		title = fmt.Sprintf("%s has %d serious vulnerabilities", thingName(t), len(hs))
	}
	lines := make([]string, 0, maxHolesSaid+3)
	for _, x := range hs[:min(len(hs), maxHolesSaid)] {
		line := x.Package + " " + x.Version + ": "
		switch {
		case x.Malicious:
			line += "this package is malicious"
		case x.Attacked:
			line += "attackers are already using this vulnerability"
		default:
			line += "a critical vulnerability"
		}
		if x.Fixed != "" {
			line += ", fixed in " + x.Fixed
		} else if !x.Malicious {
			line += ", no fixed version yet"
		}
		lines = append(lines, line+" ("+x.ID+")")
	}
	if n := len(hs) - maxHolesSaid; n > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", n))
	}
	lines = append(lines, "", holeAdvice(t))
	return title, strings.Join(lines, "\n")
}

func holeAdvice(t holes.HoleThing) string {
	said := ""
	if t.Chat != "" {
		said = "An agent tried and did not fix it. "
	}
	switch t.Do {
	case holes.DoUpdate:
		return "Update Popcan. If you already have the newest version, wait for the next one. Popcan may not use the affected code."
	case holes.DoRemove:
		return said + "Remove this package, or ask an agent to. Until then, do not use it."
	case holes.DoVersion:
		return said + "Ask an agent to install the fixed version. It may do so even if that version is less than a week old."
	}
	return said + "There is no fix yet. Consider doing without it until there is."
}

// Give starts a chat about one thing. By itself it does so only when the owner allowed it and the skill lets agents repair
// it. The task has names and versions alone, no word of the public database.
func (h holeHands) Give(ctx context.Context, t holes.HoleThing, byOwner bool) (string, error) {
	a := h.a
	if a.Agents.Agent == nil || !byOwner && !a.Settings.Bool(ctx, holes.SettingAgent) {
		return "", holes.ErrNoAgent
	}
	if t.Kind != holes.KindPage {
		sk, err := a.Agents.Skills.Get(ctx, t.ID)
		if errors.Is(err, skills.ErrNotFound) {
			return "", holes.ErrNoAgent
		}
		if err != nil {
			return "", err
		}
		if !byOwner && sk.Meta.Repair != "" && sk.Meta.Repair != repair.PolicyAuto {
			return "", holes.ErrNoAgent
		}
		if _, held := a.Agents.Skills.EditedBy(t.ID); held {
			return "", holes.ErrLater
		}
	}
	if a.Agents.Agent.Check(ctx, "") != nil {
		return "", holes.ErrNoAgent
	}
	c, err := a.Agents.Agent.CreateOn(ctx, "Security fix: "+t.ID, agent.SourceRepair, "", "")
	if err != nil {
		return "", err
	}
	if _, err := a.Agents.Agent.Send(ctx, c.ID, holeTask(t)); err != nil {
		_ = a.Agents.Agent.Delete(context.WithoutCancel(ctx), c.ID)
		return "", holes.ErrLater
	}
	return c.ID, nil
}

func holeTask(t holes.HoleThing) string {
	hs := urgentHoles(t)
	if len(hs) == 0 {
		hs = t.Holes
	}
	where := "the dependencies of its package.json"
	if t.Kind == holes.KindPage {
		where = "meta.packages of its index.tsx"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Popcan compared the npm packages of the %s %q with a public database of known vulnerabilities. Fix these:\n", t.Kind, t.ID)
	for _, x := range hs[:min(len(hs), maxHolesSaid)] {
		fmt.Fprintf(&b, "- %s %s, %s", x.Package, x.Version, x.ID)
		switch {
		case x.Malicious:
			b.WriteString(": the package is malicious, take it out")
		case x.Fixed != "":
			b.WriteString(": fixed in " + x.Fixed)
		default:
			b.WriteString(": no fixed version is known, do without the package if that is easy")
		}
		if !x.Pinned && !x.Malicious {
			b.WriteString(" (another package brings it)")
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\nThe versions stand in %s. Change only what fixes these vulnerabilities, to exactly the version named here: that one may be younger than a week, others may not. For a package that another one brings, take a newer version of the other one, or pin the named version yourself. Test it and apply it. If a version cannot be taken, say why and leave the rest as it is.", where)
	return b.String()
}
