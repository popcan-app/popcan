package declare

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/textcap"
)

var ErrInvalid = errors.New("declare: invalid declaration")

// Files are the files of a skill that may declare. Only what they export counts.
var Files = []string{"stash.ts", "network.ts", "media.ts", "backup.ts", "tasks.ts"}

const (
	MaxRaw        = 64 << 10
	MaxItems      = 64
	MaxSlots      = 16
	MaxFields     = 8
	MaxPlaces     = 8
	MaxGlobs      = 32
	MaxPaths      = 32
	MaxBrowser    = 8
	MaxHooks      = 8
	maxTitle      = 80
	maxReason     = 300
	maxPath       = 512
	maxField      = 60
	MinDisplay    = 240
	MaxDisplay    = 4096
	MinDPI        = 72
	MaxDPI        = 640
	MaxFPS        = 120
	tag           = "__popcan"
	KindAccount   = "account"
	KindSecret    = "secret"
	KindCard      = "card"
	kindNetwork   = "network"
	kindMedia     = "media"
	kindBackup    = "backup"
	Cellular      = "cellular"
	WiFi          = "wifi"
	Offline       = "offline"
	WhenBlock     = "block"
	WhenDirect    = "direct"
	WhenWait      = "wait"
	MediaDisabled = "disabled"
	MediaBlack    = "black"
	MediaSilent   = "silent"
	MediaOnDemand = "onDemand"
	AudioOn       = "on"
	AudioMuted    = "muted"
)

// CardFields are what a card slot gives to type.
var CardFields = []string{"card cvc", "card expiry", "card holder", "card number"}

// DeclaredSlot is a place in Stash the skill needs filled. The key is one for the whole server: skills that declare the same key share it.
type DeclaredSlot struct {
	Kind       string   `json:"kind" enum:"account,secret,card"`
	Key        string   `json:"key"`
	Title      string   `json:"title"`
	Reason     string   `json:"reason,omitempty"`
	Fields     []string `json:"fields"`
	Apps       []string `json:"apps,omitempty"`
	Sites      []string `json:"sites,omitempty"`
	PerProfile bool     `json:"perProfile,omitempty"`
}

type DeclaredNetwork struct {
	App             string `json:"app"`
	Transport       string `json:"transport,omitempty"`
	Country         string `json:"country,omitempty"`
	Operator        string `json:"operator,omitempty"`
	ExitCountry     string `json:"exitCountry,omitempty"`
	ExitTag         string `json:"exitTag,omitempty"`
	WhenUnavailable string `json:"whenUnavailable,omitempty"`
	Inspect         *bool  `json:"inspect,omitempty"`
}

// Exit says whether the app asks for an exit.
func (n DeclaredNetwork) Exit() bool { return n.ExitCountry != "" || n.ExitTag != "" }

type DeclaredDisplay struct {
	Width  int `json:"width"`
	Height int `json:"height"`
	DPI    int `json:"dpi"`
	MaxFPS int `json:"maxFps,omitempty"`
}

type DeclaredMedia struct {
	App        string           `json:"app"`
	Camera     string           `json:"camera,omitempty"`
	Microphone string           `json:"microphone,omitempty"`
	Audio      string           `json:"audio,omitempty"`
	Display    *DeclaredDisplay `json:"display,omitempty"`
}

type DeclaredAppFiles struct {
	App   string   `json:"app"`
	Paths []string `json:"paths"`
}

type DeclaredBackup struct {
	// NoDatabases leaves the skill's databases out; they are in unless the skill says otherwise.
	NoDatabases     bool               `json:"noDatabases,omitempty"`
	Storage         []string           `json:"storage,omitempty"`
	Apps            []DeclaredAppFiles `json:"apps,omitempty"`
	BrowserSessions []string           `json:"browserSessions,omitempty"`
}

// HookKinds are the define functions of tasks.ts and the events they wait for.
var HookKinds = map[string]string{
	"onNotification": hooks.Notification, "onMail": hooks.Mail, "onSms": hooks.SMS, "onCall": hooks.Call, "onAppUpdated": hooks.AppUpdated,
	"onFile": hooks.File,
}

