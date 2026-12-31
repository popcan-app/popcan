package oidc

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	keyBits  = 2048
	saltSize = 32
	// mailZone never receives mail.
	mailZone = "people.example.com"
)

var errKey = errors.New("oidc: the kept key cannot be read")

type keys struct {
	sign  *rsa.PrivateKey
	id    string
	salt  []byte
	owner string
}

// keys makes the key at the first use and never again, unless everything was erased: accounts in apps are bound to what is
// made with it.
func (p *Provider) keys(ctx context.Context) (*keys, error) {
	p.keyMu.Lock()
	defer p.keyMu.Unlock()
	row, err := p.o.Q.OIDCKeyGet(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		if err := p.makeKeys(ctx); err != nil {
			return nil, err
		}
		row, err = p.o.Q.OIDCKeyGet(ctx)
	}
	if err != nil {
		return nil, err
	}
	if p.kept != nil && row.MadeAt == p.row.MadeAt && row.Owner == p.row.Owner && bytes.Equal(row.Key, p.row.Key) && bytes.Equal(row.Salt, p.row.Salt) {
		return p.kept, nil
	}
	any8, err := x509.ParsePKCS8PrivateKey(row.Key)
	key, ok := any8.(*rsa.PrivateKey)
	if err != nil || !ok || len(row.Salt) != saltSize || row.Owner == "" {
		return nil, errKey
	}
	n, e := publicParts(&key.PublicKey)
	mark := sha256.Sum256([]byte(`{"e":"` + e + `","kty":"RSA","n":"` + n + `"}`))
	p.row, p.kept = row, &keys{sign: key, id: base64.RawURLEncoding.EncodeToString(mark[:]), salt: row.Salt, owner: row.Owner}
	return p.kept, nil
}

func (p *Provider) makeKeys(ctx context.Context) error {
	key, err := rsa.GenerateKey(rand.Reader, keyBits)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	_, err = p.o.Q.OIDCKeyPut(ctx, db.OIDCKeyPutParams{Key: der, Salt: salt, Owner: rand.Text(), MadeAt: p.o.Now().Unix()})
	return err
}

func publicParts(k *rsa.PublicKey) (n, e string) {
	return base64.RawURLEncoding.EncodeToString(k.N.Bytes()), base64.RawURLEncoding.EncodeToString(big.NewInt(int64(k.E)).Bytes())
}

func (k *keys) made(label string, of ...string) string {
	h := hmac.New(sha256.New, k.salt)
	h.Write([]byte(label + "\x00" + strings.Join(of, "\x00")))
	return hex.EncodeToString(h.Sum(nil))
}

func (k *keys) secret(app string) string { return k.made("secret", app) }

// atOnce is keys for those who have no context to give.
func (p *Provider) atOnce() *keys {
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	k, err := p.keys(ctx)
	if err != nil {
		p.o.Log.Error("the key of the sign-in of server apps is missing", "error", err)
		return nil
	}
	return k
}

// Client is empty while the key cannot be read. No question is answered then either.
func (p *Provider) Client(app string) (id, secret string) {
	k := p.atOnce()
	if k == nil {
		return "", ""
	}
	return app, k.secret(app)
}

// Derived is empty while the key cannot be read.
func (p *Provider) Derived(app string, w Who) (sub, uid, mail string) {
	k := p.atOnce()
	if k == nil {
		return "", "", ""
	}
	person := w.Person
	if person == "" {
		person = k.owner
	}
	return k.made("sub", app, person)[:32], "p-" + k.made("uid", app, person)[:16], k.made("mail", app, person)[:16] + "@" + mailZone
}
