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
)

var (
	// ErrExcluded is returned when a registration excludes a credential the server already holds.
	ErrExcluded = errors.New("stash: passkey already registered")
	// ErrUnsupported is returned when the relying party offers no algorithm the server can use.
	ErrUnsupported = errors.New("stash: no supported passkey algorithm")
)

// passkeyData is the sealed half of a passkey entry: the private key and sign counter never leave the server.
type passkeyData struct {
	CredentialID    string `json:"credentialId"`
	RPID            string `json:"rpId"`
	UserHandle      string `json:"userHandle"`
	UserName        string `json:"userName"`
	UserDisplayName string `json:"userDisplayName,omitempty"`
	PrivateKey      []byte `json:"privateKey"`
	SignCount       uint32 `json:"signCount"`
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

// Passkeys lists the credentials the server holds, as metadata for passkeys.sync; it carries no private key.
func (s *Service) Passkeys(ctx context.Context) ([]deviceapi.Passkey, error) {
	rows, err := s.passkeyRows(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]deviceapi.Passkey, 0, len(rows))
	for _, r := range rows {
		sec, err := s.openSecret(r.ID, r.Sealed)
		if err != nil || sec.Passkey == nil {
			continue
		}
		p := sec.Passkey
		out = append(out, deviceapi.Passkey{
			ID: p.CredentialID, RPID: p.RPID, UserName: p.UserName,
			UserDisplayName: p.UserDisplayName, UserHandle: p.UserHandle, LastUsed: p.LastUsed,
		})
	}
	return out, nil
}