// DeclaredHook runs a function of the skill when something its filter lets through happens.
type DeclaredHook struct {
	Run   string `json:"run"`
	Title string `json:"title,omitempty"`
	hooks.Filter
	// FromSetting and WordsSetting name the settings of the skill that give From and Words. The owner agrees to the name;
	// the value may change at any time.
	FromSetting  string `json:"fromSetting,omitempty"`
	WordsSetting string `json:"wordsSetting,omitempty"`
	// LeaveOpen is how the task of the hook begins; after that it is the owner's choice.
	LeaveOpen bool `json:"leaveOpen,omitempty"`
}

// Settings are the names of the settings the hook takes.
func (h DeclaredHook) Settings() []string {
	return slices.DeleteFunc([]string{h.FromSetting, h.WordsSetting}, func(s string) bool { return s == "" })
}

// With puts the values of its settings into the hook.
func (h DeclaredHook) With(value func(name string) []string) DeclaredHook {
	if h.FromSetting != "" {
		h.From = value(h.FromSetting)
	}
	if h.WordsSetting != "" {
		h.Words = value(h.WordsSetting)
	}
	return h
}

// Waits says that a setting the hook takes is empty: it stays off and never takes everything instead.
func (h DeclaredHook) Waits() bool {
	return h.FromSetting != "" && len(h.From) == 0 || h.WordsSetting != "" && len(h.Words) == 0
}

// Key stays the same while the owner's choice about the hook should: another sender or word does not make a new hook.
func (h DeclaredHook) Key() string { return h.On + ":" + h.App + ":" + h.Run }

type Declared struct {
	Slots    []DeclaredSlot    `json:"slots,omitempty"`
	Networks []DeclaredNetwork `json:"networks,omitempty"`
	Media    []DeclaredMedia   `json:"media,omitempty"`
	Backup   *DeclaredBackup   `json:"backup,omitempty"`
	Hooks    []DeclaredHook    `json:"hooks,omitempty"`
}

func (d Declared) Empty() bool {
	return len(d.Slots) == 0 && len(d.Networks) == 0 && len(d.Media) == 0 && d.Backup == nil && len(d.Hooks) == 0
}

func (d Declared) Slot(key string) (DeclaredSlot, bool) {
	i := slices.IndexFunc(d.Slots, func(s DeclaredSlot) bool { return s.Key == key })
	if i < 0 {
		return DeclaredSlot{}, false
	}
	return d.Slots[i], true
}

// DisplayFor is the geometry the skill asks for, taken from the first of its apps that sets one.
func (d Declared) DisplayFor() (DeclaredDisplay, bool) {
	for _, m := range d.Media {
		if m.Display != nil {
			return *m.Display, true
		}
	}
	return DeclaredDisplay{}, false
}

// Encode is the stored form; an empty declaration is an empty string.
func (d Declared) Encode() string {
	if d.Empty() {
		return ""
	}
	b, _ := json.Marshal(d)
	return string(b)
}

// Decode reads the stored form. What cannot be read declares nothing.
func Decode(s string) Declared {
	var d Declared
	if s == "" || json.Unmarshal([]byte(s), &d) != nil {
		return Declared{}
	}
	return d
}

var (
	keyRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	tagRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	countryRe = regexp.MustCompile(`^[A-Z]{2}$`)
	hostRe    = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	fnRe      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	browserRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
)

func ValidKey(s string) bool { return keyRe.MatchString(s) }

func ValidTag(s string) bool { return tagRe.MatchString(s) }

func ValidCountry(s string) bool { return countryRe.MatchString(s) }

var codeNames = []string{"code", "otp", "one-time code", "2fa"}

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

func quoted(s string) string { return fmt.Sprintf("%q", textcap.Line(s, 60)) }

func strict(raw json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return bad("%s", strings.TrimPrefix(textcap.Line(err.Error(), 200), "json: "))
	}
	return nil
}

