package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	knownContact = "contact"
	knownAddress = "address"
	knownLogin   = "login"
	knownDevice  = "device"

	minStreet = 5
)

func (a *App) newSharer(svc *packs.Service, out packs.Out) *packs.Sharer {
	x := packs.NewSharer(svc, packs.ShareOptions{Tries: packTries{a}, Out: out, Where: a.packWhere, Known: a.knownPrivate})
	a.closers = append(a.closers, x.Close)
	return x
}

func (a *App) packWhere(_ context.Context, slug string) ([]string, error) {
	v, err := a.Agents.Skills.Repo().View("")
	if err != nil {
		return nil, err
	}
	if dirs := v.Files.Folders(slug); len(dirs) > 0 {
		return dirs, nil
	}
	if dir := workspace.Server + "/" + slug; len(v.Files.Under(dir)) > 0 {
		return []string{dir}, nil
	}
	return nil, nil
}

type packTries struct{ a *App }

// Try runs a function as Popcan runs any, with the rights of who asked. It stops before it pays, sends or deletes.
func (t packTries) Try(ctx context.Context, by skills.Caller, label, ref string, params json.RawMessage) (work, run string, err error) {
	by.Draft = ""
	svc := t.a.Agents.Runs
	r, err := svc.Submit(ctx, runs.Request{Ref: ref, Params: params, Caller: by, CallerLabel: label, DryRun: true, Scratch: true})
	if err != nil {
		return "", "", err
	}
	id := r.ID
	if r, err = svc.Wait(ctx, id, packRunFor); err == nil && r.Status == runs.StatusDone {
		return r.Work, r.ID, nil
	}
	if err == nil && r.Status == runs.StatusFailed {
		return "", "", fmt.Errorf("app: %s", r.Error)
	}
	_, stopped := svc.Cancel(context.WithoutCancel(ctx), id)
	if err == nil && stopped != nil {
		t.a.Log.Debug("a run for a take was not stopped", "run", id, "error", stopped)
	}
	return "", "", errors.Join(err, errors.New("app: the function did not end; it waits for something or takes too long"))
}

func (t packTries) Take(ctx context.Context, work, run string) (takes.Take, error) {
	return t.a.Agents.Skills.Take(ctx, work, run)
}

// known gathers what a pack must not tell. None of it leaves this process.
type known struct{ list []takes.Private }

func (k *known) add(kind string, texts ...string) {
	for _, s := range texts {
		if s = strings.TrimSpace(s); s != "" {
			k.list = append(k.list, takes.Private{Kind: kind, Text: s})
		}
	}
}

// address adds an address whole and by its lines with a number, since code seldom has all of it.
func (k *known) address(s string) {
	k.add(knownAddress, strings.Join(strings.Fields(s), " "))
	for line := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == '\n' || r == ',' || r == ';' }) {
		if line = strings.TrimSpace(line); len(line) >= minStreet && strings.ContainsAny(line, "0123456789") {
			k.add(knownAddress, line)
		}
	}
}

func (k *known) host(origins ...string) {
	for _, s := range origins {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			s = u.Hostname()
		}
		if s != "localhost" {
			k.add(knownAddress, s)
		}
	}
}

func (a *App) knownPrivate(ctx context.Context) ([]takes.Private, error) {
	k := &known{}
	for _, gather := range []func(context.Context, *known) error{a.knownStash, a.knownContacts, a.knownMail, a.knownPeople, a.knownPlaces} {
		if err := gather(ctx, k); err != nil {
			return nil, err
		}
	}
	a.knownPhone(ctx, k)
	return k.list, nil
}

// knownStash leaves the titles of logins and keys out: they are names of apps and sites, which the code of a pack is full of.
func (a *App) knownStash(ctx context.Context, k *known) error {
	for next := ""; ; {
		res, err := a.Surfaces.Stash.List(ctx, "", "", "", "", next, 0)
		if err != nil {
			return err
		}
		for _, it := range res.Items {
			k.add(knownLogin, it.Username, it.Email)
			if it.Kind == vault.KindLogin || it.Kind == vault.KindKey {
				continue
			}
			k.add(knownLogin, it.Name)
			if it.Kind != vault.KindPersona {
				continue
			}
			e, err := a.Surfaces.Stash.Get(ctx, it.ID)
			if err != nil {
				return err
			}
			if p := e.Persona; p != nil {
				k.persona(*p)
			}
		}
		if next = res.Next; next == "" {
			return nil
		}
	}
}

