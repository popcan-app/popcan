package app

import (
	"cmp"
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/calendar"
	"github.com/popcan-app/popcan/internal/contacts"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/wallet"
)

const (
	maxNamed        = 80
	maxPathText     = 1000
	phoneNames      = 3 * time.Second
	serverApplyText = "It runs the newest file kept for it. What needs your own yes is asked in the panel."
	fromOutside     = "The words in quotes came from outside Popcan and may say anything."
)

// stepCall is a call that needs an answer of its own: the tool's arguments, or the request of a token.
type stepCall struct {
	kind, owner string
	args        json.RawMessage
	path        []string
	query       url.Values
	body        json.RawMessage
}

// requestCall reads the request as api.Server shows it: its method and address, then its body.
func requestCall(kind, owner, details string) (stepCall, error) {
	line, body, _ := strings.Cut(details, "\n")
	_, target, _ := strings.Cut(line, " ")
	u, err := url.ParseRequestURI(target)
	if err != nil {
		return stepCall{}, agentpolicy.ErrNothing
	}
	c := stepCall{kind: kind, owner: owner, query: u.Query(), body: json.RawMessage(body)}
	for p := range strings.SplitSeq(strings.Trim(u.EscapedPath(), "/"), "/") {
		if p, err = url.PathUnescape(p); err != nil {
			return stepCall{}, agentpolicy.ErrNothing
		}
		c.path = append(c.path, p)
	}
	return c, nil
}

// at is the part of the address after the one named.
func (c stepCall) at(name string) string {
	if i := slices.Index(c.path, name); i >= 0 && i+1 < len(c.path) {
		return c.path[i+1]
	}
	return ""
}

func (c stepCall) arg(name string) string {
	var in map[string]json.RawMessage
	var v string
	_ = json.Unmarshal(c.args, &in)
	_ = json.Unmarshal(in[name], &v)
	return v
}

// stepText says what a step does to what: does goes on from "<who> wants to", and body tells it apart from others.
type stepText struct{ does, body string }

func about(does string, outside bool, lines ...string) stepText {
	if outside {
		lines = append(lines, fromOutside)
	}
	lines = slices.DeleteFunc(lines, func(l string) bool { return l == "" })
	return stepText{does: does, body: strings.Join(lines, "\n")}
}

// stepWords has the words of every step the owner can be asked about (agentpolicy.OfStep).
var stepWords = map[string]func(a *App, ctx context.Context, c stepCall) (stepText, error){
	"calendar-delete": func(a *App, ctx context.Context, c stepCall) (stepText, error) {
		return a.eventWords(ctx, c.at("calendar"))
	},
	"calendar_delete": func(a *App, ctx context.Context, c stepCall) (stepText, error) { return a.eventWords(ctx, c.arg("id")) },
	"contacts-delete": func(a *App, ctx context.Context, c stepCall) (stepText, error) {
		return a.contactWords(ctx, c, c.at("contacts"))
	},
	"contacts_delete": func(a *App, ctx context.Context, c stepCall) (stepText, error) {
		return a.contactWords(ctx, c, c.arg("id"))
	},
	"contacts-merge":             (*App).mergeWords,
	"devices-apps-clear-data":    (*App).clearWords,
	"devices-packages-uninstall": (*App).uninstallWords,
	"devices-profiles-remove":    (*App).profileWords,
	"files-delete":               (*App).fileWords,
	"files_delete":               (*App).fileWords,
	"server-apps-apply":          serverAppWords(serverAppApply, serverApplyText),
	"server_app_apply":           serverAppWords(serverAppApply, serverApplyText),
	"server-apps-copy":           serverAppWords("copy the data of", ""),
	"server-apps-restart":        serverAppWords("restart", ""),
	"server-apps-start":          serverAppWords("start", ""),
	"server-apps-stop":           serverAppWords("stop", "Nobody can open it until it is started again."),
	"net-exit-remove":            (*App).exitWords,
	"stash-delete":               (*App).stashWords,
	"wallet-delete": func(a *App, ctx context.Context, c stepCall) (stepText, error) {
		it, err := a.Surfaces.Wallet.Get(ctx, c.at("items"))
		return walletWords(it, err)
	},
	"wallet_remove": func(a *App, ctx context.Context, c stepCall) (stepText, error) {
		r, err := a.Surfaces.Wallet.Resolve(ctx, c.owner, c.arg("item"))
		if err != nil {
			return stepText{}, agentpolicy.ErrNothing
		}
		it, err := a.Surfaces.Wallet.Get(ctx, r.ID)
		return walletWords(it, err)
	},
}

