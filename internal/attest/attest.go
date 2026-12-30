package attest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MaxBundle is the longest attestation that is read.
const MaxBundle = 1 << 20

const (
	issuer      = "https://token.actions.githubusercontent.com"
	payloadType = "application/vnd.in-toto+json"
	statement   = "https://in-toto.io/Statement/v1"
	provenance  = "https://slsa.dev/provenance/v1"
	hosted      = "github-hosted"
)

// ErrRefused is an attestation that does not prove what was asked. The text of the error says why, without any content of it.
var ErrRefused = errors.New("attest: the signature does not fit")

func refuse(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }

// Workflow is who may have built an image. GitHub gives the numbers once, so a name that somebody else takes later does not fit.
type Workflow struct {
	Repo    string
	RepoID  string
	OwnerID string
	File    string
}

// Built is what an attestation proves: the branch or tag, the commit, and when the log took it.
type Built struct {
	Ref    string
	Commit string
	At     time.Time
}

type bundle struct {
	Material struct {
		Certificate struct {
			Raw []byte `json:"rawBytes"`
		} `json:"certificate"`
		Entries []logEntry `json:"tlogEntries"`
	} `json:"verificationMaterial"`
	Envelope struct {
		Payload    []byte `json:"payload"`
		Type       string `json:"payloadType"`
		Signatures []struct {
			Sig []byte `json:"sig"`
		} `json:"signatures"`
	} `json:"dsseEnvelope"`
}

// Check says what a Sigstore bundle proves about the image source@digest. It asks no network and no clock.
func Check(raw []byte, source, digest string, by Workflow) (Built, error) {
	return shipped().check(raw, source, digest, by)
}

func (r *trust) check(raw []byte, source, digest string, by Workflow) (Built, error) {
	var b bundle
	if len(raw) > MaxBundle || json.Unmarshal(raw, &b) != nil || len(b.Envelope.Signatures) != 1 || len(b.Material.Entries) != 1 {
		return Built{}, refuse("it cannot be read")
	}
	sig, entry := b.Envelope.Signatures[0].Sig, b.Material.Entries[0]
	cert, err := x509.ParseCertificate(b.Material.Certificate.Raw)
	if err != nil {
		return Built{}, refuse("its certificate cannot be read")
	}
	if err := entry.holds(cert, b.Envelope.Payload, sig); err != nil {
		return Built{}, err
	}
	at, err := r.logged(entry)
	if err != nil {
		return Built{}, err
	}
	if err := r.certified(cert, at); err != nil {
		return Built{}, err
	}
	key, ok := cert.PublicKey.(*ecdsa.PublicKey)
	sum := sha256.Sum256(encoded(b.Envelope.Type, b.Envelope.Payload))
	if !ok || !ecdsa.VerifyASN1(key, sum[:], sig) {
		return Built{}, refuse("it was signed with another key")
	}
	out, err := builtBy(cert, by)
	if err != nil {
		return Built{}, err
	}
	if b.Envelope.Type != payloadType || !names(b.Envelope.Payload, source, digest) {
		return Built{}, refuse("it is about something else")
	}
	out.At = at
	return out, nil
}

// encoded is what DSSE signs.
func encoded(kind string, payload []byte) []byte {
	return append([]byte("DSSEv1 "+strconv.Itoa(len(kind))+" "+kind+" "+strconv.Itoa(len(payload))+" "), payload...)
}

func names(payload []byte, source, digest string) bool {
	var s struct {
		Type    string `json:"_type"`
		Kind    string `json:"predicateType"`
		Subject []struct {
			Name   string            `json:"name"`
			Digest map[string]string `json:"digest"`
		} `json:"subject"`
	}
	sum, ok := strings.CutPrefix(digest, "sha256:")
	if !ok || len(sum) != 2*sha256.Size || json.Unmarshal(payload, &s) != nil || s.Type != statement || s.Kind != provenance || len(s.Subject) != 1 {
		return false
	}
	return s.Subject[0].Name == source && s.Subject[0].Digest["sha256"] == sum
}

// Numbers of Fulcio's fields: https://github.com/sigstore/fulcio/blob/main/docs/oid-info.md
const (
	fieldIssuer = 8
	fieldRunner = 11
	fieldCommit = 13
	fieldRef    = 14
	fieldRepoID = 15
	fieldOwner  = 17
)

func field(cert *x509.Certificate, n int) string {
	id := asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, n}
	i := slices.IndexFunc(cert.Extensions, func(e extension) bool { return e.Id.Equal(id) })
	if i < 0 {
		return ""
	}
	var s string
	if rest, err := asn1.UnmarshalWithParams(cert.Extensions[i].Value, &s, "utf8"); err != nil || len(rest) > 0 {
		return ""
	}
	return s
}

func builtBy(cert *x509.Certificate, by Workflow) (Built, error) {
	out := Built{Ref: field(cert, fieldRef), Commit: field(cert, fieldCommit)}
	if by.Repo == "" || by.RepoID == "" || by.OwnerID == "" || by.File == "" || out.Ref == "" || out.Commit == "" {
		return Built{}, refuse("it does not say who built it")
	}
	who := "https://github.com/" + by.Repo + "/.github/workflows/" + by.File + "@" + out.Ref
	if len(cert.URIs) != 1 || cert.URIs[0].String() != who || field(cert, fieldIssuer) != issuer || field(cert, fieldRunner) != hosted ||
		field(cert, fieldRepoID) != by.RepoID || field(cert, fieldOwner) != by.OwnerID {
		return Built{}, refuse("somebody else built it")
	}
	return out, nil
}

func samePEM(text []byte, cert *x509.Certificate) bool {
	block, rest := pem.Decode(text)
	return block != nil && len(bytes.TrimSpace(rest)) == 0 && bytes.Equal(block.Bytes, cert.Raw)
}

func unbase64(s string) []byte {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil
	}
	return b
}