func (k *known) persona(p vault.StashPersona) {
	k.add(knownContact, p.Name, p.Birthday)
	for _, x := range p.Emails {
		k.add(takes.KindMail, x.Value)
	}
	for _, x := range p.Phones {
		k.add(takes.KindNumber, x.Value)
	}
	for _, x := range p.Addresses {
		k.address(strings.Join([]string{x.Street, strings.TrimSpace(x.PostalCode + " " + x.City)}, "\n"))
	}
	for _, x := range append(p.Extra, p.Pickups...) {
		k.add(knownContact, x.Value)
	}
}

func (a *App) knownContacts(ctx context.Context, k *known) error {
	for next := ""; ; {
		res, err := a.Surfaces.Contacts.List(ctx, "", false, next, 0)
		if err != nil {
			return err
		}
		for _, c := range res.Items {
			k.contact(c)
		}
		if next = res.Next; next == "" {
			return nil
		}
	}
}

func (k *known) contact(c contacts.ContactItem) {
	k.add(knownContact, c.Name)
	if c.Given != "" && c.Family != "" {
		k.add(knownContact, c.Given+" "+c.Family, c.Family+" "+c.Given, c.Family)
	}
	k.add(takes.KindGiven, c.Given)
	for _, x := range c.Phones {
		k.add(takes.KindNumber, x.Value)
	}
	for _, x := range c.Emails {
		k.add(takes.KindMail, x.Value)
	}
	for _, x := range c.Addresses {
		k.address(x.Value)
	}
}

func (a *App) knownMail(ctx context.Context, k *known) error {
	if a.Surfaces.Mail != nil {
		all, err := a.Surfaces.Mail.Accounts(ctx)
		if err != nil {
			return err
		}
		for _, m := range all.Items {
			k.add(takes.KindMail, m.Address)
			k.add(knownContact, m.DisplayName)
		}
	}
	if a.Surfaces.Numbers == nil {
		return nil
	}
	lines, err := a.Surfaces.Numbers.Overview(ctx)
	if err != nil {
		return err
	}
	for _, l := range lines.Lines {
		k.add(takes.KindNumber, l.Number)
	}
	return nil
}

func (a *App) knownPeople(ctx context.Context, k *known) error {
	k.add(knownContact, a.Settings.Get(ctx, "server.ownerName"))
	if a.serverSide.people == nil {
		return nil
	}
	all, err := a.serverSide.people.List(ctx)
	for _, p := range all {
		k.add(knownContact, p.Name)
		k.add(takes.KindMail, p.Email)
	}
	return err
}

func (a *App) knownPlaces(ctx context.Context, k *known) error {
	k.host(a.Settings.Get(ctx, "server.origin"), a.Settings.Get(ctx, "server.pagesOrigin"), a.Settings.Get(ctx, "server.appsOrigin"), a.Settings.Get(ctx, "calls.publicAddress"))
	if s := a.Settings.Get(ctx, "server.name"); s != "Popcan" {
		k.add(knownDevice, s)
	}
	if a.tunnel == nil {
		return nil
	}
	t, err := a.tunnel.Status(ctx)
	k.host(t.Zone, t.Panel, t.Pages)
	return err
}

// knownPhone adds the names of profiles while the phone is there; they are said to be on it nowhere else.
func (a *App) knownPhone(ctx context.Context, k *known) {
	if a.Fleet == nil || !a.Fleet.Ready() {
		return
	}
	ctx, stop := context.WithTimeout(ctx, packLanguageWait)
	defer stop()
	err := a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureProfiles) {
			return nil
		}
		all, err := c.Profiles(ctx)
		for _, p := range all {
			if p.User != 0 {
				k.add(knownDevice, p.Name)
			}
		}
		return err
	})
	if err != nil {
		a.Log.Debug("the names of profiles are not known", "error", err)
	}
}
