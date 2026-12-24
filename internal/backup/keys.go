package backup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	dirKeys     = "backup-keys"
	fileCurrent = "current"
	extPublic   = ".pub"
	extPrivate  = ".key"
	maxKeys     = 50
	maxKeyFile  = 1024
)

var (
	ErrKeyFile   = errors.New("backup: the backup key on this server cannot be read")
	ErrKeyHidden = errors.New("backup: the backup key is not on this server")
	ErrKeyLimit  = errors.New("backup: too many backup keys on this server")
)

type BackupKey struct {
	ID       string `json:"id"`
	Created  int64  `json:"created"`
	Current  bool   `json:"current" doc:"New backups are encrypted to this key"`
	OnServer bool   `json:"onServer" doc:"The private half is here, so it can be shown and a restore needs no typing"`
}

type BackupKeyShown struct {
	KeyID       string `json:"keyId"`
	RecoveryKey string `json:"recoveryKey"`
}

type BackupKeyCheck struct {
	Valid   bool   `json:"valid" doc:"The text is a complete backup key"`
	KeyID   string `json:"keyId,omitempty"`
	Current bool   `json:"current"`
	Backups int    `json:"backups" doc:"Listed backups this key opens"`
}

type keyFile struct {
	PublicKey []byte `json:"publicKey"`
	Created   int64  `json:"created"`
}

type keyring struct {
	mu   sync.Mutex
	dir  string
	rand io.Reader
	now  func() time.Time
}

func validKeyID(id string) bool {
	return len(id) == 2*keyIDLen && strings.Trim(id, "0123456789abcdef") == ""
}

func readSmall(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxKeyFile+1))
	if err == nil && len(b) > maxKeyFile {
		err = ErrKeyFile
	}
	return b, err
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func writeKeyFile(dir, name string, b []byte) error {
	f, err := os.CreateTemp(dir, ".new-")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	return syncDir(dir)
}

func (k *keyring) put(dir string) (BackupKeyShown, error) {
	recovery, pub, err := GenerateKey(k.rand)
	if err != nil {
		return BackupKeyShown{}, err
	}
	id := pub.ID()
	b, _ := json.Marshal(keyFile{PublicKey: pub[:], Created: k.now().UnixMilli()})
	for _, f := range []struct {
		name string
		b    []byte
	}{{id + extPrivate, []byte(recovery + "\n")}, {id + extPublic, b}, {fileCurrent, []byte(id + "\n")}} {
		if err := writeKeyFile(dir, f.name, f.b); err != nil {
			return BackupKeyShown{}, err
		}
	}
	return BackupKeyShown{KeyID: id, RecoveryKey: recovery}, nil
}

// first makes the key of a new server. The folder appears whole or not at all, so one without a readable current key was
// damaged later, and no other key silently takes the place of the one the owner may have saved.
func (k *keyring) first() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := os.Lstat(k.dir); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	part := k.dir + ".part"
	if err := errors.Join(os.RemoveAll(part), os.MkdirAll(part, 0o700)); err != nil {
		return err
	}
	if _, err := k.put(part); err != nil {
		return err
	}
	if err := os.Rename(part, k.dir); err != nil {
		return err
	}
	return syncDir(filepath.Dir(k.dir))
}

func (k *keyring) add() (BackupKeyShown, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := os.MkdirAll(k.dir, 0o700); err != nil {
		return BackupKeyShown{}, err
	}
	held, err := k.held()
	if err != nil {
		return BackupKeyShown{}, err
	}
	if len(held) >= maxKeys {
		return BackupKeyShown{}, ErrKeyLimit
	}
	old, _ := k.currentID()
	shown, err := k.put(k.dir)
	if err == nil && old != "" && !slices.Contains(held, old) {
		_ = os.Remove(filepath.Join(k.dir, old+extPublic))
	}
	return shown, err
}

