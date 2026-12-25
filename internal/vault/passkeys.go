package vault

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"
	"sync"

	"github.com/fxamacker/cbor/v2"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// algES256 is the only credential algorithm Popcan's authenticator supports (WebAuthn COSE ES256).
const algES256 = -7

const (
	flagUP = 0x01 // user present
	flagUV = 0x04 // user verified
	flagBE = 0x08 // backup eligible
	flagBS = 0x10 // backup state
	flagAT = 0x40 // attested credential data present

	maxPasskeyList  = 500
	credentialIDLen = 16

	markOlder    = "older"
	markReplaced = "replaced"
)

var (
	// ErrExcluded is returned when a registration excludes a credential the server already holds.
	ErrExcluded = errors.New("stash: passkey already registered")
	// ErrUnsupported is returned when the relying party offers no algorithm the server can use.
	ErrUnsupported = errors.New("stash: no supported passkey algorithm")
)

// passkeyData is the sealed half of a passkey: the private key never leaves the server.
type passkeyData struct {
	CredentialID    string `json:"credentialId"`
	RPID            string `json:"rpId"`
	UserHandle      string `json:"userHandle"`
	UserName        string `json:"userName"`
	UserDisplayName string `json:"userDisplayName,omitempty"`
	PrivateKey      []byte `json:"privateKey"`
	Alg             int    `json:"alg"`
	LastUsed        int64  `json:"lastUsed,omitempty"`
}

// PasskeyCreated is what the device needs to finish a WebAuthn registration.
type PasskeyCreated struct {
	CredentialID      string
	AttestationObject []byte
	AuthenticatorData []byte
	PublicKey         []byte
	Alg               int

	entry string
	made  bool
	marks map[string]string
}

// PasskeyAssertion is what the device needs to finish a WebAuthn sign-in.
type PasskeyAssertion struct {
	CredentialID      string
	AuthenticatorData []byte
	Signature         []byte
	UserHandle        string
}

// ctap2 is the canonical CBOR encoder WebAuthn attestation uses. The options are constant and valid, so EncMode never
// errors here; the error is dropped rather than panicked on (MOD-7, SEC-10).
var ctap2 = sync.OnceValue(func() cbor.EncMode {
	em, _ := cbor.CTAP2EncOptions().EncMode()
	return em
})

