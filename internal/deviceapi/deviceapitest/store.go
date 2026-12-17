package deviceapitest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	StoreSignInComponent = deviceapi.PackageStore + "/app.popcan.store.auth.SignInActivity"
	ConsentComponent     = deviceapi.PackageGoogleServices + "/org.microg.gms.auth.AskPermissionActivity"
)

// StoreState is Popcan Store on the fake phone. Apps are what Google Play offers, in the words of the device API.
type StoreState struct {
	Mode    string
	Account string
	SignIn  string
	Error   string
	Apps    []map[string]any
	// Action makes a select answer that the owner has to act on the display first.
	Action string
	// Failures ends the install of a package with a code, Refuse every lookup.
	Failures map[string]string
	Refuse   string
	// Late ends the install of a package with a code after Android has the app.
	Late map[string]string
	// Hold keeps installs at this stage.
	Hold string
	// Reviews is nil for a phone that cannot read them.
	Reviews []map[string]any
	// PageSize of a search, 50 when zero.
	PageSize int
	Installs []StoreInstall
	Lookups  int
}

type StoreInstall struct {
	ID          string   `json:"id"`
	Package     string   `json:"package"`
	VersionCode int64    `json:"versionCode"`
	Users       []int    `json:"users"`
	Stage       string   `json:"stage"`
	Bytes       int64    `json:"bytes,omitempty"`
	Total       int64    `json:"total,omitempty"`
	Code        string   `json:"code,omitempty"`
	Signers     []string `json:"signers,omitempty"`
	Grant       *bool    `json:"grant,omitempty"`
}

var runningStages = []string{
	deviceapi.StageQueued, deviceapi.StageResolving, deviceapi.StageDownloading, deviceapi.StageCopying, deviceapi.StageInspecting, deviceapi.StageWriting,
	deviceapi.StageCommitting, deviceapi.StageLinking, deviceapi.StageOBB,
}

// StoreOffer is an app Google Play offers for free.
func StoreOffer(pkg, name string, code int64, signers ...string) map[string]any {
	return map[string]any{
		"package": pkg, "name": name, "developer": "Example Ltd", "icon": "https://play-lh.googleusercontent.com/" + pkg, "rating": 4.5, "ratings": 1200, "free": true, "price": "",
		"available": true, "restriction": "", "versionCode": code, "versionName": fmt.Sprintf("%d.0", code), "size": 1000, "updated": "Dec 14, 2026", "category": "Tools", "summary": "About " + name,
		"certSha256": signers, "description": "<b>" + name + "</b><br>Does things.", "changes": "Fixes.", "screenshots": []string{"https://play-lh.googleusercontent.com/shot"},
	}
}

func code(s string) error { return &deviceapi.Error{Code: s} }

func number(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	}
	return 0
}

func text(v any) string { s, _ := v.(string); return s }

func words(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		out := []string{}
		for _, x := range l {
			out = append(out, text(x))
		}
		return out
	}
	return nil
}

func (s *Server) storeOn() error {
	if !slices.Contains(s.st.Features, deviceapi.FeatureStore) {
		return code("unsupported")
	}
	if !s.st.Services.Store {
		return code("rejected")
	}
	return nil
}

func (s *Server) storeMode() string {
	if s.st.Store.Mode == "" {
		return deviceapi.StoreNone
	}
	return s.st.Store.Mode
}

func (s *Server) storeLookup() error {
	if err := s.storeOn(); err != nil {
		return err
	}
	if s.storeMode() == deviceapi.StoreNone {
		return code("mode_required")
	}
	s.st.Store.Lookups++
	if c := s.st.Store.Refuse; c != "" {
		return code(c)
	}
	return nil
}

func (s *Server) storeAuth() map[string]any {
	st := s.st.Store
	state := st.SignIn
	if state == "" {
		state = deviceapi.SignInIdle
	}
	in := map[string]any{"state": state}
	if st.Error != "" {
		in["error"] = st.Error
	}
	accounts := []string{}
	if s.st.Services.MicroG {
		accounts = append(accounts, s.st.Services.Accounts...)
	}
	out := map[string]any{"mode": s.storeMode(), "accounts": accounts, "signIn": in}
	if st.Account != "" {
		out["account"] = st.Account
	}
	return out
}

func (s *Server) offer(pkg string) map[string]any {
	i := slices.IndexFunc(s.st.Store.Apps, func(a map[string]any) bool { return a["package"] == pkg })
	if i < 0 {
		return nil
	}
	return s.st.Store.Apps[i]
}

