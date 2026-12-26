package backup

import (
	"crypto/sha256"
	"encoding/hex"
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

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	dirKeys = "backup-keys"
	fileKey = "key.json"
	// fileKept is the key from before a restore that waits for the restart.
	fileKept   = "key.before"
	keyPrefix  = "PCBK2"
	keyLetters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	keyLen     = 35
	keySum     = 6
	keyWhole   = 0x2bc830a3
	maxKeyFile = 16 << 10
)

var (
	ErrKeyFile = errors.New("backup: the key of the backups on this server cannot be read")
	ErrKey     = errors.New("backup: this key does not open the backups")
)

// newKey makes a key of 145 random bits and six letters of a checksum. The text as it is shown is the password of the areas.
func newKey(random io.Reader) (string, error) {
	key := make([]byte, keyLen)
	if _, err := io.ReadFull(random, key[:keyLen-keySum]); err != nil {
		return "", err
	}
	for i := range key {
		key[i] &= 31
	}
	sum := keyCheck(key) ^ keyWhole
	for i := range keySum {
		key[keyLen-1-i] = byte(sum>>(5*i)) & 31
	}
	for i, v := range key {
		key[i] = keyLetters[v]
	}
	return keyText(string(key)), nil
}

// keyCheck is the checksum of Bech32m (BIP 350), keyWhole for a whole key. Up to four wrong letters never pass, so
// neither do two swapped ones; of anything else one in 2^30 does.
func keyCheck(key []byte) uint32 {
	sum := uint32(1)
	for _, v := range key {
		top := sum >> 25
		sum = sum&0x1ffffff<<5 ^ uint32(v)
		for i, g := range [...]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3} {
			if top>>i&1 == 1 {
				sum ^= g
			}
		}
	}
	return sum
}

func keyText(letters string) string {
	parts := []string{keyPrefix}
	for c := range slices.Chunk([]byte(letters), 5) {
		parts = append(parts, string(c))
	}
	return strings.Join(parts, "-")
}

// parseKey brings a typed key into the form it was shown in, and refuses one that lacks a part or has a wrong letter.
func parseKey(typed string) (string, error) {
	s := strings.ToUpper(strings.Map(func(r rune) rune {
		if strings.ContainsRune(" -\t\r\n\u00a0\u2013", r) {
			return -1
		}
		return r
	}, typed))
	letters, ok := strings.CutPrefix(s, keyPrefix)
	if !ok || len(letters) != keyLen {
		return "", ErrKey
	}
	key := make([]byte, keyLen)
	for i := range key {
		d := strings.IndexByte(keyLetters, letters[i])
		if d < 0 {
			return "", ErrKey
		}
		key[i] = byte(d)
	}
	if keyCheck(key) != keyWhole {
		return "", ErrKey
	}
	return keyText(letters), nil
}

// keyID tells one key from another. The key cannot be found from it.
func keyID(text string) string {
	sum := sha256.Sum256([]byte("popcan backup key id " + text))
	return hex.EncodeToString(sum[:8])
}

// keyState is all there is to know about the keys, in one file, so that a change of the key is there whole or not at all.
type keyState struct {
	Key     string `json:"key"`
	Created int64  `json:"created"`
	Saved   bool   `json:"saved"`
	// Old are earlier keys, the last one first, which some area still opens with.
	Old     []string `json:"old,omitempty"`
	Started int64    `json:"started,omitempty"`
	// Over says that starting over is not done: until then there may be areas that have to be left.
	Over bool `json:"over,omitempty"`
	// Stolen says that the earlier backups go everywhere as soon as there is one new backup.
	Stolen bool `json:"stolen,omitempty"`
}

func (k keyState) id() string { return keyID(k.Key) }

func (k keyState) text(id string) (string, bool) {
	for _, t := range append([]string{k.Key}, k.Old...) {
		if keyID(t) == id {
			return t, true
		}
	}
	return "", false
}

func (k keyState) secret() engine.Secret { return engine.NewSecret(k.Key) }

type keyring struct {
	mu   sync.Mutex
	dir  string
	rand io.Reader
	now  func() time.Time
}

func (k *keyring) read() (keyState, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.load()
}

func (k *keyring) load() (keyState, error) {
	f, err := os.Open(filepath.Join(k.dir, fileKey))
	if err != nil {
		return keyState{}, errors.Join(ErrKeyFile, err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxKeyFile+1))
	var s keyState
	if err != nil || len(b) > maxKeyFile || json.Unmarshal(b, &s) != nil {
		return keyState{}, ErrKeyFile
	}
	for _, t := range append([]string{s.Key}, s.Old...) {
		if got, err := parseKey(t); err != nil || got != t {
			return keyState{}, ErrKeyFile
		}
	}
	return s, nil
}

// write lets the file appear whole, and on the disk before anything happens with the key.
func (k *keyring) write(s keyState) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(k.dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(k.dir, fileKey+"-tmp-")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(k.dir, fileKey))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	return errors.Join(syncPath(k.dir), syncPath(filepath.Dir(k.dir)))
}

// first makes the key of a new server. A file that is there, whatever is in it, is never replaced without the owner.
func (k *keyring) first() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if left, _ := filepath.Glob(filepath.Join(k.dir, fileKey+"-tmp-*")); len(left) > 0 {
		for _, f := range left {
			_ = os.Remove(f)
		}
	}
	if _, err := os.Lstat(filepath.Join(k.dir, fileKey)); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	text, err := newKey(k.rand)
	if err != nil {
		return err
	}
	return k.write(keyState{Key: text, Created: k.now().Unix()})
}

// change makes a new key the present one. The one before stays until no area opens with it.
func (k *keyring) change(over, stolen bool) (keyState, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	s, err := k.load()
	if err != nil && !over {
		return keyState{}, err
	}
	text, err := newKey(k.rand)
	if err != nil {
		return keyState{}, err
	}
	old := s.Old
	if s.Key != "" {
		old = append([]string{s.Key}, old...)
	}
	now := k.now().Unix()
	s = keyState{Key: text, Created: now, Old: old, Started: now, Over: over || s.Over, Stolen: stolen || s.Over && s.Stolen}
	return s, k.write(s)
}

// take makes a key the owner typed the present one. The one before stays while something here may open with it, and
// giveBack undoes it until the restart put the backup in place.
func (k *keyring) take(text string, needed bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.keep(); err != nil {
		return err
	}
	s, err := k.load()
	if err == nil && s.Key == text {
		s.Saved = true
		return k.write(s)
	}
	next := keyState{Key: text, Created: k.now().Unix(), Saved: true}
	if needed && err == nil {
		next.Started = next.Created
		next.Old = slices.DeleteFunc(append([]string{s.Key}, s.Old...), func(t string) bool { return t == text })
	}
	return k.write(next)
}

func (k *keyring) kept() string { return filepath.Join(k.dir, fileKept) }

func (k *keyring) keep() error {
	if _, err := os.Lstat(k.kept()); err == nil {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(k.dir, fileKey))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := errors.Join(os.WriteFile(k.kept()+".new", b, 0o600), syncPath(k.kept()+".new")); err != nil {
		return err
	}
	return errors.Join(os.Rename(k.kept()+".new", k.kept()), syncPath(k.dir))
}

// giveBack makes the key from before take the present one again, when what it was typed for did not come.
func (k *keyring) giveBack() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	err := os.Rename(k.kept(), filepath.Join(k.dir, fileKey))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return errors.Join(err, syncPath(k.dir))
}

func (k *keyring) update(f func(*keyState)) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	s, err := k.load()
	if err != nil {
		return err
	}
	f(&s)
	return k.write(s)
}
