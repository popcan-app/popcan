package deviceapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
)

const (
	EventPasskeyCreate = "passkey.create"
	EventPasskeyGet    = "passkey.get"
	EventPasskeyCancel = "passkey.cancel"
)

const (
	maxPasskeyEvent   = 16 << 10
	maxPasskeyString  = 2048
	maxPasskeyID      = 1024
	maxCredentialList = 64
	maxCredParams     = 16
	maxPasskeys       = 500
)

// Passkey is the metadata the device offers for a credential; it carries no private key.
type Passkey struct {
	ID              string `json:"id"`
	RPID            string `json:"rpId"`
	UserName        string `json:"userName"`
	UserDisplayName string `json:"userDisplayName,omitempty"`
	UserHandle      string `json:"userHandle"`
	LastUsed        int64  `json:"lastUsed,omitempty"`
	// Users are the only Android users it is offered in; every one without them.
	Users []int `json:"users,omitempty"`
}

type Passkeys struct {
	Passkeys []Passkey `json:"passkeys"`
}

type RelyingParty struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

type PasskeyUser struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
}

type CredentialParam struct {
	Type string `json:"type"`
	Alg  int    `json:"alg"`
}

type CredentialDescriptor struct {
	Type       string   `json:"type"`
	ID         string   `json:"id"`
	Transports []string `json:"transports,omitempty"`
}

type AuthenticatorSelection struct {
	AuthenticatorAttachment string `json:"authenticatorAttachment,omitempty"`
	ResidentKey             string `json:"residentKey,omitempty"`
	RequireResidentKey      bool   `json:"requireResidentKey,omitempty"`
	UserVerification        string `json:"userVerification,omitempty"`
}

// PasskeyCreate is the passkey.create event: a WebAuthn registration the device asks the server to answer.
type PasskeyCreate struct {
	RequestID              string                 `json:"requestId"`
	RP                     RelyingParty           `json:"rp"`
	User                   PasskeyUser            `json:"user"`
	Origin                 string                 `json:"origin"`
	Package                string                 `json:"package"`
	ClientDataHash         string                 `json:"clientDataHash"`
	PubKeyCredParams       []CredentialParam      `json:"pubKeyCredParams"`
	ExcludeCredentials     []CredentialDescriptor `json:"excludeCredentials"`
	AuthenticatorSelection AuthenticatorSelection `json:"authenticatorSelection"`
	Attestation            string                 `json:"attestation"`
	// AndroidUser is the profile of the app that asks, 0 for the main user.
	AndroidUser int `json:"androidUser"`
}

// PasskeyGet is the passkey.get event: a WebAuthn assertion the device asks the server to answer.
type PasskeyGet struct {
	RequestID        string `json:"requestId"`
	CredentialID     string `json:"credentialId"`
	RPID             string `json:"rpId"`
	Origin           string `json:"origin"`
	Package          string `json:"package"`
	ClientDataHash   string `json:"clientDataHash"`
	UserVerification string `json:"userVerification"`
	AndroidUser      int    `json:"androidUser"`
}

type RequestRef struct {
	RequestID string `json:"requestId"`
}

// PasskeyResponse answers passkey.create or passkey.get, or refuses with Error.
type PasskeyResponse struct {
	RequestID          string `json:"requestId"`
	Error              string `json:"error,omitempty"`
	AuthenticatorData  string `json:"authenticatorData,omitempty"`
	Signature          string `json:"signature,omitempty"`
	UserHandle         string `json:"userHandle,omitempty"`
	CredentialID       string `json:"credentialId,omitempty"`
	AttestationObject  string `json:"attestationObject,omitempty"`
	PublicKey          string `json:"publicKey,omitempty"`
	PublicKeyAlgorithm int    `json:"publicKeyAlgorithm,omitempty"`
}

func (c *Client) PasskeysSync(ctx context.Context, p Passkeys) (int, error) {
	if p.Passkeys == nil {
		p.Passkeys = []Passkey{}
	}
	var out struct {
		Count int `json:"count"`
	}
	err := c.Call(ctx, "passkeys.sync", p, &out)
	return out.Count, err
}

