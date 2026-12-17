package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrInvalid  = errors.New("assets: not a supported image")
	ErrTooLarge = errors.New("assets: image too large")
	ErrNotFound = errors.New("assets: not found")
	ErrTooMany  = errors.New("assets: too many images stored")
)

const (
	MaxBytes      = 8 << 20
	MaxSide       = 4096
	MaxPerOwner   = 500
	MaxTotal      = 5000
	MaxTotalBytes = 2 << 30
	KeepUnused    = 30 * 24 * time.Hour
	// ReclaimAfter: an owner at MaxPerOwner gets back its own images nothing references after this long.
	ReclaimAfter = 24 * time.Hour
	Prefix       = "asset:"
	strayAge     = time.Hour
	jpegQuality  = 90
)

var refPattern = regexp.MustCompile(`asset:[0-9a-f]{64}`)

const (
	UpgradePending = "pending"
	UpgradeDone    = "upgraded"
	UpgradeKept    = "kept"
)

type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type Asset struct {
	ID           string `json:"id"`
	Ref          string `json:"ref"`
	MIME         string `json:"mime"`
	Size         int64  `json:"size"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	CreatedAt    int64  `json:"createdAt"`
	Upgrade      string `json:"upgrade,omitempty" enum:",pending,upgraded,kept"`
	UpgradedFrom *Size  `json:"upgradedFrom,omitempty"`
	Owner        string `json:"-"`
	Matcher      int    `json:"-"`
}

type Source func(ctx context.Context) ([]string, error)

type Service struct {
	dir     string
	q       *db.Queries
	now     func() time.Time
	mu      sync.Mutex
	sources []Source
	upgrade []func(id string)
	glassMu sync.Mutex
	glasses map[string]keptGlass
}

func New(dir string, q *db.Queries, now func() time.Time) (*Service, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Service{dir: dir, q: q, now: now}, nil
}

func ValidID(id string) bool {
	if len(id) != sha256.Size*2 {
		return false
	}
	for i := range len(id) {
		c := id[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func ParseRef(ref string) (string, bool) {
	id, ok := strings.CutPrefix(ref, Prefix)
	return id, ok && ValidID(id)
}

func Ref(id string) string { return Prefix + id }

func Refs(text string) []string {
	var out []string
	for _, m := range refPattern.FindAllString(text, -1) {
		id := m[len(Prefix):]
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func Normalize(data []byte) ([]byte, string, image.Config, error) {
	if len(data) == 0 {
		return nil, "", image.Config{}, ErrInvalid
	}
	if len(data) > MaxBytes {
		return nil, "", image.Config{}, ErrTooLarge
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !slices.Contains([]string{"png", "jpeg", "gif", "webp"}, format) {
		return nil, "", image.Config{}, ErrInvalid
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxSide || cfg.Height > MaxSide {
		return nil, "", image.Config{}, ErrTooLarge
	}
	img, _, err := images.Decode(data)
	if err != nil {
		return nil, "", image.Config{}, ErrInvalid
	}
	out, mime := "png", "image/png"
	if format == "jpeg" {
		out, mime = "jpeg", "image/jpeg"
		img = orient(img, jpegOrientation(data))
	}
	enc, err := images.Encode(img, out, jpegQuality)
	if err != nil {
		return nil, "", image.Config{}, ErrInvalid
	}
	if len(enc) > MaxBytes {
		return nil, "", image.Config{}, ErrTooLarge
	}
	b := img.Bounds()
	return enc, mime, image.Config{Width: b.Dx(), Height: b.Dy()}, nil
}

func (s *Service) Save(ctx context.Context, owner string, data []byte) (Asset, error) {
	enc, mime, cfg, err := Normalize(data)
	if err != nil {
		return Asset{}, err
	}
	sum := sha256.Sum256(enc)
	id := hex.EncodeToString(sum[:])
	now := s.now().Unix()
	s.mu.Lock()
	defer s.mu.Unlock()
	if row, err := s.q.GetAsset(ctx, id); err == nil {
		if _, statErr := os.Stat(s.path(id)); statErr == nil {
			if err := s.q.TouchAsset(ctx, db.TouchAssetParams{LastUsed: now, ID: id}); err != nil {
				return Asset{}, err
			}
			return view(row), nil
		}
		if err := s.q.DeleteAsset(ctx, id); err != nil {
			return Asset{}, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Asset{}, err
	}
	if err := s.room(ctx, owner, int64(len(enc))); err != nil {
		return Asset{}, err
	}
	if err := s.write(id, enc); err != nil {
		return Asset{}, err
	}
	row := db.Asset{ID: id, Mime: mime, Size: int64(len(enc)), Width: int64(cfg.Width), Height: int64(cfg.Height), Owner: owner, CreatedAt: now, LastUsed: now}
	if err := s.q.InsertAsset(ctx, db.InsertAssetParams{ID: id, Mime: mime, Size: row.Size, Width: row.Width, Height: row.Height, Owner: owner, CreatedAt: now, LastUsed: now}); err != nil {
		_ = os.Remove(s.path(id))
		return Asset{}, err
	}
	return view(row), nil
}

func (s *Service) room(ctx context.Context, owner string, size int64) error {
	total, err := s.q.CountAssets(ctx)
	if err != nil {
		return err
	}
	mine, err := s.q.CountAssetsByOwner(ctx, owner)
	if err != nil {
		return err
	}
	used, err := s.q.SumAssetSize(ctx)
	if err != nil {
		return err
	}
	if mine >= MaxPerOwner {
		freed, err := s.reclaim(ctx, owner, mine-MaxPerOwner+1)
		if err != nil {
			return err
		}
		mine -= freed
		total -= freed
	}
	if total >= MaxTotal || mine >= MaxPerOwner || used+size > MaxTotalBytes {
		return ErrTooMany
	}
	return nil
}

func (s *Service) reclaim(ctx context.Context, owner string, want int64) (int64, error) {
	ids, err := s.q.ListOwnerAssetsUnusedSince(ctx, db.ListOwnerAssetsUnusedSinceParams{Owner: owner, LastUsed: s.now().Add(-ReclaimAfter).Unix()})
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	used := map[string]bool{}
	for _, src := range s.sources {
		refs, err := src(ctx)
		if err != nil {
			return 0, err
		}
		for _, id := range refs {
			used[id] = true
		}
	}
	var freed int64
	for _, id := range ids {
		if freed >= want {
			break
		}
		if used[id] {
			continue
		}
		if err := s.q.DeleteAsset(ctx, id); err != nil {
			return freed, err
		}
		if err := os.Remove(s.path(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return freed, err
		}
		freed++
	}
	return freed, nil
}

func (s *Service) write(id string, data []byte) error {
	f, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	if err := os.Rename(f.Name(), s.path(id)); err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	return nil
}

func (s *Service) path(id string) string { return filepath.Join(s.dir, id) }

func view(r db.Asset) Asset {
	a := Asset{ID: r.ID, Ref: Ref(r.ID), MIME: r.Mime, Size: r.Size, Width: int(r.Width), Height: int(r.Height), CreatedAt: r.CreatedAt, Upgrade: r.Upgrade, Owner: r.Owner, Matcher: int(r.UpgradeMatcher)}
	if r.Upgrade == UpgradeDone {
		a.UpgradedFrom = &Size{Width: int(r.UpgradedFromWidth), Height: int(r.UpgradedFromHeight)}
	}
	return a
}

func (s *Service) MarkPending(ctx context.Context, id string, matcher int) (Asset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.q.MarkAssetPending(ctx, db.MarkAssetPendingParams{Matcher: int64(matcher), ID: id}); err != nil {
		return Asset{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) Settle(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.q.SetAssetUpgrade(ctx, db.SetAssetUpgradeParams{State: UpgradeKept, ID: id, FromState: UpgradePending})
}

func (s *Service) SettleAll(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.q.SettlePendingAssets(ctx)
}

func (s *Service) OnUpgrade(f func(id string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.upgrade = append(s.upgrade, f)
}

func (s *Service) Upgrade(ctx context.Context, id string, data []byte) (Asset, error) {
	a, hooks, err := s.upgradeLocked(ctx, id, data)
	if err != nil {
		return Asset{}, err
	}
	for _, f := range hooks {
		f(id)
	}
	return a, nil
}

func (s *Service) upgradeLocked(ctx context.Context, id string, data []byte) (Asset, []func(string), error) {
	enc, mime, cfg, err := Normalize(data)
	if err != nil {
		return Asset{}, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, err := s.q.GetAsset(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, nil, ErrNotFound
	}
	if err != nil {
		return Asset{}, nil, err
	}
	if row.Upgrade != UpgradePending {
		return Asset{}, nil, ErrNotFound
	}
	used, err := s.q.SumAssetSize(ctx)
	if err != nil {
		return Asset{}, nil, err
	}
	if used-row.Size+int64(len(enc)) > MaxTotalBytes {
		return Asset{}, nil, ErrTooMany
	}
	if err := s.write(id, enc); err != nil {
		return Asset{}, nil, err
	}
	if err := s.q.UpgradeAsset(ctx, db.UpgradeAssetParams{
		Mime: mime, Size: int64(len(enc)), Width: int64(cfg.Width), Height: int64(cfg.Height),
		UpgradedFromWidth: row.Width, UpgradedFromHeight: row.Height, ID: id,
	}); err != nil {
		return Asset{}, nil, err
	}
	row.UpgradedFromWidth, row.UpgradedFromHeight, row.Upgrade = row.Width, row.Height, UpgradeDone
	row.Mime, row.Size, row.Width, row.Height = mime, int64(len(enc)), int64(cfg.Width), int64(cfg.Height)
	return view(row), slices.Clone(s.upgrade), nil
}

func (s *Service) Get(ctx context.Context, id string) (Asset, error) {
	if !ValidID(id) {
		return Asset{}, ErrNotFound
	}
	row, err := s.q.GetAsset(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	if err != nil {
		return Asset{}, err
	}
	return view(row), nil
}

func (s *Service) Open(ctx context.Context, id string) (Asset, *os.File, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return Asset{}, nil, err
	}
	f, err := os.Open(s.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return Asset{}, nil, ErrNotFound
	}
	if err != nil {
		return Asset{}, nil, err
	}
	return a, f, nil
}

func (s *Service) Read(ctx context.Context, id string) (Asset, []byte, error) {
	a, f, err := s.Open(ctx, id)
	if err != nil {
		return Asset{}, nil, err
	}
	defer f.Close()
	b, err := readCapped(f)
	if err != nil {
		return Asset{}, nil, err
	}
	return a, b, nil
}

func readCapped(f *os.File) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxBytes {
		return nil, ErrTooLarge
	}
	return b, nil
}

func (s *Service) Used(src Source) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sources = append(s.sources, src)
}

type SweepResult struct {
	Kept    int `json:"kept"`
	Removed int `json:"removed"`
}

func (s *Service) Sweep(ctx context.Context) (SweepResult, error) {
	s.mu.Lock()
	sources := slices.Clone(s.sources)
	s.mu.Unlock()
	used := map[string]bool{}
	for _, src := range sources {
		ids, err := src(ctx)
		if err != nil {
			return SweepResult{}, err
		}
		for _, id := range ids {
			used[id] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	all, err := s.q.ListAssetIDs(ctx)
	if err != nil {
		return SweepResult{}, err
	}
	var res SweepResult
	for _, id := range all {
		_, statErr := os.Stat(s.path(id))
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			if err := s.q.DeleteAsset(ctx, id); err != nil {
				return res, err
			}
			res.Removed++
		case used[id]:
			if err := s.q.TouchAsset(ctx, db.TouchAssetParams{LastUsed: now.Unix(), ID: id}); err != nil {
				return res, err
			}
			res.Kept++
		}
	}
	stale, err := s.q.ListAssetsUnusedSince(ctx, now.Add(-KeepUnused).Unix())
	if err != nil {
		return res, err
	}
	for _, id := range stale {
		if used[id] {
			continue
		}
		if err := s.q.DeleteAsset(ctx, id); err != nil {
			return res, err
		}
		if err := os.Remove(s.path(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return res, err
		}
		res.Removed++
	}
	return res, s.dropStrays(now, all)
}

func (s *Service) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if e.Type().IsRegular() && (ValidID(e.Name()) || strings.HasPrefix(e.Name(), ".tmp-")) {
			if err := os.Remove(filepath.Join(s.dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (s *Service) dropStrays(now time.Time, ids []string) error {
	known := make(map[string]bool, len(ids))
	for _, id := range ids {
		known[id] = true
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || known[e.Name()] {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) < strayAge {
			continue
		}
		if ValidID(e.Name()) || strings.HasPrefix(e.Name(), ".tmp-") {
			_ = os.Remove(filepath.Join(s.dir, e.Name()))
		}
	}
	return nil
}

// OwnerAssets counts the images an owner saved and their bytes.
func (s *Service) OwnerAssets(ctx context.Context, owner string) (int, int64, error) {
	rows, err := s.q.ListAssetsByOwner(ctx, owner)
	if err != nil {
		return 0, 0, err
	}
	var size int64
	for _, r := range rows {
		size += r.Size
	}
	return len(rows), size, nil
}

// DeleteOwner deletes the images an owner saved that nothing still shows (an identical image
// saved later by someone else shares the id and is kept).
func (s *Service) DeleteOwner(ctx context.Context, owner string) error {
	s.mu.Lock()
	sources := slices.Clone(s.sources)
	s.mu.Unlock()
	used := map[string]bool{}
	for _, src := range sources {
		ids, err := src(ctx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			used[id] = true
		}
	}
	rows, err := s.q.ListAssetsByOwner(ctx, owner)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rows {
		if used[r.ID] {
			continue
		}
		if err := s.q.DeleteAsset(ctx, r.ID); err != nil {
			return err
		}
		if err := os.Remove(s.path(r.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
