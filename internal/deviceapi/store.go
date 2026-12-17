package deviceapi

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/url"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	FeatureStore        = "store"
	FeaturePackageUsers = "packageUsers"

	EventStoreProgress  = "store.progress"
	EventStoreInstalled = "store.installed"
	EventStoreFailed    = "store.failed"

	StoreNone      = "none"
	StoreAnonymous = "anonymous"
	StoreMicroG    = "microg"
	StoreManual    = "manual"

	StoreConsent = "consent"
	StoreSignIn  = "sign_in"

	SignInIdle       = "idle"
	SignInOpen       = "open"
	SignInExchanging = "exchanging"
	SignInDone       = "done"
	SignInFailed     = "failed"

	StageQueued      = "queued"
	StageResolving   = "resolving"
	StageDownloading = "downloading"
	StageCopying     = "copying"
	StageInspecting  = "inspecting"
	StageWriting     = "writing"
	StageCommitting  = "committing"
	StageLinking     = "linking"
	StageOBB         = "obb"
	StageInstalled   = "installed"
	StageFailed      = "failed"

	MaxStoreDetails = 50
	MaxStoreUpdates = 500
	MaxStoreQuery   = 200
	MaxStorePage    = 4096
	MaxStoreUsers   = 16
	MaxStoreReviews = 20

	maxStoreReply       = 4 << 20
	maxStoreEvent       = 16 << 10
	maxStoreApps        = 50
	maxStoreSigners     = 16
	maxStoreShots       = 16
	maxStoreLibraries   = 16
	maxStoreAccounts    = 16
	maxStoreInstalls    = 64
	maxStorePermissions = 200
	maxStoreItems       = 64
	maxStoreSecurity    = 16
	maxStoreID          = 64
	maxStoreBytes       = 1 << 40
)

// StoreModes are the ways the store may speak to Google.
var StoreModes = []string{StoreNone, StoreAnonymous, StoreMicroG, StoreManual}

var signInStates = []string{SignInIdle, SignInOpen, SignInExchanging, SignInDone, SignInFailed}

var storeStages = []string{
	StageQueued, StageResolving, StageDownloading, StageCopying, StageInspecting, StageWriting, StageCommitting, StageLinking, StageOBB, StageInstalled, StageFailed,
}

type StoreAuth struct {
	Mode     string
	Account  string
	Accounts []string
	SignIn   string
	Error    string
}

type StoreSelect struct {
	Mode    string `json:"mode"`
	Account string `json:"account,omitempty"`
	SignIn  bool   `json:"signIn,omitempty"`
	Display int    `json:"display,omitempty"`
}

// StoreSelected has an Action when the store waits for the owner on the display it was given.
type StoreSelected struct {
	Action string
	Status StoreAuth
}

type StoreAge struct {
	Title       string
	Reason      string
	Description string
}

type StoreContact struct {
	Email   string
	Website string
	Address string
}

type StoreDataItem struct {
	Name     string
	Purpose  string
	Optional bool
}

// StoreDataPart without items means the developer declared nothing of the kind. A missing one means Play does not say.
type StoreDataPart struct {
	Title string
	Items []StoreDataItem
}

type StoreData struct {
	Collected *StoreDataPart
	Shared    *StoreDataPart
	Security  []string
}

// StoreApp is what Play says about an app. Everything from Ads down is missing on an older store.
type StoreApp struct {
	Package     string
	Name        string
	Developer   string
	Icon        string
	Rating      float64
	Ratings     int64
	Free        bool
	Price       string
	Available   bool
	Restriction string
	VersionCode int64
	VersionName string
	Size        int64
	Updated     string
	Category    string
	Summary     string
	Signers     []string
	Description string
	Changes     string
	Screenshots []string
	Downloads   string

	Ads            *bool
	InAppPurchases string
	Age            StoreAge
	Stars          *[5]int64
	Contact        StoreContact
	PrivacyPolicy  string
	Permissions    []string
	Data           *StoreData
}

type StoreFound struct {
	Apps []StoreApp
	Next string
}

type StoreReview struct {
	Author  string
	Stars   int
	Time    int64
	Text    string
	Reply   string
	Helpful int64
}

type StoreReviews struct {
	Reviews []StoreReview
	Next    string
}