var detailKeys = []string{
	"certSha256", "libraries", "description", "changes", "screenshots", "ads", "inAppPurchases", "ageRating", "stars", "contact", "privacyPolicy", "permissions", "dataSafety",
}

func without(a map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for k, v := range a {
		if !slices.Contains(keys, k) {
			out[k] = v
		}
	}
	return out
}

func (s *Server) storeHandlers() {
	locked := func(check func() error, f Handler) Handler {
		return func(c *Call) (any, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if err := check(); err != nil {
				return nil, err
			}
			return f(c)
		}
	}
	h := s.handlers
	h["store.auth.status"] = locked(s.storeOn, func(*Call) (any, error) { return s.storeAuth(), nil })
	h["store.auth.select"] = locked(s.storeOn, s.storeSelect)
	h["store.search"] = locked(s.storeLookup, func(c *Call) (any, error) {
		var p struct{ Query, Page string }
		if err := decode(c, &p); err != nil || strings.TrimSpace(p.Query) == "" || len([]rune(p.Query)) > deviceapi.MaxStoreQuery {
			return nil, bad()
		}
		found := []map[string]any{}
		for _, a := range s.st.Store.Apps {
			if strings.Contains(strings.ToLower(text(a["name"])+" "+text(a["package"])), strings.ToLower(p.Query)) {
				found = append(found, without(a, detailKeys...))
			}
		}
		size := s.st.Store.PageSize
		if size == 0 {
			size = 50
		}
		from := 0
		if p.Page != "" {
			if n, err := fmt.Sscanf(p.Page, "page-%d", &from); n != 1 || err != nil || from > len(found) {
				return nil, bad()
			}
		}
		out := map[string]any{"apps": found[from:min(from+size, len(found))]}
		if from+size < len(found) {
			out["next"] = fmt.Sprintf("page-%d", from+size)
		}
		return out, nil
	})
	h["store.details"] = locked(s.storeLookup, func(c *Call) (any, error) {
		var p struct{ Packages []string }
		if err := decode(c, &p); err != nil || len(p.Packages) == 0 || len(p.Packages) > deviceapi.MaxStoreDetails {
			return nil, bad()
		}
		apps, missing := []map[string]any{}, []string{}
		for _, pkg := range p.Packages {
			switch a := s.offer(pkg); {
			case a == nil:
				missing = append(missing, pkg)
			case len(p.Packages) > 1:
				apps = append(apps, without(a, detailKeys[2:]...))
			default:
				apps = append(apps, a)
			}
		}
		return map[string]any{"apps": apps, "missing": missing}, nil
	})
	h["store.reviews"] = func(c *Call) (any, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.st.Store.Reviews == nil {
			return nil, code("unknown_method")
		}
		var p struct{ Package, Page string }
		if err := decode(c, &p); err != nil || p.Package == "" {
			return nil, bad()
		}
		if err := s.storeLookup(); err != nil {
			return nil, err
		}
		list := s.st.Store.Reviews
		if p.Page == "" && len(list) > 1 {
			return map[string]any{"reviews": list[:1], "next": "more"}, nil
		}
		return map[string]any{"reviews": list[min(1, len(list)-1):]}, nil
	}
	h["store.updates"] = locked(s.storeLookup, s.storeUpdates)
	h["store.install"] = locked(s.storeOn, s.storeInstall)
	h["store.installs"] = locked(s.storeOn, func(*Call) (any, error) {
		return map[string]any{"installs": append([]StoreInstall{}, s.st.Store.Installs...)}, nil
	})
	h["store.cancel"] = locked(s.storeOn, func(c *Call) (any, error) {
		var p struct{ ID string }
		if err := decode(c, &p); err != nil {
			return nil, err
		}
		i := s.storeRunning(func(x StoreInstall) bool { return x.ID == p.ID })
		if i < 0 {
			return nil, notFound()
		}
		x := &s.st.Store.Installs[i]
		if slices.Index(runningStages, x.Stage) >= slices.Index(runningStages, deviceapi.StageCommitting) {
			return nil, code("rejected")
		}
		x.Stage, x.Code = deviceapi.StageFailed, "cancelled"
		failed := storeFailed(*x)
		c.After(func() { s.Emit(deviceapi.EventStoreFailed, failed) })
		return map[string]string{"id": p.ID}, nil
	})
}

func storeFailed(x StoreInstall) map[string]any {
	return map[string]any{"id": x.ID, "package": x.Package, "versionCode": x.VersionCode, "code": x.Code, "message": x.Code}
}