func (s *Service) passkeyRows(ctx context.Context) ([]db.StashEntry, error) {
	list, err := s.st.Q.StashList(ctx, db.StashListParams{Kind: string(KindPasskey), Lim: maxPasskeyList})
	if err != nil {
		return nil, err
	}
	out := make([]db.StashEntry, 0, len(list))
	for _, row := range list {
		r, err := s.get(ctx, row.ID)
		if err != nil {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// CreatePasskey answers a WebAuthn registration: it generates an ES256 key, stores it sealed and returns the attestation.
func (s *Service) CreatePasskey(ctx context.Context, in deviceapi.PasskeyCreate, by StashActor) (PasskeyCreated, error) {
	if in.RP.ID == "" || in.User.ID == "" {
		return PasskeyCreated{}, ErrInvalid
	}
	if !slices.ContainsFunc(in.PubKeyCredParams, func(p deviceapi.CredentialParam) bool { return p.Alg == algES256 }) {
		return PasskeyCreated{}, ErrUnsupported
	}
	rows, err := s.passkeyRows(ctx)
	if err != nil {
		return PasskeyCreated{}, err
	}
	for _, r := range rows {
		sec, err := s.openSecret(r.ID, r.Sealed)
		if err != nil || sec.Passkey == nil || sec.Passkey.RPID != in.RP.ID {
			continue
		}
		if slices.ContainsFunc(in.ExcludeCredentials, func(c deviceapi.CredentialDescriptor) bool { return c.ID == sec.Passkey.CredentialID }) {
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
	pk := &passkeyData{
		CredentialID: credID, RPID: in.RP.ID, UserHandle: in.User.ID,
		UserName: textcap.Line(in.User.Name, 300), UserDisplayName: textcap.Line(in.User.DisplayName, 300),
		PrivateKey: pkcs8, SignCount: 0, Alg: algES256,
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
	v := ""
	create := StashInput{Kind: KindPasskey, Name: name, Username: pk.UserName, Value: &v, Sites: []string{in.RP.ID}}
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		id, err := s.create(ctx, q, create, by)
		if err != nil {
			return err
		}
		r, err := q.StashGet(ctx, id)
		if err != nil {
			return err
		}
		sec, err := s.openSecret(id, r.Sealed)
		if err != nil {
			return err
		}
		sec.Passkey = pk
		sealed, err := s.sealSecret(id, sec)
		if err != nil {
			return err
		}
		if err := q.StashUpdate(ctx, db.StashUpdateParams{
			Name: r.Name, Slug: r.Slug, Username: r.Username, Note: r.Note, Sealed: sealed, Ref: r.Ref,
			Meta: r.Meta, Sites: r.Sites, Apps: r.Apps, Devices: r.Devices,
			ByKind: by.Kind, ByName: by.Name, UpdatedAt: s.now().Unix(), ID: id,
		}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return PasskeyCreated{}, err
	}
	return PasskeyCreated{CredentialID: credID, AttestationObject: attObj, AuthenticatorData: authData, PublicKey: spki, Alg: algES256}, nil
}

// SignPasskey answers a WebAuthn assertion. It matches the credential to the request's relying party, so a request for a
// foreign origin or an unknown credential is refused; a discoverable request without a credential id is refused when more
// than one resident credential exists for the relying party, rather than signed as an arbitrary account; it bumps the
// sign counter inside the same transaction that signs.
func (s *Service) SignPasskey(ctx context.Context, credentialID, rpID string, clientDataHash []byte, by StashActor) (PasskeyAssertion, error) {
	if rpID == "" || len(clientDataHash) == 0 {
		return PasskeyAssertion{}, ErrInvalid
	}
	rows, err := s.passkeyRows(ctx)
	if err != nil {
		return PasskeyAssertion{}, err
	}
	var (
		match db.StashEntry
		pk    *passkeyData
	)
	for _, r := range rows {
		sec, err := s.openSecret(r.ID, r.Sealed)
		if err != nil || sec.Passkey == nil || sec.Passkey.RPID != rpID {
			continue
		}
		if credentialID != "" && sec.Passkey.CredentialID != credentialID {
			continue
		}
		if pk != nil {
			return PasskeyAssertion{}, ErrNotFound
		}
		match, pk = r, sec.Passkey
		if credentialID != "" {
			break
		}
	}
	if pk == nil {
		return PasskeyAssertion{}, ErrNotFound
	}
	priv, err := parseECDSA(pk.PrivateKey)
	if err != nil {
		return PasskeyAssertion{}, err
	}
	var out PasskeyAssertion
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		r, err := q.StashGet(ctx, match.ID)
		if err != nil {
			return err
		}
		sec, err := s.openSecret(r.ID, r.Sealed)
		if err != nil || sec.Passkey == nil {
			return ErrNotFound
		}
		sec.Passkey.SignCount++
		sec.Passkey.LastUsed = s.now().Unix()
		authData := assertionAuthData(rpID, sec.Passkey.SignCount)
		digest := sha256.Sum256(append(slices.Clone(authData), clientDataHash...))
		sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
		if err != nil {
			return err
		}
		sealed, err := s.sealSecret(r.ID, sec)
		if err != nil {
			return err
		}
		if err := q.StashUpdate(ctx, db.StashUpdateParams{
			Name: r.Name, Slug: r.Slug, Username: r.Username, Note: r.Note, Sealed: sealed, Ref: r.Ref,
			Meta: r.Meta, Sites: r.Sites, Apps: r.Apps, Devices: r.Devices,
			ByKind: by.Kind, ByName: by.Name, UpdatedAt: s.now().Unix(), ID: r.ID,
		}); err != nil {
			return err
		}
		if err := s.history(ctx, q, r.ID, by, "read", "Signed in with a passkey"); err != nil {
			return err
		}
		out = PasskeyAssertion{CredentialID: sec.Passkey.CredentialID, AuthenticatorData: authData, Signature: sig, UserHandle: sec.Passkey.UserHandle}
		return nil
	})
	if err != nil {
		return PasskeyAssertion{}, err
	}
	return out, nil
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

func registrationAuthData(pk *passkeyData, pub *ecdsa.PublicKey, credIDRaw []byte) ([]byte, error) {
	cose, err := coseKey(pub)
	if err != nil {
		return nil, err
	}
	var b []byte
	b = append(b, rpIDHash(pk.RPID)...)
	b = append(b, flagUP|flagUV|flagBE|flagBS|flagAT)
	b = binary.BigEndian.AppendUint32(b, pk.SignCount)
	b = append(b, make([]byte, 16)...) // AAGUID: all zero
	b = binary.BigEndian.AppendUint16(b, uint16(len(credIDRaw)))
	b = append(b, credIDRaw...)
	b = append(b, cose...)
	return b, nil
}

func assertionAuthData(rpID string, signCount uint32) []byte {
	var b []byte
	b = append(b, rpIDHash(rpID)...)
	b = append(b, flagUP|flagUV|flagBE|flagBS)
	b = binary.BigEndian.AppendUint32(b, signCount)
	return b
}