func (c *Client) PasskeyRespond(ctx context.Context, p PasskeyResponse) error {
	var out struct {
		Answered bool `json:"answered"`
	}
	return c.Call(ctx, "passkey.respond", p, &out)
}

// DecodePasskeyCreate reads a passkey.create event. It caps every string and list and never trusts the lengths it reads.
func DecodePasskeyCreate(data []byte) (PasskeyCreate, error) {
	var p PasskeyCreate
	if len(data) > maxPasskeyEvent || json.Unmarshal(data, &p) != nil || p.RequestID == "" || len(p.RequestID) > maxPasskeyID || !ValidProfileUser(p.AndroidUser) {
		return PasskeyCreate{}, ErrProtocol
	}
	p.RP.ID = truncate(p.RP.ID, 255)
	p.RP.Name = truncate(p.RP.Name, maxPasskeyString)
	p.User.ID = truncate(p.User.ID, maxPasskeyID)
	p.User.Name = truncate(p.User.Name, maxPasskeyString)
	p.User.DisplayName = truncate(p.User.DisplayName, maxPasskeyString)
	p.Origin = truncate(p.Origin, maxPasskeyString)
	p.Package = truncate(p.Package, 255)
	p.ClientDataHash = truncate(p.ClientDataHash, maxPasskeyID)
	p.Attestation = truncate(p.Attestation, 64)
	p.PubKeyCredParams = capSlice(p.PubKeyCredParams, maxCredParams)
	p.ExcludeCredentials = capSlice(p.ExcludeCredentials, maxCredentialList)
	for i := range p.ExcludeCredentials {
		p.ExcludeCredentials[i].ID = truncate(p.ExcludeCredentials[i].ID, maxPasskeyID)
		p.ExcludeCredentials[i].Type = truncate(p.ExcludeCredentials[i].Type, 64)
		p.ExcludeCredentials[i].Transports = capSlice(p.ExcludeCredentials[i].Transports, 8)
	}
	return p, nil
}

// DecodePasskeyGet reads a passkey.get event with the same caps.
func DecodePasskeyGet(data []byte) (PasskeyGet, error) {
	var p PasskeyGet
	if len(data) > maxPasskeyEvent || json.Unmarshal(data, &p) != nil || p.RequestID == "" || len(p.RequestID) > maxPasskeyID || !ValidProfileUser(p.AndroidUser) {
		return PasskeyGet{}, ErrProtocol
	}
	p.CredentialID = truncate(p.CredentialID, maxPasskeyID)
	p.RPID = truncate(p.RPID, 255)
	p.Origin = truncate(p.Origin, maxPasskeyString)
	p.Package = truncate(p.Package, 255)
	p.ClientDataHash = truncate(p.ClientDataHash, maxPasskeyID)
	p.UserVerification = truncate(p.UserVerification, 64)
	return p, nil
}

// decodeB64URL reads a base64url value the device sends, tolerating padding.
func decodeB64URL(s string) ([]byte, bool) {
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, true
		}
	}
	return nil, false
}

// Hash is the WebAuthn clientDataHash the device computed, decoded from base64url.
func (p PasskeyGet) Hash() ([]byte, bool) { return decodeB64URL(p.ClientDataHash) }

// Hash is the WebAuthn clientDataHash the device computed, decoded from base64url.
func (p PasskeyCreate) Hash() ([]byte, bool) { return decodeB64URL(p.ClientDataHash) }

// DecodeRequestRef reads the requestId of a passkey.cancel event.
func DecodeRequestRef(data []byte) (RequestRef, error) {
	var r RequestRef
	if len(data) > 4096 || json.Unmarshal(data, &r) != nil || r.RequestID == "" || len(r.RequestID) > maxPasskeyID {
		return RequestRef{}, ErrProtocol
	}
	return r, nil
}