type StoreUpdate struct {
	Package       string
	Name          string
	Icon          string
	VersionCode   int64
	VersionName   string
	Size          int64
	Signers       []string
	InstalledCode int64
	Users         []int
	SignerMatch   bool
}

type StoreUpdates struct {
	Updates []StoreUpdate
	Missing []string
	Checked int
}

type StoreInstall struct {
	ID              string   `json:"id"`
	Package         string   `json:"package"`
	VersionCode     int64    `json:"versionCode"`
	Users           []int    `json:"users,omitempty"`
	ExpectedSigners []string `json:"expectedSigners,omitempty"`
	Grant           *bool    `json:"grant,omitempty"`
}

// StoreJob is an install as store.installs lists it and the events report it.
type StoreJob struct {
	ID      string
	Package string
	Stage   string
	Bytes   int64
	Total   int64
	Code    string
	// Installed is true for a failure after Android had the app.
	Installed bool
}

func (c *Client) store(ctx context.Context, method string, p any) ([]byte, error) {
	if !c.Hello().Has(FeatureStore) {
		return nil, &Error{Code: "unsupported"}
	}
	b, err := c.callRaw(ctx, method, p)
	if err == nil && len(b) > maxStoreReply {
		return nil, ErrProtocol
	}
	return b, err
}

func (c *Client) StoreAuth(ctx context.Context) (StoreAuth, error) {
	b, err := c.store(ctx, "store.auth.status", nil)
	if err != nil {
		return StoreAuth{}, err
	}
	return DecodeStoreAuth(b)
}

func (c *Client) StoreSelect(ctx context.Context, p StoreSelect) (StoreSelected, error) {
	if !slices.Contains(StoreModes, p.Mode) || p.Account != "" && !ValidEmail(p.Account) || p.Display < 0 || p.Display > MaxDisplayID {
		return StoreSelected{}, ErrInvalid
	}
	b, err := c.store(ctx, "store.auth.select", p)
	if err != nil {
		return StoreSelected{}, err
	}
	return DecodeStoreSelected(b)
}

func validStoreQuery(q string) bool {
	return strings.TrimSpace(q) != "" && textcap.Valid(q, MaxStoreQuery) && textcap.Clean(q, MaxStoreQuery) == strings.TrimSpace(q) && !strings.ContainsAny(q, "\n\t")
}

func (c *Client) StoreSearch(ctx context.Context, query, page string) (StoreFound, error) {
	if !validStoreQuery(query) || len(page) > MaxStorePage {
		return StoreFound{}, ErrInvalid
	}
	p := map[string]string{"query": query}
	if page != "" {
		p["page"] = page
	}
	b, err := c.store(ctx, "store.search", p)
	if err != nil {
		return StoreFound{}, err
	}
	return DecodeStoreFound(b)
}

func validPackages(pkgs []string, most int) bool {
	return len(pkgs) > 0 && len(pkgs) <= most && !slices.ContainsFunc(pkgs, func(p string) bool { return !ValidPackage(p) })
}

// StoreDetails answers the apps Play shows to this phone. Only a question about one app brings its whole page.
func (c *Client) StoreDetails(ctx context.Context, pkgs []string) ([]StoreApp, error) {
	if !validPackages(pkgs, MaxStoreDetails) {
		return nil, ErrInvalid
	}
	b, err := c.store(ctx, "store.details", map[string]any{"packages": pkgs})
	if err != nil {
		return nil, err
	}
	f, err := DecodeStoreFound(b)
	return slices.DeleteFunc(f.Apps, func(a StoreApp) bool { return !slices.Contains(pkgs, a.Package) }), err
}

func (c *Client) StoreReviews(ctx context.Context, pkg, page string) (StoreReviews, error) {
	if !ValidPackage(pkg) || len(page) > MaxStorePage {
		return StoreReviews{}, ErrInvalid
	}
	p := map[string]string{"package": pkg}
	if page != "" {
		p["page"] = page
	}
	b, err := c.store(ctx, "store.reviews", p)
	if err != nil {
		return StoreReviews{}, err
	}
	return DecodeStoreReviews(b)
}