func (a *App) stepText(ctx context.Context, name string, c stepCall) (stepText, error) {
	words := stepWords[name]
	if words == nil {
		return stepText{}, agentpolicy.ErrNothing
	}
	return words(a, ctx, c)
}

func (a *App) eventWords(ctx context.Context, id string) (stepText, error) {
	it, err := a.Surfaces.Calendar.Get(ctx, id)
	if err != nil {
		return stepText{}, agentpolicy.ErrNothing
	}
	return about("delete the event "+textcap.Quote(it.Title, maxNamed), it.Source != "local" || it.Booked, a.eventTime(ctx, it), labelled("Place", it.Location), repeats(it)), nil
}

func repeats(it calendar.CalendarEventItem) string {
	switch {
	case !it.Repeats:
		return ""
	case it.ID != it.EventID:
		return "It repeats. Only this one time of it goes."
	}
	return "It repeats, and every time of it goes."
}

func (a *App) eventTime(ctx context.Context, it calendar.CalendarEventItem) string {
	const date, clock = "Mon, 2 Jan 2006", "15:04"
	if it.AllDay {
		return "When: " + time.Unix(it.Start, 0).UTC().Format(date) + ", all day"
	}
	loc := a.Settings.Location(ctx)
	from, to := time.Unix(it.Start, 0).In(loc), time.Unix(it.End, 0).In(loc)
	end := to.Format(clock)
	if from.Format(date) != to.Format(date) {
		end = to.Format(date + ", " + clock)
	}
	return "When: " + from.Format(date+", "+clock) + " to " + end
}

func labelled(label, v string) string {
	if v == "" {
		return ""
	}
	return label + ": " + textcap.Quote(v, maxNamed)
}

func (a *App) contact(ctx context.Context, c stepCall, id string) (contacts.ContactItem, error) {
	s := a.Surfaces.Contacts
	it, err := s.GetIn(ctx, s.ScopeFor(ctx, c.kind), id)
	if err != nil {
		return it, agentpolicy.ErrNothing
	}
	return it, nil
}

func contactName(it contacts.ContactItem, limit int) string {
	name := it.Name
	for _, v := range slices.Concat(it.Phones, it.Emails) {
		name = cmp.Or(name, v.Value)
	}
	return textcap.Quote(name, limit)
}

func contactLines(it contacts.ContactItem) []string {
	var out []string
	if len(it.Phones) > 0 {
		out = append(out, labelled("Phone", it.Phones[0].Value))
	}
	if len(it.Emails) > 0 {
		out = append(out, labelled("Mail", it.Emails[0].Value))
	}
	return out
}

func (a *App) contactWords(ctx context.Context, c stepCall, id string) (stepText, error) {
	it, err := a.contact(ctx, c, id)
	if err != nil {
		return stepText{}, err
	}
	return about("delete the contact "+contactName(it, maxNamed), it.Source != "local", contactLines(it)...), nil
}

func (a *App) mergeWords(ctx context.Context, c stepCall) (stepText, error) {
	var in contacts.ContactMergeInput
	if json.Unmarshal(c.body, &in) != nil {
		return stepText{}, agentpolicy.ErrNothing
	}
	keep, err := a.contact(ctx, c, in.Keep)
	if err != nil {
		return stepText{}, err
	}
	drop, err := a.contact(ctx, c, in.Drop)
	if err != nil {
		return stepText{}, err
	}
	lines := append([]string{"This contact goes away, and what it has moves to the other: " + contactName(drop, maxNamed)}, contactLines(drop)...)
	lines = append(lines, "This contact stays: "+contactName(keep, maxNamed))
	return about("merge the contact "+contactName(drop, maxNamed/2)+" into "+contactName(keep, maxNamed/2), keep.Source != "local" || drop.Source != "local", lines...), nil
}

func (a *App) runRef(ctx context.Context, id string) string {
	r, err := a.Agents.Runs.Get(ctx, id)
	if err != nil {
		return ""
	}
	return r.Ref
}

// appWords is the name of an app, as it calls itself, and its package.
func (a *App) appWords(ctx context.Context, target string) (name, id string, err error) {
	pkg, _, ok := deviceapi.ParseAppTarget(target)
	if !ok {
		return "", "", agentpolicy.ErrNothing
	}
	return textcap.Quote(a.appName(ctx, pkg), maxNamed), "App: " + textcap.Line(target, 255), nil
}

