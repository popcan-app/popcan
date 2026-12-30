package attest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	_ "embed"
	"encoding/asn1"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"golang.org/x/crypto/cryptobyte"
	tags "golang.org/x/crypto/cryptobyte/asn1"
)

type extension = pkix.Extension

//go:embed root.json
var root []byte

type span struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func (s span) holds(t time.Time) bool {
	return !t.Before(s.Start) && (s.End.IsZero() || !t.After(s.End))
}

type logKey struct {
	id   []byte
	key  *ecdsa.PublicKey
	when span
}

type authority struct {
	roots, between *x509.CertPool
	when           span
}

// trust is the root of trust: Sigstore's authorities for certificates and its public logs.
type trust struct {
	authorities []authority
	logs        []logKey
	certLogs    []logKey
}

var shipped = sync.OnceValue(func() *trust {
	t, err := parseTrust(root)
	if err != nil {
		return &trust{}
	}
	return t
})

var errTrust = errors.New("attest: the root of trust cannot be read")

type listedLog struct {
	Key struct {
		Raw []byte `json:"rawBytes"`
		For span   `json:"validFor"`
	} `json:"publicKey"`
	Log struct {
		ID []byte `json:"keyId"`
	} `json:"logId"`
}

func parseTrust(raw []byte) (*trust, error) {
	var in struct {
		Logs        []listedLog `json:"tlogs"`
		CertLogs    []listedLog `json:"ctlogs"`
		Authorities []struct {
			Chain struct {
				Certificates []struct {
					Raw []byte `json:"rawBytes"`
				} `json:"certificates"`
			} `json:"certChain"`
			For span `json:"validFor"`
		} `json:"certificateAuthorities"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return nil, errTrust
	}
	out := &trust{}
	for _, a := range in.Authorities {
		one := authority{roots: x509.NewCertPool(), between: x509.NewCertPool(), when: a.For}
		for i, c := range a.Chain.Certificates {
			cert, err := x509.ParseCertificate(c.Raw)
			if err != nil {
				return nil, errTrust
			}
			if i == len(a.Chain.Certificates)-1 {
				one.roots.AddCert(cert)
			} else {
				one.between.AddCert(cert)
			}
		}
		out.authorities = append(out.authorities, one)
	}
	var err error
	if out.logs, err = keys(in.Logs); err != nil {
		return nil, err
	}
	if out.certLogs, err = keys(in.CertLogs); err != nil {
		return nil, err
	}
	if len(out.authorities) == 0 || len(out.logs) == 0 || len(out.certLogs) == 0 {
		return nil, errTrust
	}
	return out, nil
}

func keys(in []listedLog) ([]logKey, error) {
	var out []logKey
	for _, l := range in {
		k, err := x509.ParsePKIXPublicKey(l.Key.Raw)
		key, ok := k.(*ecdsa.PublicKey)
		id := sha256.Sum256(l.Key.Raw)
		if err != nil || !ok || !bytes.Equal(id[:], l.Log.ID) {
			return nil, errTrust
		}
		out = append(out, logKey{id: l.Log.ID, key: key, when: l.Key.For})
	}
	return out, nil
}

func find(logs []logKey, id []byte, at time.Time) *ecdsa.PublicKey {
	for _, l := range logs {
		if bytes.Equal(l.id, id) && l.when.holds(at) {
			return l.key
		}
	}
	return nil
}

// certified says that an authority issued the certificate, that it was valid at that time and that a log of certificates has it.
func (r *trust) certified(cert *x509.Certificate, at time.Time) error {
	for _, a := range r.authorities {
		if !a.when.holds(at) {
			continue
		}
		chains, err := cert.Verify(x509.VerifyOptions{Roots: a.roots, Intermediates: a.between, CurrentTime: at, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning}})
		if err != nil {
			continue
		}
		for _, chain := range chains {
			if len(chain) > 1 && r.published(cert, chain[1]) {
				return nil
			}
		}
		return refuse("no log has its certificate")
	}
	return refuse("its certificate is of an authority this version does not know")
}

var receipts = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 11129, 2, 4, 2}

// published checks the receipt of a log of certificates inside of the certificate (RFC 6962, 3.2).
func (r *trust) published(cert, by *x509.Certificate) bool {
	var list []byte
	for _, e := range cert.Extensions {
		if e.Id.Equal(receipts) {
			if rest, err := asn1.Unmarshal(e.Value, &list); err != nil || len(rest) > 0 {
				return false
			}
		}
	}
	bare, ok := withoutReceipts(cert.RawTBSCertificate)
	if !ok {
		return false
	}
	issuer := sha256.Sum256(by.RawSubjectPublicKeyInfo)
	var all cryptobyte.String
	in := cryptobyte.String(list)
	if !in.ReadUint16LengthPrefixed(&all) || !in.Empty() {
		return false
	}
	for !all.Empty() {
		var one cryptobyte.String
		if !all.ReadUint16LengthPrefixed(&one) {
			return false
		}
		if r.receipt(one, issuer[:], bare) {
			return true
		}
	}
	return false
}

func (r *trust) receipt(s cryptobyte.String, issuer, bare []byte) bool {
	const version1, certificateTimestamp, precertificate, hashSHA256, signedECDSA = 0, 0, 1, 4, 3
	var version, hash, signed uint8
	var id []byte
	var ms uint64
	var more, sig cryptobyte.String
	if !s.ReadUint8(&version) || !s.ReadBytes(&id, sha256.Size) || !s.ReadUint64(&ms) || !s.ReadUint16LengthPrefixed(&more) ||
		!s.ReadUint8(&hash) || !s.ReadUint8(&signed) || !s.ReadUint16LengthPrefixed(&sig) || !s.Empty() ||
		version != version1 || hash != hashSHA256 || signed != signedECDSA {
		return false
	}
	key := find(r.certLogs, id, time.UnixMilli(int64(ms))) //nolint:gosec // a time before 1970 has no log
	if key == nil {
		return false
	}
	b := cryptobyte.NewBuilder(nil)
	b.AddUint8(version1)
	b.AddUint8(certificateTimestamp)
	b.AddUint64(ms)
	b.AddUint16(precertificate)
	b.AddBytes(issuer)
	b.AddUint24LengthPrefixed(func(b *cryptobyte.Builder) { b.AddBytes(bare) })
	b.AddUint16LengthPrefixed(func(b *cryptobyte.Builder) { b.AddBytes(more) })
	text, err := b.Bytes()
	sum := sha256.Sum256(text)
	return err == nil && ecdsa.VerifyASN1(key, sum[:], sig)
}

// withoutReceipts is the certificate as the log saw it, before the receipts were put in.
func withoutReceipts(tbs []byte) ([]byte, bool) {
	in, body := cryptobyte.String(tbs), cryptobyte.String(nil)
	if !in.ReadASN1(&body, tags.SEQUENCE) || !in.Empty() {
		return nil, false
	}
	extensions := tags.Tag(3).Constructed().ContextSpecific()
	good := true
	b := cryptobyte.NewBuilder(nil)
	b.AddASN1(tags.SEQUENCE, func(b *cryptobyte.Builder) {
		for good && !body.Empty() {
			var part cryptobyte.String
			var tag tags.Tag
			if good = body.ReadAnyASN1Element(&part, &tag); !good {
				return
			}
			if tag != extensions {
				b.AddBytes(part)
				continue
			}
			var outer, list cryptobyte.String
			if good = part.ReadASN1(&outer, tag) && outer.ReadASN1(&list, tags.SEQUENCE) && outer.Empty(); !good {
				return
			}
			b.AddASN1(tag, func(b *cryptobyte.Builder) {
				b.AddASN1(tags.SEQUENCE, func(b *cryptobyte.Builder) {
					for good && !list.Empty() {
						var one, inside cryptobyte.String
						var id asn1.ObjectIdentifier
						if good = list.ReadASN1Element(&one, tags.SEQUENCE); !good {
							return
						}
						look := one
						if good = look.ReadASN1(&inside, tags.SEQUENCE) && inside.ReadASN1ObjectIdentifier(&id); good && !id.Equal(receipts) {
							b.AddBytes(one)
						}
					}
				})
			})
		}
	})
	out, err := b.Bytes()
	return out, good && err == nil
}
