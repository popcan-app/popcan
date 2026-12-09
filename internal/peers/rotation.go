package peers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/popcan-app/contracts/id"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	rotationVersion = 1
	rotationContext = "popcan/rotate-key/1\n"
	rotationLife    = time.Hour
	rotationSkew    = 10 * time.Minute
	MaxRotation     = 1024
)

var (
	ErrRotation = errors.New("peers: the key rotation is not valid")
	ErrNoChange = errors.New("peers: no key rotation is waiting")
)

type rotation struct {
	V      int    `json:"v"`
	Old    string `json:"old"`
	New    string `json:"new"`
	At     int64  `json:"at"`
	SigOld []byte `json:"sigOld"`
	SigNew []byte `json:"sigNew"`
}

type nextKey struct {
	key       ed25519.PrivateKey
	statement []byte
	at        time.Time
}

func rotationMessage(old, next string, at int64) []byte {
	return []byte(rotationContext + old + "\n" + next + "\n" + strconv.FormatInt(at, 10))
}

func signRotation(old, next ed25519.PrivateKey, at time.Time) ([]byte, error) {
	o, err := id.EncodeID(old.Public().(ed25519.PublicKey))
	if err != nil {
		return nil, err
	}
	n, err := id.EncodeID(next.Public().(ed25519.PublicKey))
	if err != nil {
		return nil, err
	}
	msg := rotationMessage(o, n, at.Unix())
	return json.Marshal(rotation{V: rotationVersion, Old: o, New: n, At: at.Unix(), SigOld: ed25519.Sign(old, msg), SigNew: ed25519.Sign(next, msg)})
}

func OpenRotation(b []byte, now time.Time) (old, next ed25519.PublicKey, err error) {
	if len(b) == 0 || len(b) > MaxRotation {
		return nil, nil, ErrRotation
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var r rotation
	if dec.Decode(&r) != nil || dec.More() || r.V != rotationVersion {
		return nil, nil, ErrRotation
	}
	at := time.Unix(r.At, 0)
	if at.Before(now.Add(-rotationLife)) || at.After(now.Add(rotationSkew)) {
		return nil, nil, ErrRotation
	}
	o, err1 := id.DecodeID(r.Old)
	n, err2 := id.DecodeID(r.New)
	if err1 != nil || err2 != nil || len(o) != ed25519.PublicKeySize || len(n) != ed25519.PublicKeySize || bytes.Equal(o, n) || id.WeakKey(o) || id.WeakKey(n) {
		return nil, nil, ErrRotation
	}
	msg := rotationMessage(r.Old, r.New, r.At)
	if !ed25519.Verify(o, msg, r.SigOld) || !ed25519.Verify(n, msg, r.SigNew) {
		return nil, nil, ErrRotation
	}
	return o, n, nil
}

func (s *Service) Rotate(ctx context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opt.Now()
	if s.next != nil && now.Sub(s.next.at) < rotationLife/2 {
		return slices.Clone(s.next.statement), nil
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	key := ed25519.NewKeyFromSeed(seed)
	stmt, err := signRotation(s.private(), key, now)
	if err != nil {
		return nil, err
	}
	s.next = &nextKey{key: key, statement: stmt, at: now}
	return slices.Clone(stmt), nil
}

func (s *Service) PendingRotation() ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.next == nil {
		return nil, false
	}
	return slices.Clone(s.next.statement), true
}

func (s *Service) CancelRotation() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next = nil
}

func (s *Service) Repin(ctx context.Context, statement []byte, from ed25519.PublicKey) error {
	old, next, err := OpenRotation(statement, s.opt.Now())
	if err != nil {
		return err
	}
	if from != nil && !from.Equal(old) {
		return ErrRotation
	}
	if next.Equal(s.PublicKey()) {
		return ErrRotation
	}
	s.rosterMu.Lock()
	defer s.rosterMu.Unlock()
	if _, err := s.q.GetServer(ctx, next); err == nil {
		if _, err := s.q.GetServer(ctx, old); err != nil {
			return nil
		}
		return ErrRotation
	}
	n, err := s.q.RepinServer(ctx, db.RepinServerParams{Next: next, Prev: old})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	server, _ := id.EncodeID(next)
	s.opt.Log.Info("server key rotated", "server", id.Short(server))
	return nil
}

func (s *Service) Changed() { s.notify() }

func (s *Service) CommitRotation(ctx context.Context, statement []byte) error {
	s.mu.Lock()
	next := s.next
	if next == nil || (statement != nil && !bytes.Equal(statement, next.statement)) {
		s.mu.Unlock()
		return ErrNoChange
	}
	s.next = nil
	s.mu.Unlock()
	cert, err := selfCert(next.key, s.opt.Now())
	if err != nil {
		return err
	}
	if err := s.q.SetEndpoint(ctx, db.SetEndpointParams{Seed: next.key.Seed(), CreatedAt: s.opt.Now().Unix()}); err != nil {
		return err
	}
	s.keyMu.Lock()
	s.key, s.cert = next.key, cert
	s.keyMu.Unlock()
	s.opt.Log.Info("this server's key rotated", "server", id.Short(s.ID()))
	s.mu.Lock()
	fs := slices.Clone(s.rekeyed)
	s.mu.Unlock()
	for _, f := range fs {
		f(slices.Clone(next.key))
	}
	s.notify()
	return nil
}

func (s *Service) OnRekey(f func(ed25519.PrivateKey)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rekeyed = append(s.rekeyed, f)
}

func (s *Service) Unpin(ctx context.Context, statement []byte) error {
	var r rotation
	if len(statement) > MaxRotation || json.Unmarshal(statement, &r) != nil {
		return ErrRotation
	}
	old, err1 := id.DecodeID(r.Old)
	next, err2 := id.DecodeID(r.New)
	if err1 != nil || err2 != nil {
		return ErrRotation
	}
	s.rosterMu.Lock()
	defer s.rosterMu.Unlock()
	_, err := s.q.RepinServer(ctx, db.RepinServerParams{Next: old, Prev: next})
	return err
}

func (s *Service) KeySince(ctx context.Context) time.Time {
	at, err := s.q.EndpointSince(ctx)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(at, 0).UTC()
}