// Parse reads what the declaration files export. app is the skill's own app and others the ones it moves to; nothing may
// be declared for another app.
func Parse(raw json.RawMessage, app string, others []string) (Declared, error) {
	var out Declared
	if len(raw) == 0 || string(raw) == "null" {
		return out, nil
	}
	if len(raw) > MaxRaw {
		return out, bad("the declarations are too long")
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || len(items) > MaxItems {
		return out, bad("at most %d declarations", MaxItems)
	}
	p := parser{app: app, apps: append(slices.Clone(others), app)}
	for _, it := range items {
		var obj map[string]json.RawMessage
		var kind string
		if json.Unmarshal(it, &obj) != nil || json.Unmarshal(obj[tag], &kind) != nil {
			return Declared{}, bad("a declaration is made with the define functions")
		}
		delete(obj, tag)
		body, _ := json.Marshal(obj)
		if err := p.add(&out, kind, body); err != nil {
			return Declared{}, err
		}
	}
	slices.SortFunc(out.Slots, func(a, b DeclaredSlot) int { return strings.Compare(a.Key, b.Key) })
	slices.SortFunc(out.Networks, func(a, b DeclaredNetwork) int { return strings.Compare(a.App, b.App) })
	slices.SortFunc(out.Media, func(a, b DeclaredMedia) int { return strings.Compare(a.App, b.App) })
	slices.SortFunc(out.Hooks, func(a, b DeclaredHook) int { return strings.Compare(a.Key(), b.Key()) })
	return out, nil
}

type parser struct {
	app  string
	apps []string
}

func (p parser) own(fn, app string) (string, error) {
	if app == "" {
		app = p.app
	}
	if app == "" {
		return "", bad("%s needs app: the skill has no app of its own", fn)
	}
	if !slices.Contains(p.apps, app) {
		return "", bad("%s names %s, which is not in meta.app or meta.apps", fn, quoted(app))
	}
	return app, nil
}

func (p parser) add(out *Declared, kind string, raw json.RawMessage) error {
	if on, ok := HookKinds[kind]; ok {
		h, err := p.hook(kind, on, raw)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(out.Hooks, func(x DeclaredHook) bool { return x.Key() == h.Key() }) {
			return bad("hooks.%s is there twice for %s; put every sender and word in one", kind, h.Run)
		}
		if len(out.Hooks) >= MaxHooks {
			return bad("at most %d hooks", MaxHooks)
		}
		out.Hooks = append(out.Hooks, h)
		return nil
	}
	switch kind {
	case KindAccount, KindSecret, KindCard:
		s, err := p.slot(kind, raw)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(out.Slots, func(x DeclaredSlot) bool { return x.Key == s.Key }); i >= 0 {
			if a, b := mustJSON(out.Slots[i]), mustJSON(s); !bytes.Equal(a, b) {
				return bad("the key %s is declared twice in different ways", quoted(s.Key))
			}
			return nil
		}
		if len(out.Slots) >= MaxSlots {
			return bad("at most %d accounts, secrets and cards", MaxSlots)
		}
		out.Slots = append(out.Slots, s)
	case kindNetwork:
		n, err := p.network(raw)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(out.Networks, func(x DeclaredNetwork) bool { return x.App == n.App }) {
			return bad("defineNetwork is there twice for %s", n.App)
		}
		out.Networks = append(out.Networks, n)
	case kindMedia:
		m, err := p.media(raw)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(out.Media, func(x DeclaredMedia) bool { return x.App == m.App }) {
			return bad("defineMedia is there twice for %s", m.App)
		}
		out.Media = append(out.Media, m)
	case kindBackup:
		if out.Backup != nil {
			return bad("defineBackup is there twice")
		}
		b, err := p.backup(raw)
		if err != nil {
			return err
		}
		out.Backup = &b
	default:
		return bad("unknown declaration %s", quoted(kind))
	}
	return nil
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func unique(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

func text(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && textcap.Valid(s, limit) && textcap.Line(s, limit) == s
}

func (p parser) slot(kind string, raw json.RawMessage) (DeclaredSlot, error) {
	var in struct {
		Key        string   `json:"key"`
		Title      string   `json:"title"`
		Reason     string   `json:"reason"`
		Field      string   `json:"field"`
		Fields     []string `json:"fields"`
		Apps       []string `json:"apps"`
		Sites      []string `json:"sites"`
		PerProfile bool     `json:"perProfile"`
	}
	if err := strict(raw, &in); err != nil {
		return DeclaredSlot{}, err
	}
	if !ValidKey(in.Key) {
		return DeclaredSlot{}, bad("the key %s must be lowercase letters, digits and dashes, at most 64", quoted(in.Key))
	}
	at := "the slot " + in.Key
	if in.Title == "" {
		in.Title = in.Key
	}
	if !text(in.Title, maxTitle) || in.Reason != "" && !text(in.Reason, maxReason) {
		return DeclaredSlot{}, bad("%s: title and reason are one short line", at)
	}
	s := DeclaredSlot{Kind: kind, Key: in.Key, Title: in.Title, Reason: in.Reason, Apps: unique(in.Apps), Sites: unique(in.Sites), PerProfile: in.PerProfile}
	switch kind {
	case KindCard:
		if in.Field != "" || in.Fields != nil {
			return DeclaredSlot{}, bad("%s: a card has no fields of its own", at)
		}
		s.Fields = slices.Clone(CardFields)
	case KindSecret:
		if in.Fields != nil {
			return DeclaredSlot{}, bad("%s: a secret has one field", at)
		}
		if in.Field == "" {
			in.Field = in.Title
		}
		s.Fields = []string{in.Field}
	default:
		if in.Field != "" {
			return DeclaredSlot{}, bad("%s: an account has fields", at)
		}
		if s.Fields = unique(in.Fields); len(s.Fields) == 0 {
			s.Fields = []string{"login", "password"}
		}
	}
	if kind == KindAccount {
		for i, f := range s.Fields {
			switch strings.ToLower(f) {
			case "login", "username", "user", "email":
				s.Fields[i] = "login"
			case "password":
				s.Fields[i] = "password"
			}
		}
		s.Fields = unique(s.Fields)
	}
	if len(s.Fields) > MaxFields {
		return DeclaredSlot{}, bad("%s: at most %d fields", at, MaxFields)
	}
	for _, f := range s.Fields {
		if !text(f, maxField) || slices.Contains(codeNames, strings.ToLower(f)) {
			return DeclaredSlot{}, bad("%s: the field %s cannot be kept; a one-time code is asked for with signin.request", at, quoted(f))
		}
	}
	if len(s.Apps)+len(s.Sites) == 0 && p.app != "" {
		s.Apps = []string{p.app}
	}
	if len(s.Apps)+len(s.Sites) == 0 || len(s.Apps) > MaxPlaces || len(s.Sites) > MaxPlaces {
		return DeclaredSlot{}, bad("%s: name 1 to %d apps or sites", at, MaxPlaces)
	}
	for _, a := range s.Apps {
		if !slices.Contains(p.apps, a) || a == "" {
			return DeclaredSlot{}, bad("%s names %s, which is not in meta.app or meta.apps", at, quoted(a))
		}
	}
	for _, h := range s.Sites {
		if len(h) > 253 || !hostRe.MatchString(h) {
			return DeclaredSlot{}, bad("%s: the site %s must be a host such as shop.example", at, quoted(h))
		}
	}
	return s, nil
}

// given is one value, a list of them, or the setting that has them.
type given struct {
	list    []string
	setting string
}

func (g *given) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		g.list = []string{one}
		return nil
	}
	var ref struct {
		Setting string `json:"__setting"`
	}
	if d := json.NewDecoder(bytes.NewReader(b)); bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) {
		d.DisallowUnknownFields()
		if d.Decode(&ref) != nil || !fnRe.MatchString(ref.Setting) {
			return errors.New("a setting is named with settings.ref")
		}
		g.setting = ref.Setting
		return nil
	}
	return json.Unmarshal(b, &g.list)
}