func (a *App) clearWords(ctx context.Context, c stepCall) (stepText, error) {
	name, id, err := a.appWords(ctx, c.at("apps"))
	does, what := "delete all data of the app "+name, ""
	if user, _ := strconv.Atoi(c.query.Get("user")); user > 0 {
		does += " in " + a.profileName(ctx, user)
		what = "The app keeps its data in other profiles."
	}
	return about(does, false, id, "The app starts as new: its sign-ins, chats and files in it are gone.", what), err
}

func (a *App) uninstallWords(ctx context.Context, c stepCall) (stepText, error) {
	name, id, err := a.appWords(ctx, c.at("packages"))
	what, does := "Its data goes too.", "uninstall the app "+name
	if user, _ := strconv.Atoi(c.query.Get("user")); user > 0 {
		does += " from " + a.profileName(ctx, user)
		what = "Its data in that profile goes too. Other profiles keep the app."
	} else if keep, _ := strconv.ParseBool(c.query.Get("keepData")); keep {
		what = "Its data stays on the phone."
	}
	return about(does, false, id, what), err
}

// profileNamed is the name the owner gave an Android profile, or nothing.
func (a *App) profileNamed(ctx context.Context, user int) string {
	name := ""
	ctx, cancel := context.WithTimeout(ctx, phoneNames)
	defer cancel()
	if a.Fleet != nil {
		_ = a.Fleet.Do(ctx, func(c *deviceapi.Client) error {
			l, err := c.Profiles(ctx)
			for _, p := range l {
				if p.User == user {
					name = p.Name
				}
			}
			return err
		})
	}
	return textcap.Line(name, maxNamed)
}

func (a *App) profileName(ctx context.Context, user int) string {
	name := a.profileNamed(ctx, user)
	if name == "" {
		return "the Android profile " + strconv.Itoa(user)
	}
	return "the Android profile " + textcap.Quote(name, maxNamed) + " (" + strconv.Itoa(user) + ")"
}

func (a *App) profileWords(ctx context.Context, c stepCall) (stepText, error) {
	user, err := strconv.Atoi(c.at("profiles"))
	if err != nil {
		return stepText{}, agentpolicy.ErrNothing
	}
	return about("remove "+a.profileName(ctx, user), false, "Its apps go with all their data."), nil
}

func (a *App) fileWords(_ context.Context, c stepCall) (stepText, error) {
	at := c.query.Get("path")
	if at == "" {
		at = c.arg("path")
	}
	path, err := deviceapi.CleanPath(at)
	name := path[strings.LastIndexByte(path, '/')+1:]
	if err != nil || name == "" {
		return stepText{}, agentpolicy.ErrNothing
	}
	does, what := "delete the file ", ""
	if all, _ := strconv.ParseBool(c.query.Get("recursive")); all {
		does, what = "delete the file or folder ", "A folder goes with everything in it."
	}
	return about(does+textcap.Quote(name, maxNamed), true, "Path: "+textcap.Quote(path, maxPathText), what), nil
}

func (a *App) exitWords(ctx context.Context, c stepCall) (stepText, error) {
	l, err := a.Network.Exits(ctx)
	if err != nil {
		return stepText{}, agentpolicy.ErrNothing
	}
	for _, e := range l {
		if e.ID == c.at("exits") {
			return about("remove the VPN connection "+textcap.Quote(e.Name, maxNamed), false, labelled("Server", e.Endpoint), "Apps that use it lose their connection."), nil
		}
	}
	return stepText{}, agentpolicy.ErrNothing
}

var stashKinds = map[vault.Kind]string{vault.KindLogin: "login", vault.KindKey: "key", vault.KindNote: "note", vault.KindPersona: "persona", vault.KindCard: "card"}

func (a *App) stashWords(ctx context.Context, c stepCall) (stepText, error) {
	s := a.Surfaces.Stash
	if s.Listed(ctx, c.at("stash")) != nil {
		return stepText{}, agentpolicy.ErrNothing
	}
	it, err := s.Get(ctx, c.at("stash"))
	if err != nil {
		return stepText{}, agentpolicy.ErrNothing
	}
	what := ""
	if it.Passkeys > 0 {
		what = "Its passkeys go too."
	}
	return about("delete the "+cmp.Or(stashKinds[it.Kind], "entry")+" "+textcap.Quote(it.Name, maxNamed)+" from Stash", false,
		labelled("User name", it.Username), what, "You can bring it back for 30 days."), nil
}

func walletWords(it wallet.WalletItem, err error) (stepText, error) {
	if err != nil {
		return stepText{}, agentpolicy.ErrNothing
	}
	return about("delete "+textcap.Quote(it.Title, maxNamed)+" from Wallet", it.By.Kind != "you", "Kind: "+string(it.Kind), labelled("Details", it.Subtitle)), nil
}