// StoreHasReviews asks without a package, which a phone that knows the method refuses without asking Google.
func (c *Client) StoreHasReviews(ctx context.Context) (bool, error) {
	_, err := c.store(ctx, "store.reviews", nil)
	switch code := Code(err); {
	case err == nil:
		return true, nil
	case code == "unknown_method" || code == "unsupported":
		return false, nil
	case code != "":
		return true, nil
	}
	return false, err
}

func (c *Client) StoreUpdates(ctx context.Context, pkgs []string) (StoreUpdates, error) {
	if !validPackages(pkgs, MaxStoreUpdates) {
		return StoreUpdates{}, ErrInvalid
	}
	b, err := c.store(ctx, "store.updates", map[string]any{"packages": pkgs})
	if err != nil {
		return StoreUpdates{}, err
	}
	u, err := DecodeStoreUpdates(b)
	u.Updates = slices.DeleteFunc(u.Updates, func(x StoreUpdate) bool { return !slices.Contains(pkgs, x.Package) })
	return u, err
}

func (c *Client) StoreInstall(ctx context.Context, p StoreInstall) error {
	if !validStoreID(p.ID) || !ValidPackage(p.Package) || p.VersionCode < 1 || len(p.Users) > MaxStoreUsers || len(p.ExpectedSigners) > maxStoreSigners ||
		slices.ContainsFunc(p.Users, func(u int) bool { return !ValidProfileUser(u) }) || slices.ContainsFunc(p.ExpectedSigners, func(s string) bool { return !validSigner(s) }) {
		return ErrInvalid
	}
	_, err := c.store(ctx, "store.install", p)
	return err
}

func (c *Client) StoreCancel(ctx context.Context, id string) error {
	if !validStoreID(id) {
		return ErrInvalid
	}
	_, err := c.store(ctx, "store.cancel", map[string]string{"id": id})
	return err
}

func (c *Client) StoreInstalls(ctx context.Context) ([]StoreJob, error) {
	b, err := c.store(ctx, "store.installs", nil)
	if err != nil {
		return nil, err
	}
	return DecodeStoreInstalls(b)
}

func validStoreID(s string) bool {
	return s != "" && len(s) <= maxStoreID && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-") == ""
}

func validSigner(s string) bool { return len(s) == 64 && strings.Trim(s, "0123456789abcdef") == "" }