// sample stands for the value of a setting while the rest of the hook is looked at.
func (g given) sample(v string) []string {
	if g.setting != "" {
		return []string{v}
	}
	return g.list
}

func (p parser) hook(fn, on string, raw json.RawMessage) (DeclaredHook, error) {
	var in struct {
		Run       string `json:"run"`
		Title     string `json:"title"`
		LeaveOpen bool   `json:"leaveOpen"`
		App       string `json:"app"`
		From      given  `json:"from"`
		Words     given  `json:"words"`
		Kind      string `json:"kind"`
		Type      string `json:"type"`
	}
	if err := strict(raw, &in); err != nil {
		return DeclaredHook{}, err
	}
	fn = "hooks." + fn
	if !fnRe.MatchString(in.Run) {
		return DeclaredHook{}, bad("%s: run is the name of a function index.ts exports", fn)
	}
	if in.Title != "" && !text(in.Title, maxTitle) {
		return DeclaredHook{}, bad("%s: title is one short line", fn)
	}
	if on == hooks.Notification || on == hooks.AppUpdated {
		var err error
		pkg, profile, copied := strings.Cut(in.App, "@")
		if in.App, err = p.own(fn, pkg); err != nil {
			return DeclaredHook{}, err
		}
		if copied {
			in.App += "@" + profile
		}
	}
	f, err := hooks.Filter{On: on, App: in.App, From: in.From.sample("@setting.example"), Words: in.Words.sample("setting"), Kind: in.Kind, Type: in.Type}.Valid()
	if err != nil {
		return DeclaredHook{}, bad("%s for %s: %s", fn, in.Run, strings.TrimPrefix(err.Error(), hooks.ErrFilter.Error()+": "))
	}
	h := DeclaredHook{Run: in.Run, Title: in.Title, Filter: f, FromSetting: in.From.setting, WordsSetting: in.Words.setting, LeaveOpen: in.LeaveOpen}
	return h.With(func(string) []string { return nil }), nil
}

