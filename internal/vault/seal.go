package vault

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/crypto/chacha20poly1305"
)

var ErrKey = errors.New("stash: key unavailable")

const sealVersion = 1

type Keyring struct {
	path string
	mu   sync.Mutex
	key  []byte
}

func NewKeyring(path string) *Keyring { return &Keyring{path: path} }

func (k *Keyring) Forget() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	clear(k.key)
	k.key = nil
	if err := os.Remove(k.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ErrKey
	}
	return nil
}

func (k *Keyring) Load() ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.key != nil {
		return k.key, nil
	}
	b, err := os.ReadFile(k.path)
	if errors.Is(err, fs.ErrNotExist) {
		b = make([]byte, chacha20poly1305.KeySize)
		if _, err := rand.Read(b); err != nil {
			return nil, ErrKey
		}
		if err := os.MkdirAll(filepath.Dir(k.path), 0o700); err != nil {
			return nil, ErrKey
		}
		f, err := os.OpenFile(k.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, ErrKey
		}
		if _, err := f.Write(b); err != nil {
			_ = f.Close()
			return nil, ErrKey
		}
		if err := f.Close(); err != nil {
			return nil, ErrKey
		}
	} else if err != nil {
		return nil, ErrKey
	}
	if len(b) != chacha20poly1305.KeySize {
		return nil, ErrKey
	}
	k.key = b
	return b, nil
}

func aad(id string) []byte { return []byte("popcan-stash-v1\x00" + id) }

func seal(key []byte, id string, plain []byte) ([]byte, error) {
	a, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, ErrKey
	}
	out := make([]byte, 1+a.NonceSize(), 1+a.NonceSize()+len(plain)+a.Overhead())
	out[0] = sealVersion
	if _, err := rand.Read(out[1:]); err != nil {
		return nil, ErrKey
	}
	return a.Seal(out, out[1:], plain, aad(id)), nil
}

func open(key []byte, id string, sealed []byte) ([]byte, error) {
	a, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, ErrKey
	}
	if len(sealed) < 1+a.NonceSize()+a.Overhead() || sealed[0] != sealVersion {
		return nil, ErrKey
	}
	plain, err := a.Open(nil, sealed[1:1+a.NonceSize()], sealed[1+a.NonceSize():], aad(id))
	if err != nil {
		return nil, ErrKey
	}
	return plain, nil
}

// Opens says whether the key in a file opens an entry of a database, which holds for all of them. A database without
// entries needs no key.
func Opens(ctx context.Context, conn *sql.DB, keyFile string) error {
	key, err := os.ReadFile(keyFile)
	if err != nil || len(key) != chacha20poly1305.KeySize {
		return ErrKey
	}
	var id string
	var sealed []byte
	err = conn.QueryRowContext(ctx, "SELECT id, sealed FROM stash_entries ORDER BY id LIMIT 1").Scan(&id, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = open(key, id, sealed)
	return err
}