// Passkeys lists the credentials that may be used somewhere, as metadata for passkeys.sync; it carries no private key.
func (s *Service) Passkeys(ctx context.Context) ([]deviceapi.Passkey, error) {
	rows, err := s.passkeysAt(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make([]deviceapi.Passkey, 0, len(rows))
	for _, r := range rows {
		if slices.Contains(r.users, noProfile) {
			continue
		}
		out = append(out, deviceapi.Passkey{
			ID: r.key.CredentialID, RPID: r.key.RPID, UserName: r.key.UserName,
			UserDisplayName: r.key.UserDisplayName, UserHandle: r.key.UserHandle, LastUsed: r.row.LastUsed, Users: r.users,
		})
	}
	return out, nil
}

type storedPasskey struct {
	row db.StashPasskey
	key passkeyData
	// users are the profiles the login belongs to, none for a login that belongs to all and noProfile for one without any.
	users []int
}

func (p storedPasskey) in(user int) bool { return offeredIn(p.users, user) }

func offeredIn(users []int, user int) bool {
	return len(users) == 0 || user != noProfile && slices.Contains(users, user)
}

// covers says whether a passkey for these profiles is offered wherever one for the others is.
func covers(users, others []int) bool {
	return len(users) == 0 || len(others) > 0 && !slices.ContainsFunc(others, func(u int) bool { return !slices.Contains(users, u) })
}

// profilesOf are the profiles a login belongs to: those of its apps when each names one. An app without a profile stands
// for that app in every profile, as for autofill.
func profilesOf(apps []string) []int {
	var out []int
	for _, a := range apps {
		_, user, main, ok := loginApp(a)
		if !ok {
			continue
		}
		if user == 0 && !main {
			return nil
		}
		if !slices.Contains(out, user) {
			out = append(out, user)
		}
	}
	slices.Sort(out)
	return out
}

// passkeysAt opens the passkeys of a relying party, or of all, newest first.
func (s *Service) passkeysAt(ctx context.Context, rpID string) ([]storedPasskey, error) {
	rows, err := s.st.Q.StashPasskeyList(ctx, db.StashPasskeyListParams{RpID: rpID, Lim: maxPasskeyList})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	key, err := s.keys.Load()
	if err != nil {
		return nil, err
	}
	out := make([]storedPasskey, 0, len(rows))
	for _, x := range rows {
		r := x.StashPasskey
		b, err := open(key, r.ID, r.Sealed)
		var p passkeyData
		if err != nil || json.Unmarshal(b, &p) != nil || p.CredentialID != r.ID || p.RPID != r.RpID {
			continue
		}
		out = append(out, storedPasskey{row: r, key: p, users: bound{listOf(x.Apps), x.Unplaced == 1}.profiles()})
	}
	return out, nil
}

// CreatePasskey answers a WebAuthn registration: it generates an ES256 key, stores it sealed in the login
// into, or in a new one when it is empty, and returns the attestation. Older passkeys of the same account stay, marked.
func (s *Service) CreatePasskey(ctx context.Context, in deviceapi.PasskeyCreate, into string, by StashActor) (PasskeyCreated, error) {
	if in.RP.ID == "" || in.User.ID == "" {
		return PasskeyCreated{}, ErrInvalid
	}
	if !slices.ContainsFunc(in.PubKeyCredParams, func(p deviceapi.CredentialParam) bool { return p.Alg == algES256 }) {
		return PasskeyCreated{}, ErrUnsupported
	}
	held, err := s.passkeysAt(ctx, in.RP.ID)
	if err != nil {
		return PasskeyCreated{}, err
	}
	if len(held) == maxPasskeyList {
		return PasskeyCreated{}, ErrFull
	}
	for _, p := range held {
		if p.in(in.AndroidUser) && slices.ContainsFunc(in.ExcludeCredentials, func(c deviceapi.CredentialDescriptor) bool { return c.ID == p.key.CredentialID }) {
			return PasskeyCreated{}, ErrExcluded
		}
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return PasskeyCreated{}, err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return PasskeyCreated{}, err
	}
	spki, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		return PasskeyCreated{}, err
	}
	raw := make([]byte, credentialIDLen)
	if _, err := rand.Read(raw); err != nil {
		return PasskeyCreated{}, err
	}
	credID := base64.RawURLEncoding.EncodeToString(raw)
	pk := passkeyData{
		CredentialID: credID, RPID: in.RP.ID, UserHandle: in.User.ID,
		UserName: textcap.Line(in.User.Name, 300), UserDisplayName: textcap.Line(in.User.DisplayName, 300),
		PrivateKey: pkcs8, Alg: algES256,
	}
	authData, err := registrationAuthData(pk, &priv.PublicKey, raw)
	if err != nil {
		return PasskeyCreated{}, err
	}
	attObj, err := ctap2().Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": authData})
	if err != nil {
		return PasskeyCreated{}, err
	}
	name := textcap.Line(in.RP.Name, 200)
	if name == "" {
		name = in.RP.ID
	}
	done := PasskeyCreated{CredentialID: credID, AttestationObject: attObj, AuthenticatorData: authData, PublicKey: spki, Alg: algES256, made: into == "", marks: map[string]string{}}
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		id := into
		var users []int
		if id == "" {
			create := StashInput{Kind: KindLogin, Name: name, Username: pk.UserName, Sites: []string{in.RP.ID}}
			if id, err = s.create(ctx, q, create, by); err != nil {
				return err
			}
		} else {
			r, err := s.saveInto(ctx, q, id, by)
			if err != nil {
				return err
			}
			if users = boundTo(r).profiles(); !offeredIn(users, in.AndroidUser) {
				return ErrNotFound
			}
		}
		done.entry = id
		for _, p := range held {
			if p.key.UserHandle == pk.UserHandle && covers(users, p.users) {
				done.marks[p.row.ID] = p.row.Mark
				if err := q.StashPasskeyMark(ctx, db.StashPasskeyMarkParams{Mark: markOlder, ID: p.row.ID}); err != nil {
					return err
				}
			}
		}
		return s.addPasskey(ctx, q, id, pk, s.now().Unix())
	})
	if err != nil {
		return PasskeyCreated{}, err
	}
	return done, nil
}

// ForgetPasskey takes back a passkey the app never got, with the login made for it, as if it had not been created.
func (s *Service) ForgetPasskey(ctx context.Context, c PasskeyCreated, by StashActor) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		n, err := q.StashPasskeyDelete(ctx, db.StashPasskeyDeleteParams{ID: c.CredentialID, EntryID: c.entry})
		if err != nil || n == 0 {
			return err
		}
		for id, mark := range c.marks {
			if err := q.StashPasskeyMark(ctx, db.StashPasskeyMarkParams{Mark: mark, ID: id}); err != nil {
				return err
			}
		}
		if err := q.StashCountPasskeys(ctx, c.entry); err != nil {
			return err
		}
		r, err := q.StashGet(ctx, c.entry)
		if err != nil {
			return err
		}
		if c.made && r.HasPassword == 0 && r.HasCode == 0 && r.Passkeys == 0 {
			return s.purge(ctx, q, r.ID)
		}
		return s.touch(ctx, q, r.ID, by, "Passkey removed, the app did not take it")
	})
}