func (s *Server) storeRunning(is func(StoreInstall) bool) int {
	return slices.IndexFunc(s.st.Store.Installs, func(x StoreInstall) bool { return slices.Contains(runningStages, x.Stage) && is(x) })
}

func (s *Server) storeSelect(c *Call) (any, error) {
	var p deviceapi.StoreSelect
	if err := decode(c, &p); err != nil || !slices.Contains(deviceapi.StoreModes, p.Mode) {
		return nil, bad()
	}
	st := &s.st.Store
	if p.Mode == deviceapi.StoreMicroG {
		if !s.st.Services.MicroG {
			return nil, code("rejected")
		}
		known := s.st.Services.Accounts
		switch {
		case p.Account == "" && len(known) != 1:
			return nil, code("account_required")
		case p.Account == "":
			p.Account = known[0]
		case !slices.Contains(known, p.Account):
			return nil, code("account_unknown")
		}
	}
	if p.Display != 0 && !slices.ContainsFunc(s.st.Displays, func(d deviceapi.Display) bool { return d.ID == p.Display }) {
		return nil, notFound()
	}
	if a := st.Action; a != "" && (p.Mode == deviceapi.StoreMicroG || p.Mode == deviceapi.StoreManual) {
		top, pkg := StoreSignInComponent, deviceapi.PackageStore
		if a == deviceapi.StoreSignIn {
			st.SignIn = deviceapi.SignInOpen
		} else {
			top, pkg = ConsentComponent, deviceapi.PackageGoogleServices
		}
		s.st.Tasks = append(slices.DeleteFunc(s.st.Tasks, func(t deviceapi.Task) bool { return t.TaskID == 800+p.Display }), deviceapi.Task{TaskID: 800 + p.Display, Display: p.Display, Package: pkg, Top: top})
		return map[string]any{"action": a, "display": p.Display, "status": s.storeAuth()}, nil
	}
	st.Mode, st.Account, st.SignIn, st.Error = p.Mode, p.Account, "", ""
	return map[string]any{"status": s.storeAuth()}, nil
}

func storeUsers(p deviceapi.Package) []int {
	if len(p.Users) == 0 {
		return []int{0}
	}
	return slices.Clone(p.Users)
}

func storeSigned(p deviceapi.Package, certs []string) bool {
	return slices.ContainsFunc(append(slices.Clone(p.Signers), p.Lineage...), func(c string) bool { return slices.Contains(certs, c) })
}

func (s *Server) storeUpdates(c *Call) (any, error) {
	var p struct{ Packages []string }
	if err := decode(c, &p); err != nil || len(p.Packages) > deviceapi.MaxStoreUpdates {
		return nil, bad()
	}
	updates, missing, checked := []map[string]any{}, []string{}, 0
	for _, x := range s.st.Packages {
		if x.System || len(p.Packages) > 0 && !slices.Contains(p.Packages, x.Package) {
			continue
		}
		checked++
		a := s.offer(x.Package)
		if a == nil {
			missing = append(missing, x.Package)
			continue
		}
		if a["available"] != true || number(a["versionCode"]) <= x.VersionCode {
			continue
		}
		updates = append(updates, map[string]any{
			"package": x.Package, "name": a["name"], "icon": a["icon"], "versionCode": a["versionCode"], "versionName": a["versionName"], "size": a["size"], "updated": a["updated"], "free": a["free"],
			"certSha256": words(a["certSha256"]), "installed": map[string]any{"versionCode": x.VersionCode, "versionName": x.VersionName}, "users": storeUsers(x), "signerMatch": storeSigned(x, words(a["certSha256"])),
		})
	}
	return map[string]any{"updates": updates, "missing": missing, "checked": checked, "truncated": false}, nil
}