func (p parser) network(raw json.RawMessage) (DeclaredNetwork, error) {
	var n DeclaredNetwork
	if err := strict(raw, &n); err != nil {
		return n, err
	}
	var err error
	if n.App, err = p.own("defineNetwork", n.App); err != nil {
		return n, err
	}
	at := "defineNetwork for " + n.App
	switch {
	case !slices.Contains([]string{"", Cellular, WiFi, Offline}, n.Transport):
		return n, bad("%s: transport is cellular, wifi or offline", at)
	case n.Country != "" && !ValidCountry(n.Country) || n.ExitCountry != "" && !ValidCountry(n.ExitCountry):
		return n, bad("%s: a country is two capital letters such as DE", at)
	case n.Operator != "" && !text(n.Operator, 40):
		return n, bad("%s: operator is a short name", at)
	case n.ExitTag != "" && !ValidTag(n.ExitTag):
		return n, bad("%s: exitTag is lowercase letters, digits and dashes", at)
	case !slices.Contains([]string{"", WhenBlock, WhenDirect, WhenWait}, n.WhenUnavailable):
		return n, bad("%s: whenUnavailable is block, direct or wait", at)
	case n.WhenUnavailable != "" && !n.Exit():
		return n, bad("%s: whenUnavailable needs exitCountry or exitTag", at)
	case n.Transport == Offline && (n.Exit() || n.Country != "" || n.Operator != ""):
		return n, bad("%s: an offline app has no country, operator or exit", at)
	}
	if n.Exit() && n.WhenUnavailable == "" {
		n.WhenUnavailable = WhenBlock
	}
	return n, nil
}

func (p parser) media(raw json.RawMessage) (DeclaredMedia, error) {
	var m DeclaredMedia
	if err := strict(raw, &m); err != nil {
		return m, err
	}
	var err error
	if m.App, err = p.own("defineMedia", m.App); err != nil {
		return m, err
	}
	at := "defineMedia for " + m.App
	switch {
	case !slices.Contains([]string{"", MediaDisabled, MediaBlack, MediaOnDemand}, m.Camera):
		return m, bad("%s: camera is disabled, black or onDemand", at)
	case !slices.Contains([]string{"", MediaDisabled, MediaSilent, MediaOnDemand}, m.Microphone):
		return m, bad("%s: microphone is disabled, silent or onDemand", at)
	case !slices.Contains([]string{"", AudioOn, AudioMuted}, m.Audio):
		return m, bad("%s: audio is on or muted", at)
	}
	if d := m.Display; d != nil {
		if d.Width < MinDisplay || d.Width > MaxDisplay || d.Height < MinDisplay || d.Height > MaxDisplay || d.DPI < MinDPI || d.DPI > MaxDPI || d.MaxFPS < 0 || d.MaxFPS > MaxFPS {
			return m, bad("%s: display is %d to %d pixels a side, %d to %d dpi and at most %d frames a second", at, MinDisplay, MaxDisplay, MinDPI, MaxDPI, MaxFPS)
		}
	}
	return m, nil
}