// SignPasskey answers a WebAuthn assertion. It matches the credential to the request's relying party, so a request for a
// foreign origin, an unknown credential or one of another profile is refused; a discoverable request without a credential id is refused when more
// than one account has a credential for the relying party, rather than signed as an arbitrary one. Of several for one
// account the newest signs. The sign counter stays zero, which WebAuthn reads as "not counted": a counter set back by a restored copy would lock the owner out.
func (s *Service) SignPasskey(ctx context.Context, credentialID, rpID string, user int, clientDataHash []byte, by StashActor) (PasskeyAssertion, error) {
	if rpID == "" || len(clientDataHash) == 0 {
		return PasskeyAssertion{}, ErrInvalid
	}
	held, err := s.passkeysAt(ctx, rpID)
	if err != nil {
		return PasskeyAssertion{}, err
	}
	var match *storedPasskey
	for i, p := range held {
		switch {
		case !p.in(user):
		case credentialID != "" && p.key.CredentialID != credentialID:
		case match == nil:
			match = &held[i]
		case match.key.UserHandle != p.key.UserHandle:
			return PasskeyAssertion{}, ErrNotFound
		case match.row.Mark != "" && p.row.Mark == "":
			match = &held[i]
		}
	}
	if match == nil {
		return PasskeyAssertion{}, ErrNotFound
	}
	priv, err := parseECDSA(match.key.PrivateKey)
	if err != nil {
		return PasskeyAssertion{}, err
	}
	authData := assertionAuthData(rpID)
	digest := sha256.Sum256(append(slices.Clone(authData), clientDataHash...))
	sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		return PasskeyAssertion{}, err
	}
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		n, err := q.StashPasskeyUsed(ctx, db.StashPasskeyUsedParams{LastUsed: s.now().UnixMilli(), ID: match.row.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		for _, p := range held {
			if match.row.Mark == "" && p.row.Mark == markOlder && p.key.UserHandle == match.key.UserHandle && covers(match.users, p.users) {
				if err := q.StashPasskeyMark(ctx, db.StashPasskeyMarkParams{Mark: markReplaced, ID: p.row.ID}); err != nil {
					return err
				}
			}
		}
		return s.noted(ctx, q, match.row.EntryID, by, mark{change: "read", summary: "Signed in with a passkey", used: partPasskey, place: Place{Site: rpID}})
	})
	if err != nil {
		return PasskeyAssertion{}, err
	}
	return PasskeyAssertion{CredentialID: match.key.CredentialID, AuthenticatorData: authData, Signature: sig, UserHandle: match.key.UserHandle}, nil
}

func parseECDSA(pkcs8 []byte) (*ecdsa.PrivateKey, error) {
	k, err := x509.ParsePKCS8PrivateKey(pkcs8)
	if err != nil {
		return nil, err
	}
	priv, ok := k.(*ecdsa.PrivateKey)
	if !ok {
		return nil, ErrKey
	}
	return priv, nil
}

func rpIDHash(rpID string) []byte {
	h := sha256.Sum256([]byte(rpID))
	return h[:]
}

func coseKey(pub *ecdsa.PublicKey) ([]byte, error) {
	raw, err := pub.Bytes()
	if err != nil {
		return nil, err
	}
	if len(raw) != 65 || raw[0] != 4 {
		return nil, ErrKey
	}
	return ctap2().Marshal(map[int]any{1: 2, 3: algES256, -1: 1, -2: raw[1:33], -3: raw[33:65]})
}

func registrationAuthData(pk passkeyData, pub *ecdsa.PublicKey, credIDRaw []byte) ([]byte, error) {
	cose, err := coseKey(pub)
	if err != nil {
		return nil, err
	}
	var b []byte
	b = append(b, rpIDHash(pk.RPID)...)
	b = append(b, flagUP|flagUV|flagBE|flagBS|flagAT)
	b = binary.BigEndian.AppendUint32(b, 0)
	b = append(b, make([]byte, 16)...) // AAGUID: all zero
	b = binary.BigEndian.AppendUint16(b, uint16(len(credIDRaw)))
	b = append(b, credIDRaw...)
	b = append(b, cose...)
	return b, nil
}

func assertionAuthData(rpID string) []byte {
	var b []byte
	b = append(b, rpIDHash(rpID)...)
	b = append(b, flagUP|flagUV|flagBE|flagBS)
	b = binary.BigEndian.AppendUint32(b, 0)
	return b
}