func (s *Server) storeInstall(c *Call) (any, error) {
	var p deviceapi.StoreInstall
	if err := decode(c, &p); err != nil {
		return nil, err
	}
	at := slices.IndexFunc(s.st.Packages, func(x deviceapi.Package) bool { return x.Package == p.Package })
	if len(p.Users) == 0 && at >= 0 {
		p.Users = storeUsers(s.st.Packages[at])
	}
	if p.Package == "" || p.VersionCode < 1 || len(p.Users) == 0 {
		return nil, bad()
	}
	if slices.Contains(deviceapi.BundledPackages, p.Package) {
		return nil, code("blocked")
	}
	for _, u := range p.Users {
		if u != 0 && !slices.ContainsFunc(s.st.Profiles, func(x deviceapi.AndroidProfile) bool { return x.User == u }) {
			return nil, notFound()
		}
	}
	if s.storeRunning(func(x StoreInstall) bool { return x.ID == p.ID || x.Package == p.Package }) >= 0 {
		return nil, code("busy")
	}
	if p.ID == "" {
		s.next++
		p.ID = fmt.Sprintf("store-%d", s.next)
	}
	x := StoreInstall{ID: p.ID, Package: p.Package, VersionCode: p.VersionCode, Users: p.Users, Stage: deviceapi.StageQueued, Signers: p.ExpectedSigners, Grant: p.Grant}
	if s.st.Store.Hold != "" {
		x.Stage, x.Bytes, x.Total = s.st.Store.Hold, 400, 1000
	}
	s.st.Store.Installs = append(s.st.Store.Installs, x)
	switch {
	case s.st.Store.Hold != "":
		c.After(func() { s.Emit(deviceapi.EventStoreProgress, x) })
	default:
		c.After(func() { s.StoreFinish(p.ID) })
	}
	return map[string]any{"id": p.ID, "queued": 0}, nil
}

func (s *Server) storeRefusal(x StoreInstall) string {
	a := s.offer(x.Package)
	at := slices.IndexFunc(s.st.Packages, func(p deviceapi.Package) bool { return p.Package == x.Package })
	if c := s.st.Store.Failures[x.Package]; c != "" {
		return c
	}
	if s.storeMode() == deviceapi.StoreNone {
		return "mode_required"
	}
	if a == nil {
		return "not_found"
	}
	certs := words(a["certSha256"])
	switch {
	case a["available"] != true:
		return "not_supported"
	case number(a["versionCode"]) != x.VersionCode:
		return "outdated"
	case at >= 0 && s.st.Packages[at].VersionCode > x.VersionCode:
		return "downgrade"
	case len(certs) == 0, at >= 0 && !storeSigned(s.st.Packages[at], certs):
		return "signature"
	case len(x.Signers) > 0 && !slices.ContainsFunc(x.Signers, func(c string) bool { return slices.Contains(certs, c) }):
		return "signature"
	}
	return ""
}

// StoreFinish ends an install that waits, as the phone would.
func (s *Server) StoreFinish(id string) {
	s.mu.Lock()
	i := s.storeRunning(func(x StoreInstall) bool { return x.ID == id })
	if i < 0 {
		s.mu.Unlock()
		return
	}
	x := &s.st.Store.Installs[i]
	if x.Code = s.storeRefusal(*x); x.Code != "" {
		x.Stage = deviceapi.StageFailed
		failed := storeFailed(*x)
		s.mu.Unlock()
		s.Emit(deviceapi.EventStoreFailed, failed)
		return
	}
	x.Stage = deviceapi.StageInstalled
	a := s.offer(x.Package)
	at := slices.IndexFunc(s.st.Packages, func(p deviceapi.Package) bool { return p.Package == x.Package })
	done := map[string]any{"id": x.ID, "package": x.Package, "versionCode": x.VersionCode, "versionName": a["versionName"], "splits": []string{"base"}, "ms": 10}
	if at < 0 {
		at = len(s.st.Packages)
		s.st.Packages = append(s.st.Packages, deviceapi.Package{Package: x.Package, Enabled: true, Signers: words(a["certSha256"])[:1], Users: slices.Clone(x.Users)})
		if slices.Contains(x.Users, 0) {
			s.st.Apps = append(s.st.Apps, deviceapi.App{Package: x.Package, Activity: x.Package + ".Main", Label: text(a["name"])})
		}
	} else {
		done["previous"] = s.st.Packages[at].VersionCode
	}
	p := &s.st.Packages[at]
	p.VersionCode, p.VersionName, p.Installer = x.VersionCode, text(a["versionName"]), deviceapi.PackagePlayStandIn
	p.Users = append(storeUsers(*p), x.Users...)
	slices.Sort(p.Users)
	p.Users = slices.Compact(p.Users)
	done["users"] = slices.Clone(p.Users)
	if c := s.st.Store.Late[x.Package]; c != "" {
		x.Stage, x.Code = deviceapi.StageFailed, c
		failed := storeFailed(*x)
		failed["installed"], failed["users"] = true, done["users"]
		s.mu.Unlock()
		s.Emit(deviceapi.EventStoreFailed, failed)
		return
	}
	total, pkg := number(a["size"]), x.Package
	s.mu.Unlock()
	s.Emit(deviceapi.EventStoreProgress, StoreInstall{ID: id, Package: pkg, Stage: deviceapi.StageDownloading, Bytes: total, Total: total})
	s.Emit(deviceapi.EventStoreInstalled, done)
}
