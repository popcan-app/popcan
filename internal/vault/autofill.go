package vault

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	maxAutofillRecords = 2000
	filledSummary      = "Filled by autofill"
	givenSummary       = "Sent to the phone by autofill"
	typedSummary       = "Typed on the phone and saved"
	unfilledSummary    = "Not filled in by autofill"
)

// AutofillAppBinding is one app a Stash entry is bound to, with the signing certificate remembered for it. Target is the
// stored binding string ("com.pkg", "com.pkg@<user>", or "com.pkg@0" for the main profile alone, which sets Main); Cert is the base64url SHA-256 of the signing certificate, empty
// until the first confirmed fill binds it (trust on first use).
type AutofillAppBinding struct {
	Target  string
	Package string
	User    int
	Main    bool
	Cert    string
}

// AutofillRecord is a login with its bindings, for matching. It carries no secret value.
type AutofillRecord struct {
	ID        string
	Label     string
	Username  string
	Sites     []string
	Apps      []AutofillAppBinding
	Access    Access
	NoClients bool
	// Email is the mail address of a login that also has a user name.
	Email string
	// Takes says that a password typed on the phone may go into it: not into one a client made, nor over a reference.
	Takes bool
	// Unplaced is a login that lost its last app: it is used nowhere until the owner chooses one.
	Unplaced bool
}

// For says whether the login may be used in this app of an Android profile, 0 for the main one.
func (r AutofillRecord) For(pkg string, profile int) bool {
	apps := make([]string, 0, len(r.Apps))
	for _, a := range r.Apps {
		apps = append(apps, a.Target)
	}
	return bound{apps, r.Unplaced}.usable(pkg, profile)
}

// AutofillWant is what the form has fields for. Nothing else is given.
type AutofillWant struct {
	Login    bool
	Password bool
	Code     bool
}

// AutofillSecret is what to fill after the user picked a login.
type AutofillSecret struct {
	Username string
	Password string
	OTP      string
	// Notes are the lines of the history that AutofillDone ends.
	Notes []int64
}

// AutofillRecords lists the logins with their site and app bindings, for autofill matching.
// It opens no sealed secret and returns no value. The list is bounded (MOD-13); most recently updated entries win.
func (s *Service) AutofillRecords(ctx context.Context) ([]AutofillRecord, error) {
	rows, err := s.st.Q.StashAutofillList(ctx, maxAutofillRecords)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	certRows, err := s.st.Q.StashAppCerts(ctx, ids)
	if err != nil {
		return nil, err
	}
	certs := map[string]string{}
	for _, c := range certRows {
		certs[c.EntryID+"\x00"+c.Target] = c.Cert
	}
	out := make([]AutofillRecord, 0, len(rows))
	for _, r := range rows {
		rec := AutofillRecord{ID: r.ID, Label: r.Name, Username: cmp.Or(r.Username, r.Email), Email: r.Email, Takes: r.Ref == "" && r.ByKind != byClient, Access: Access(r.Access), NoClients: r.NoClients == 1, Unplaced: r.Unplaced == 1, Sites: []string{}, Apps: []AutofillAppBinding{}}
		var sites []string
		_ = json.Unmarshal([]byte(r.Sites), &sites)
		rec.Sites = sites
		var apps []string
		_ = json.Unmarshal([]byte(r.Apps), &apps)
		for _, target := range apps {
			pkg, user, main, ok := loginApp(target)
			if !ok {
				continue
			}
			rec.Apps = append(rec.Apps, AutofillAppBinding{Target: target, Package: pkg, User: user, Main: main, Cert: certs[r.ID+"\x00"+target]})
		}
		out = append(out, rec)
	}
	return out, nil
}

// Open says whether an entry may be filled while these use the phone. "Ask me every time" is a no for all but the owner: a
// tap on the phone asks nobody, and a sign-in request does.
func Open(a Access, noClients bool, by []StashActor) bool {
	for _, w := range by {
		if w.Kind != byOwner && (a != AccessAll || !slices.Contains([]string{"agent", byClient, "skill", "task"}, w.Kind) || noClients && w.Kind == byClient) {
			return false
		}
	}
	return len(by) > 0
}

// AutofillReveal resolves the value of the picked entry for everyone who uses the phone right now, when the entry is open
// to all of them and may be used at that place, and notes in its history what of it went to the phone. The caller never sees the sealed data; only the value to fill is
// returned.
func (s *Service) AutofillReveal(ctx context.Context, entryID string, want AutofillWant, at Place, by []StashActor) (AutofillSecret, error) {
	r, err := s.get(ctx, entryID)
	if err != nil {
		return AutofillSecret{}, err
	}
	if r.Kind != string(KindLogin) || r.Own == 1 {
		return AutofillSecret{}, ErrInvalid
	}
	if !Open(Access(r.Access), r.NoClients == 1, by) || !boundTo(r).usableAt(at.App) {
		return AutofillSecret{}, ErrClosed
	}
	var out AutofillSecret
	var given []string
	if name := cmp.Or(r.Username, r.Email); want.Login && name != "" {
		out.Username, given = name, append(given, PartLogin)
	}
	if want.Password && r.HasPassword == 1 {
		if out.Password, err = s.valueOf(r); err != nil {
			return AutofillSecret{}, err
		}
		given = append(given, PartPassword)
	}
	if want.Code && r.HasCode == 1 {
		c, err := s.codeOf(r)
		if err != nil {
			return AutofillSecret{}, err
		}
		out.OTP = c.Code
		given = append(given, PartCode)
	}
	if len(given) == 0 {
		return out, nil
	}
	for _, a := range by {
		n, err := s.line(ctx, s.st.Q, r.ID, a, mark{change: "give", summary: givenSummary, used: strings.Join(given, " "), place: at})
		if err != nil {
			return AutofillSecret{}, err
		}
		out.Notes = append(out.Notes, n)
	}
	return out, nil
}

// AutofillDone writes what became of a login that AutofillReveal gave out. Only one that was filled in counts as used.
func (s *Service) AutofillDone(ctx context.Context, notes []int64, filled bool) error {
	if len(notes) == 0 {
		return nil
	}
	p := db.StashGiveEndParams{Change: "give", Summary: unfilledSummary, Ids: notes}
	if filled {
		p.Change, p.Summary = "read", filledSummary
	}
	return s.st.Q.StashGiveEnd(ctx, p)
}

// AutofillFilled hands every password sent to the phone or typed there and saved since then, with the last time, to f.
func (s *Service) AutofillFilled(ctx context.Context, since time.Time, f func(password string, at time.Time)) error {
	rows, err := s.st.Q.StashFilledSince(ctx, db.StashFilledSinceParams{Filled: filledSummary, Typed: typedSummary, Since: since.Unix()})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if v, err := s.PartToHide(ctx, r.EntryID, PartPassword); err == nil {
			f(v, time.Unix(r.At, 0))
		}
	}
	return nil
}

// AutofillBindCert remembers the signing certificate of an app binding that had none, on the first confirmed fill. It
// never overwrites a cert already bound, so a repackaged app with a different certificate can never rebind an entry.
func (s *Service) AutofillBindCert(ctx context.Context, entryID, target, cert string) error {
	if _, _, _, ok := loginApp(target); cert == "" || !ok {
		return ErrInvalid
	}
	return s.st.Q.StashBindAppCert(ctx, db.StashBindAppCertParams{EntryID: entryID, Target: target, Cert: cert})
}