func storeSigners(in []string) []string {
	out := []string{}
	for _, s := range in {
		if len(out) == maxStoreSigners {
			break
		}
		if validSigner(s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func storeAddress(s string, schemes ...string) string {
	if s == "" || len(s) > 2048 || !textcap.Valid(s, 2048) || textcap.Clean(s, 2048) != s {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || !slices.Contains(schemes, u.Scheme) || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return ""
	}
	return s
}

func storeCode(s string) string {
	if !validCode(s) {
		return ""
	}
	return s
}

func storeCount(n int64) int64 { return min(max(n, 0), maxStoreBytes) }

func storePage(s string) string {
	if len(s) > MaxStorePage || !textcap.Valid(s, MaxStorePage) {
		return ""
	}
	return s
}

func storeUsers(in []int) []int {
	out := []int{}
	for _, u := range in {
		if len(out) == MaxStoreUsers {
			break
		}
		if ValidProfileUser(u) && !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	slices.Sort(out)
	return out
}

type authWire struct {
	Mode     string   `json:"mode"`
	Account  string   `json:"account"`
	Accounts []string `json:"accounts"`
	SignIn   struct {
		State string `json:"state"`
		Error string `json:"error"`
	} `json:"signIn"`
}

func (w authWire) clean() (StoreAuth, error) {
	if !slices.Contains(StoreModes, w.Mode) {
		return StoreAuth{}, ErrProtocol
	}
	out := StoreAuth{Mode: w.Mode, Accounts: []string{}, SignIn: SignInIdle, Error: storeCode(w.SignIn.Error)}
	if ValidEmail(w.Account) {
		out.Account = w.Account
	}
	for _, a := range w.Accounts {
		if len(out.Accounts) < maxStoreAccounts && ValidEmail(a) && !slices.Contains(out.Accounts, a) {
			out.Accounts = append(out.Accounts, a)
		}
	}
	if slices.Contains(signInStates, w.SignIn.State) {
		out.SignIn = w.SignIn.State
	}
	return out, nil
}

func DecodeStoreAuth(b []byte) (StoreAuth, error) {
	var w authWire
	if json.Unmarshal(b, &w) != nil {
		return StoreAuth{}, ErrProtocol
	}
	return w.clean()
}

func DecodeStoreSelected(b []byte) (StoreSelected, error) {
	var w struct {
		Action string   `json:"action"`
		Status authWire `json:"status"`
	}
	if json.Unmarshal(b, &w) != nil || w.Action != "" && w.Action != StoreConsent && w.Action != StoreSignIn {
		return StoreSelected{}, ErrProtocol
	}
	st, err := w.Status.clean()
	return StoreSelected{Action: w.Action, Status: st}, err
}

type dataPartWire struct {
	Title string `json:"title"`
	Items []struct {
		Category string `json:"category"`
		Name     string `json:"name"`
		Purpose  string `json:"purpose"`
		Optional bool   `json:"optional"`
	} `json:"items"`
}

func (w *dataPartWire) clean() *StoreDataPart {
	if w == nil {
		return nil
	}
	out := &StoreDataPart{Title: textcap.Line(w.Title, 120), Items: []StoreDataItem{}}
	for _, i := range w.Items {
		name := textcap.Line(i.Name, 120)
		if name == "" {
			name = textcap.Line(i.Category, 120)
		}
		if name != "" && len(out.Items) < maxStoreItems {
			out.Items = append(out.Items, StoreDataItem{Name: name, Purpose: textcap.Line(i.Purpose, 300), Optional: i.Optional})
		}
	}
	return out
}

type appWire struct {
	Package     string   `json:"package"`
	Name        string   `json:"name"`
	Developer   string   `json:"developer"`
	Icon        string   `json:"icon"`
	Rating      float64  `json:"rating"`
	Ratings     int64    `json:"ratings"`
	Free        bool     `json:"free"`
	Price       string   `json:"price"`
	Available   bool     `json:"available"`
	Restriction string   `json:"restriction"`
	VersionCode int64    `json:"versionCode"`
	VersionName string   `json:"versionName"`
	Size        int64    `json:"size"`
	Updated     string   `json:"updated"`
	Category    string   `json:"category"`
	Summary     string   `json:"summary"`
	CertSHA256  []string `json:"certSha256"`
	Description string   `json:"description"`
	Changes     string   `json:"changes"`
	Screenshots []string `json:"screenshots"`
}

type pageWire struct {
	Downloads      string `json:"downloads"`
	Ads            *bool  `json:"ads"`
	InAppPurchases string `json:"inAppPurchases"`
	AgeRating      struct {
		Title       string `json:"title"`
		Reason      string `json:"reason"`
		Description string `json:"description"`
	} `json:"ageRating"`
	Stars   []int64 `json:"stars"`
	Contact struct {
		Email   string `json:"email"`
		Website string `json:"website"`
		Address string `json:"address"`
	} `json:"contact"`
	PrivacyPolicy string   `json:"privacyPolicy"`
	Permissions   []string `json:"permissions"`
	DataSafety    *struct {
		Shared    *dataPartWire `json:"shared"`
		Collected *dataPartWire `json:"collected"`
		Security  []struct {
			Title string `json:"title"`
		} `json:"security"`
	} `json:"dataSafety"`
}

func decodeStoreApp(b []byte) (StoreApp, bool) {
	var w appWire
	if json.Unmarshal(b, &w) != nil || !ValidPackage(w.Package) || w.VersionCode < 0 {
		return StoreApp{}, false
	}
	a := StoreApp{
		Package: w.Package, Name: textcap.Line(w.Name, 120), Developer: textcap.Line(w.Developer, 120), Icon: storeAddress(w.Icon, "https"), Ratings: max(w.Ratings, 0),
		Free: w.Free, Price: textcap.Line(w.Price, 64), Available: w.Available, Restriction: storeCode(w.Restriction), VersionCode: w.VersionCode, VersionName: textcap.Line(w.VersionName, 64),
		Size: storeCount(w.Size), Updated: textcap.Line(w.Updated, 120), Category: textcap.Line(w.Category, 120), Summary: textcap.Line(w.Summary, 500),
		Signers: storeSigners(w.CertSHA256), Description: textcap.Clean(w.Description, 8000), Changes: textcap.Clean(w.Changes, 2000),
	}
	if w.Rating > 0 && w.Rating <= 5 {
		a.Rating = math.Round(w.Rating*100) / 100
	}
	for _, s := range w.Screenshots {
		if s = storeAddress(s, "https"); s != "" && len(a.Screenshots) < maxStoreShots {
			a.Screenshots = append(a.Screenshots, s)
		}
	}
	var p pageWire
	_ = json.Unmarshal(b, &p)
	p.into(&a)
	return a, true
}

// into adds what only a newer store says. A part that does not fit leaves the rest of the app as it is.
func (p pageWire) into(a *StoreApp) {
	a.Downloads, a.Ads, a.InAppPurchases = textcap.Line(p.Downloads, 32), p.Ads, textcap.Line(p.InAppPurchases, 120)
	a.Age = StoreAge{textcap.Line(p.AgeRating.Title, 120), textcap.Line(p.AgeRating.Reason, 500), textcap.Line(p.AgeRating.Description, 500)}
	if len(p.Stars) == 5 && slices.Min(p.Stars) >= 0 {
		a.Stars = (*[5]int64)(p.Stars)
	}
	if ValidEmail(p.Contact.Email) {
		a.Contact.Email = p.Contact.Email
	}
	a.Contact.Website, a.Contact.Address = storeAddress(p.Contact.Website, "https", "http"), textcap.Clean(p.Contact.Address, 500)
	a.PrivacyPolicy = storeAddress(p.PrivacyPolicy, "https", "http")
	a.Permissions = infoList(p.Permissions, maxStorePermissions, 256, "._")
	if d := p.DataSafety; d != nil {
		a.Data = &StoreData{Collected: d.Collected.clean(), Shared: d.Shared.clean(), Security: []string{}}
		for _, s := range d.Security {
			if t := textcap.Line(s.Title, 120); t != "" && len(a.Data.Security) < maxStoreSecurity {
				a.Data.Security = append(a.Data.Security, t)
			}
		}
	}
}

// DecodeStoreFound reads the apps of a search or of store.details. An app that makes no sense is left out.
func DecodeStoreFound(b []byte) (StoreFound, error) {
	var w struct {
		Apps []json.RawMessage `json:"apps"`
		Next string            `json:"next"`
	}
	if len(b) > maxStoreReply || json.Unmarshal(b, &w) != nil {
		return StoreFound{}, ErrProtocol
	}
	out := StoreFound{Apps: []StoreApp{}, Next: storePage(w.Next)}
	for _, raw := range capSlice(w.Apps, maxStoreApps) {
		a, ok := decodeStoreApp(raw)
		if ok && !slices.ContainsFunc(out.Apps, func(x StoreApp) bool { return x.Package == a.Package }) {
			out.Apps = append(out.Apps, a)
		}
	}
	return out, nil
}

func DecodeStoreReviews(b []byte) (StoreReviews, error) {
	var w struct {
		Reviews []json.RawMessage `json:"reviews"`
		Next    string            `json:"next"`
	}
	if len(b) > maxStoreReply || json.Unmarshal(b, &w) != nil {
		return StoreReviews{}, ErrProtocol
	}
	out := StoreReviews{Reviews: []StoreReview{}, Next: storePage(w.Next)}
	for _, raw := range capSlice(w.Reviews, MaxStoreReviews) {
		var r struct {
			Author  string `json:"author"`
			Stars   int    `json:"stars"`
			Time    int64  `json:"time"`
			Text    string `json:"text"`
			Helpful int64  `json:"helpful"`
			Reply   struct {
				Text string `json:"text"`
			} `json:"reply"`
		}
		if json.Unmarshal(raw, &r) != nil || r.Stars < 1 || r.Stars > 5 {
			continue
		}
		out.Reviews = append(out.Reviews, StoreReview{
			Author: textcap.Line(r.Author, 120), Stars: r.Stars, Time: max(r.Time, 0), Text: textcap.Clean(r.Text, 2000), Reply: textcap.Clean(r.Reply.Text, 2000), Helpful: max(r.Helpful, 0),
		})
	}
	return out, nil
}

func DecodeStoreUpdates(b []byte) (StoreUpdates, error) {
	var w struct {
		Updates []json.RawMessage `json:"updates"`
		Missing []string          `json:"missing"`
		Checked int               `json:"checked"`
	}
	if len(b) > maxStoreReply || json.Unmarshal(b, &w) != nil {
		return StoreUpdates{}, ErrProtocol
	}
	out := StoreUpdates{Updates: []StoreUpdate{}, Missing: []string{}, Checked: min(max(w.Checked, 0), MaxStoreUpdates)}
	for _, raw := range capSlice(w.Updates, MaxStoreUpdates) {
		var u struct {
			Package     string   `json:"package"`
			Name        string   `json:"name"`
			Icon        string   `json:"icon"`
			VersionCode int64    `json:"versionCode"`
			VersionName string   `json:"versionName"`
			Size        int64    `json:"size"`
			CertSHA256  []string `json:"certSha256"`
			Installed   struct {
				VersionCode int64 `json:"versionCode"`
			} `json:"installed"`
			Users       []int `json:"users"`
			SignerMatch bool  `json:"signerMatch"`
		}
		if json.Unmarshal(raw, &u) != nil || !ValidPackage(u.Package) || u.VersionCode <= u.Installed.VersionCode || u.Installed.VersionCode < 0 ||
			slices.ContainsFunc(out.Updates, func(x StoreUpdate) bool { return x.Package == u.Package }) {
			continue
		}
		out.Updates = append(out.Updates, StoreUpdate{
			Package: u.Package, Name: textcap.Line(u.Name, 120), Icon: storeAddress(u.Icon, "https"), VersionCode: u.VersionCode, VersionName: textcap.Line(u.VersionName, 64), Size: storeCount(u.Size),
			Signers: storeSigners(u.CertSHA256), InstalledCode: u.Installed.VersionCode, Users: storeUsers(u.Users), SignerMatch: u.SignerMatch,
		})
	}
	for _, p := range capSlice(w.Missing, MaxStoreUpdates) {
		if ValidPackage(p) {
			out.Missing = append(out.Missing, p)
		}
	}
	return out, nil
}

type storeJobWire struct {
	ID        string `json:"id"`
	Package   string `json:"package"`
	Stage     string `json:"stage"`
	Bytes     int64  `json:"bytes"`
	Total     int64  `json:"total"`
	Code      string `json:"code"`
	Installed bool   `json:"installed"`
}

func (w storeJobWire) clean() (StoreJob, bool) {
	if !validStoreID(w.ID) || !ValidPackage(w.Package) || !slices.Contains(storeStages, w.Stage) {
		return StoreJob{}, false
	}
	j := StoreJob{ID: w.ID, Package: w.Package, Stage: w.Stage, Total: storeCount(w.Total), Code: storeCode(w.Code), Installed: w.Installed}
	j.Bytes = min(storeCount(w.Bytes), j.Total)
	if j.Stage == StageFailed && j.Code == "" {
		j.Code = "internal"
	}
	return j, true
}

func DecodeStoreInstalls(b []byte) ([]StoreJob, error) {
	var w struct {
		Installs []json.RawMessage `json:"installs"`
	}
	if len(b) > maxStoreReply || json.Unmarshal(b, &w) != nil {
		return nil, ErrProtocol
	}
	out := []StoreJob{}
	for _, raw := range capSlice(w.Installs, maxStoreInstalls) {
		var x storeJobWire
		if json.Unmarshal(raw, &x) != nil {
			continue
		}
		if j, ok := x.clean(); ok {
			out = append(out, j)
		}
	}
	return out, nil
}

// DecodeStoreEvent turns the three store events into the state they report.
func DecodeStoreEvent(ev Event) (StoreJob, bool) {
	var w storeJobWire
	if len(ev.Data) > maxStoreEvent || !bytes.HasPrefix(bytes.TrimSpace(ev.Data), []byte("{")) {
		return StoreJob{}, false
	}
	switch ev.Name {
	case EventStoreProgress, EventStoreInstalled, EventStoreFailed:
	default:
		return StoreJob{}, false
	}
	if json.Unmarshal(ev.Data, &w) != nil {
		return StoreJob{}, false
	}
	switch ev.Name {
	case EventStoreInstalled:
		w.Stage = StageInstalled
	case EventStoreFailed:
		w.Stage = StageFailed
	case EventStoreProgress:
		if w.Stage == StageInstalled || w.Stage == StageFailed {
			return StoreJob{}, false
		}
	}
	return w.clean()
}