func (p parser) backup(raw json.RawMessage) (DeclaredBackup, error) {
	var in struct {
		Databases       *bool              `json:"databases"`
		Storage         []string           `json:"storage"`
		Apps            []DeclaredAppFiles `json:"apps"`
		BrowserSessions []string           `json:"browserSessions"`
	}
	if err := strict(raw, &in); err != nil {
		return DeclaredBackup{}, err
	}
	b := DeclaredBackup{NoDatabases: in.Databases != nil && !*in.Databases, Storage: unique(in.Storage), BrowserSessions: unique(in.BrowserSessions)}
	if len(b.Storage) > MaxGlobs || len(b.BrowserSessions) > MaxBrowser {
		return b, bad("defineBackup: at most %d storage patterns and %d browser sessions", MaxGlobs, MaxBrowser)
	}
	for _, g := range b.Storage {
		if !ValidGlob(g) {
			return b, bad(`defineBackup: the storage pattern %s must be a path inside storage, such as "invoices/**/*.pdf"`, quoted(g))
		}
	}
	for _, s := range b.BrowserSessions {
		if !browserRe.MatchString(s) {
			return b, bad("defineBackup: %s is not the name of a browser session", quoted(s))
		}
	}
	for _, a := range in.Apps {
		app, err := p.own("defineBackup", a.App)
		if err != nil {
			return b, err
		}
		paths := unique(a.Paths)
		if len(paths) == 0 || len(paths) > MaxPaths || slices.ContainsFunc(b.Apps, func(x DeclaredAppFiles) bool { return x.App == app }) {
			return b, bad("defineBackup: name 1 to %d paths of %s, once", MaxPaths, app)
		}
		for _, f := range paths {
			if len(f) > maxPath || !deviceapi.ValidAppDataPath(f) {
				return b, bad(`defineBackup: %s must be a file of the app such as "data/files/notes.db"`, quoted(f))
			}
		}
		b.Apps = append(b.Apps, DeclaredAppFiles{App: app, Paths: paths})
	}
	slices.SortFunc(b.Apps, func(x, y DeclaredAppFiles) int { return strings.Compare(x.App, y.App) })
	return b, nil
}

// ValidPath is a path inside a skill's storage: no empty, hidden or parent segment and no separator of another system.
func ValidPath(p string) bool {
	if p == "" || len(p) > maxPath || !textcap.Valid(p, maxPath) || textcap.Line(p, maxPath) != p || strings.ContainsAny(p, "\\\x00") {
		return false
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || strings.HasPrefix(seg, ".") || strings.TrimSpace(seg) != seg || len(seg) > 255 {
			return false
		}
	}
	return true
}

func ValidGlob(g string) bool {
	if !ValidPath(g) {
		return false
	}
	for seg := range strings.SplitSeq(g, "/") {
		if seg == "**" {
			continue
		}
		if _, err := path.Match(seg, "x"); err != nil || strings.Contains(seg, "**") {
			return false
		}
	}
	return strings.Count(g, "**") <= 2
}

// Match reports whether a file of storage fits a pattern; ** stands for any number of folders.
func Match(glob, name string) bool {
	return match(strings.Split(glob, "/"), strings.Split(name, "/"))
}

func match(g, n []string) bool {
	for len(g) > 0 {
		if g[0] == "**" {
			for i := range len(n) + 1 {
				if match(g[1:], n[i:]) {
					return true
				}
			}
			return false
		}
		if len(n) == 0 {
			return false
		}
		if ok, _ := path.Match(g[0], n[0]); !ok {
			return false
		}
		g, n = g[1:], n[1:]
	}
	return len(n) == 0
}