// held are the ids of the keys whose private half is here.
func (k *keyring) held() ([]string, error) {
	files, err := os.ReadDir(k.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, f := range files {
		if id, ok := strings.CutSuffix(f.Name(), extPrivate); ok && validKeyID(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (k *keyring) currentID() (string, error) {
	b, err := readSmall(filepath.Join(k.dir, fileCurrent))
	id := strings.TrimSpace(string(b))
	if err != nil || !validKeyID(id) {
		return "", ErrKeyFile
	}
	return id, nil
}

func (k *keyring) public(id string) (PublicKey, int64, error) {
	b, err := readSmall(filepath.Join(k.dir, id+extPublic))
	if err != nil {
		return PublicKey{}, 0, ErrKeyFile
	}
	var f keyFile
	if json.Unmarshal(b, &f) != nil || len(f.PublicKey) != 32 || PublicKey(f.PublicKey).ID() != id {
		return PublicKey{}, 0, ErrKeyFile
	}
	return PublicKey(f.PublicKey), f.Created, nil
}

func (k *keyring) private(id string) (recovery string, priv []byte, err error) {
	if !validKeyID(id) {
		return "", nil, ErrKeyHidden
	}
	b, err := readSmall(filepath.Join(k.dir, id+extPrivate))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, ErrKeyHidden
	}
	if err != nil {
		return "", nil, ErrKeyFile
	}
	recovery = strings.TrimSpace(string(b))
	priv, pub, err := ParseRecoveryKey(recovery)
	if err != nil || pub.ID() != id {
		return "", nil, ErrKeyFile
	}
	return recovery, priv, nil
}

// sealing is the key new backups are encrypted to. A private half that is here but damaged is an error too: the owner
// would believe it can still be shown.
func (k *keyring) sealing() (PublicKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	id, err := k.currentID()
	if err != nil {
		return PublicKey{}, err
	}
	pub, _, err := k.public(id)
	if err != nil {
		return PublicKey{}, err
	}
	if _, _, err := k.private(id); err != nil && !errors.Is(err, ErrKeyHidden) {
		return PublicKey{}, err
	}
	return pub, nil
}

func (k *keyring) list() ([]BackupKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	held, err := k.held()
	if err != nil {
		return []BackupKey{}, ErrKeyFile
	}
	current, broken := k.currentID()
	ids := held
	if broken == nil && !slices.Contains(held, current) {
		ids = append(slices.Clone(held), current)
	}
	out := []BackupKey{}
	for _, id := range ids {
		here := slices.Contains(held, id)
		_, created, err := k.public(id)
		usable := err == nil
		if here {
			_, _, kerr := k.private(id)
			usable, err = kerr == nil, errors.Join(err, kerr)
		}
		if err != nil && id == current {
			broken = ErrKeyFile
		}
		if usable {
			out = append(out, BackupKey{ID: id, Created: created / 1000, Current: id == current, OnServer: here})
		}
	}
	slices.SortFunc(out, func(a, b BackupKey) int {
		switch {
		case a.Current != b.Current:
			if a.Current {
				return -1
			}
			return 1
		case a.Created != b.Created:
			return int(b.Created - a.Created)
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, broken
}

func (k *keyring) hide(id, pasted string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, _, err := k.private(id); errors.Is(err, ErrKeyHidden) {
		return err
	}
	if _, pub, err := ParseRecoveryKey(pasted); err != nil || pub.ID() != id {
		return ErrKey
	}
	current, err := k.currentID()
	if err != nil {
		return err
	}
	if id == current {
		if _, _, err := k.public(id); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(k.dir, id+extPrivate)); err != nil {
		return err
	}
	if id != current {
		_ = os.Remove(filepath.Join(k.dir, id+extPublic))
	}
	return syncDir(k.dir)
}

// EnsureKey makes the first key of a server. One that already has backups had a key before, and it is not replaced
// without the owner.
func (s *Service) EnsureKey(ctx context.Context) error {
	n, err := s.q.BackupsSealed(ctx)
	if err != nil || n > 0 {
		return err
	}
	return s.keys.first()
}

func (s *Service) CreateKey() (BackupKeyShown, error) { return s.keys.add() }

func (s *Service) ShowKey(id string) (BackupKeyShown, error) {
	s.keys.mu.Lock()
	defer s.keys.mu.Unlock()
	recovery, _, err := s.keys.private(id)
	if err != nil {
		return BackupKeyShown{}, err
	}
	return BackupKeyShown{KeyID: id, RecoveryKey: recovery}, nil
}

func (s *Service) HideKey(id, pasted string) error { return s.keys.hide(id, pasted) }

func (s *Service) CheckKey(ctx context.Context, pasted string) (BackupKeyCheck, error) {
	_, pub, err := ParseRecoveryKey(pasted)
	if err != nil {
		return BackupKeyCheck{}, nil //nolint:nilerr // a key that is not complete is an answer
	}
	n, err := s.q.BackupsWithKey(ctx, pub.ID())
	if err != nil {
		return BackupKeyCheck{}, err
	}
	s.keys.mu.Lock()
	current, _ := s.keys.currentID()
	s.keys.mu.Unlock()
	return BackupKeyCheck{Valid: true, KeyID: pub.ID(), Current: pub.ID() == current, Backups: int(n)}, nil
}

// opening is the private key for an archive: the one the owner typed, else the one on this server.
func (s *Service) opening(id, typed string) ([]byte, error) {
	if strings.TrimSpace(typed) == "" {
		_, priv, err := s.keys.private(id)
		if err != nil {
			return nil, ErrKey
		}
		return priv, nil
	}
	priv, pub, err := ParseRecoveryKey(typed)
	if err != nil || pub.ID() != id {
		return nil, ErrKey
	}
	return priv, nil
}
