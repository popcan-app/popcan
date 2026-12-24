package vault

import (
	"context"
	"encoding/json"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/totp"
)

const (
	maxAutofillRecords = 2000
	filledSummary      = "Filled by autofill"
)

// AutofillAppBinding is one app a Stash entry is bound to, with the signing certificate remembered for it. Target is the
// stored binding string ("com.pkg" or "com.pkg@<user>"); Cert is the base64url SHA-256 of the signing certificate, empty
// until the first confirmed fill binds it (trust on first use).
type AutofillAppBinding struct {
	Target  string
	Package string
	User    int
	Cert    string
}

// AutofillRecord is a password or one-time-code entry with its bindings, for matching. It carries no secret value.
type AutofillRecord struct {
	ID       string
	Kind     Kind
	Label    string
	Username string
	Sites    []string
	Apps     []AutofillAppBinding
	Readers  StashReaders
}

// AutofillSecret is the value to fill after the user picked an entry. Only one of Password or OTP is set.
type AutofillSecret struct {
	Username string
	Password string
	OTP      string
}

// AutofillRecords lists the password and one-time-code entries with their site and app bindings, for autofill matching.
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
		rec := AutofillRecord{ID: r.ID, Kind: Kind(r.Kind), Label: r.Name, Username: r.Username, Sites: []string{}, Apps: []AutofillAppBinding{}}
		var meta StashMeta
		_ = json.Unmarshal([]byte(r.Meta), &meta)
		rec.Readers = meta.Readers
		var sites []string
		_ = json.Unmarshal([]byte(r.Sites), &sites)
		rec.Sites = sites
		var apps []string
		_ = json.Unmarshal([]byte(r.Apps), &apps)
		for _, target := range apps {
			pkg, user, ok := deviceapi.ParseAppTarget(target)
			if !ok {
				continue
			}
			rec.Apps = append(rec.Apps, AutofillAppBinding{Target: target, Package: pkg, User: user, Cert: certs[r.ID+"\x00"+target]})
		}
		out = append(out, rec)
	}
	return out, nil
}

// Open says whether an entry may be filled while these use the phone. "Ask me each time" is a no here: a tap on the phone
// asks nobody, and a sign-in request does.
func (r StashReaders) Open(by []StashActor) bool {
	for _, a := range by {
		ok := false
		switch a.Kind {
		case byOwner:
			ok = true
		case "agent":
			ok = r.Agents == "always"
		case byClient:
			ok = r.MCP == "always"
		case "skill":
			ok = r.Skills == "bound" || r.Skills == "always"
		case "task":
			ok = r.Agents == "always" && (r.Skills == "bound" || r.Skills == "always")
		}
		if !ok {
			return false
		}
	}
	return len(by) > 0
}

// AutofillReveal resolves the value of the picked entry for everyone who uses the phone right now, when the entry is open
// to all of them, and records the fill in its history. The caller never sees the sealed data; only the value to fill is
// returned.
func (s *Service) AutofillReveal(ctx context.Context, entryID string, by []StashActor) (AutofillSecret, error) {
	r, err := s.get(ctx, entryID)
	if err != nil {
		return AutofillSecret{}, err
	}
	if r.Kind != string(KindPassword) && r.Kind != string(KindOTP) {
		return AutofillSecret{}, ErrInvalid
	}
	var meta StashMeta
	if json.Unmarshal([]byte(r.Meta), &meta) != nil || !meta.Readers.Open(by) {
		return AutofillSecret{}, ErrClosed
	}
	sec, err := s.openSecret(r.ID, r.Sealed)
	if err != nil {
		return AutofillSecret{}, err
	}
	value := sec.Value
	if r.Ref != "" {
		if value, err = s.resolve(r.Ref); err != nil {
			return AutofillSecret{}, err
		}
	}
	out := AutofillSecret{Username: r.Username}
	switch Kind(r.Kind) {
	case KindOTP:
		b, err := totp.ParseSecret(value)
		if err != nil {
			return AutofillSecret{}, ErrInvalid
		}
		out.OTP, _ = totp.Code(b, s.now())
	default:
		out.Password = value
	}
	for _, a := range by {
		if err := s.history(ctx, s.st.Q, r.ID, a, "read", filledSummary); err != nil {
			return AutofillSecret{}, err
		}
	}
	return out, nil
}

// AutofillFilled hands every password filled since then, with the time of its last fill, to f.
func (s *Service) AutofillFilled(ctx context.Context, since time.Time, f func(password string, at time.Time)) error {
	rows, err := s.st.Q.StashFilledSince(ctx, db.StashFilledSinceParams{Summary: filledSummary, Since: since.Unix()})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if v, err := s.Part(ctx, r.EntryID, PartPassword); err == nil {
			f(v, time.Unix(r.At, 0))
		}
	}
	return nil
}

// AutofillBindCert remembers the signing certificate of an app binding that had none, on the first confirmed fill. It
// never overwrites a cert already bound, so a repackaged app with a different certificate can never rebind an entry.
func (s *Service) AutofillBindCert(ctx context.Context, entryID, target, cert string) error {
	if _, _, ok := deviceapi.ParseAppTarget(target); cert == "" || !ok {
		return ErrInvalid
	}
	return s.st.Q.StashBindAppCert(ctx, db.StashBindAppCertParams{EntryID: entryID, Target: target, Cert: cert})
}
