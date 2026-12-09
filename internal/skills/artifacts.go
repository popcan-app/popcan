package skills

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxArtifactBytes      = 1 << 20
	MaxArtifacts          = 32
	MaxArtifactsBytes     = 8 << 20
	MaxArtifactNameLength = 64
	MaxArtifactSummary    = 120

	ArtifactJSON = "json"
	ArtifactText = "text"
	ArtifactPNG  = "png"
)

var ErrArtifactTooLarge = errors.New("skills: artifact too large")

type SkillArtifact struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind" enum:"json,text,png"`
	SizeBytes   int64  `json:"sizeBytes"`
	SavedAt     int64  `json:"savedAt"`
	RunID       string `json:"runId"`
	Description string `json:"description"`
	Seq         int64  `json:"-"`
	CallerID    string `json:"-"`
}

type ArtifactStore interface {
	List(ctx context.Context, slug string) ([]SkillArtifact, error)
	Get(ctx context.Context, slug, id string) (SkillArtifact, []byte, error)
	Put(ctx context.Context, slug string, a SkillArtifact, content []byte) (SkillArtifact, error)
	Delete(ctx context.Context, slug, id string) error
	DeleteAll(ctx context.Context, slug string) error
}

func ValidArtifactID(id string) bool {
	if id == "" || len(id) > MaxArtifactNameLength {
		return false
	}
	for i, c := range []byte(id) {
		alnum := c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
		if !alnum && (i == 0 || c != '.' && c != '_' && c != '-') {
			return false
		}
	}
	return true
}

func artifactExt(kind string) string {
	switch kind {
	case ArtifactJSON:
		return ".json"
	case ArtifactText:
		return ".txt"
	case ArtifactPNG:
		return ".png"
	}
	return ""
}

func artifactContentType(kind string) string {
	switch kind {
	case ArtifactJSON:
		return "application/json"
	case ArtifactPNG:
		return "image/png"
	}
	return "text/plain; charset=utf-8"
}

func ArtifactID(name, kind string) (string, error) {
	id := strings.TrimSuffix(name, artifactExt(kind))
	if artifactExt(kind) == "" || !ValidArtifactID(id) {
		return "", fmt.Errorf("%w: artifact name", ErrInvalid)
	}
	return id, nil
}

func summarize(kind string, content []byte) string {
	switch kind {
	case ArtifactJSON:
		var buf bytes.Buffer
		if json.Compact(&buf, content) == nil {
			return textcap.Line(buf.String(), MaxArtifactSummary)
		}
	case ArtifactText:
		first, _, _ := strings.Cut(string(content), "\n")
		return textcap.Line(first, MaxArtifactSummary)
	case ArtifactPNG:
		if cfg, err := png.DecodeConfig(bytes.NewReader(content)); err == nil {
			return fmt.Sprintf("PNG %d×%d", cfg.Width, cfg.Height)
		}
	}
	return ""
}

func checkArtifact(kind string, content []byte) error {
	if len(content) > MaxArtifactBytes {
		return ErrArtifactTooLarge
	}
	switch kind {
	case ArtifactJSON:
		if !json.Valid(content) {
			return fmt.Errorf("%w: artifact json", ErrInvalid)
		}
	case ArtifactText:
		if !textcap.Valid(string(content), MaxArtifactBytes) {
			return fmt.Errorf("%w: artifact text", ErrInvalid)
		}
	case ArtifactPNG:
		if _, err := png.DecodeConfig(bytes.NewReader(content)); err != nil {
			return fmt.Errorf("%w: artifact png", ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: artifact kind", ErrInvalid)
	}
	return nil
}

func prepareArtifact(slug string, a SkillArtifact, content []byte) (SkillArtifact, error) {
	if !ValidSlug(slug) || !ValidArtifactID(a.ID) {
		return SkillArtifact{}, fmt.Errorf("%w: artifact name", ErrInvalid)
	}
	if err := checkArtifact(a.Kind, content); err != nil {
		return SkillArtifact{}, err
	}
	a.Name = a.ID + artifactExt(a.Kind)
	a.SizeBytes = int64(len(content))
	a.RunID = textcap.Line(a.RunID, 64)
	a.Description = summarize(a.Kind, content)
	return a, nil
}

func evictions(existing []SkillArtifact, id string, size int64) []string {
	kept := slices.DeleteFunc(slices.Clone(existing), func(a SkillArtifact) bool { return a.ID == id })
	slices.SortFunc(kept, func(a, b SkillArtifact) int {
		return cmp.Or(cmp.Compare(a.Seq, b.Seq), strings.Compare(a.ID, b.ID))
	})
	var total int64
	for _, a := range kept {
		total += a.SizeBytes
	}
	var out []string
	for len(kept) > 0 && (len(kept)+1 > MaxArtifacts || total+size > MaxArtifactsBytes) {
		out = append(out, kept[0].ID)
		total -= kept[0].SizeBytes
		kept = kept[1:]
	}
	return out
}

func nextSeq(existing []SkillArtifact) int64 {
	var m int64
	for _, a := range existing {
		m = max(m, a.Seq)
	}
	return m + 1
}

type memoryArtifacts struct {
	mu    sync.Mutex
	items map[string]map[string]memoryArtifact
}

type memoryArtifact struct {
	meta    SkillArtifact
	content []byte
}

func MemoryArtifacts() ArtifactStore {
	return &memoryArtifacts{items: map[string]map[string]memoryArtifact{}}
}

func (m *memoryArtifacts) list(slug string) []SkillArtifact {
	out := []SkillArtifact{}
	for _, it := range m.items[slug] {
		out = append(out, it.meta)
	}
	slices.SortFunc(out, func(a, b SkillArtifact) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (m *memoryArtifacts) List(_ context.Context, slug string) ([]SkillArtifact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.list(slug), nil
}

func (m *memoryArtifacts) Get(_ context.Context, slug, id string) (SkillArtifact, []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[slug][id]
	if !ok {
		return SkillArtifact{}, nil, ErrNotFound
	}
	return it.meta, bytes.Clone(it.content), nil
}

func (m *memoryArtifacts) Put(_ context.Context, slug string, a SkillArtifact, content []byte) (SkillArtifact, error) {
	a, err := prepareArtifact(slug, a, content)
	if err != nil {
		return SkillArtifact{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	existing := m.list(slug)
	if m.items[slug] == nil {
		m.items[slug] = map[string]memoryArtifact{}
	}
	for _, id := range evictions(existing, a.ID, a.SizeBytes) {
		delete(m.items[slug], id)
	}
	a.Seq = nextSeq(existing)
	m.items[slug][a.ID] = memoryArtifact{meta: a, content: bytes.Clone(content)}
	return a, nil
}

func (m *memoryArtifacts) Delete(_ context.Context, slug, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[slug][id]; !ok {
		return ErrNotFound
	}
	delete(m.items[slug], id)
	return nil
}

func (m *memoryArtifacts) DeleteAll(_ context.Context, slug string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, slug)
	return nil
}

type sqlArtifacts struct {
	mu sync.Mutex
	q  *db.Queries
}

func SQLArtifacts(q *db.Queries) ArtifactStore { return &sqlArtifacts{q: q} }

func (s *sqlArtifacts) list(ctx context.Context, slug string) ([]SkillArtifact, error) {
	rows, err := s.q.ListSkillArtifacts(ctx, slug)
	if err != nil {
		return nil, ErrStorage
	}
	out := make([]SkillArtifact, 0, len(rows))
	for _, r := range rows {
		out = append(out, SkillArtifact{
			ID: r.Name, Name: r.Name + artifactExt(r.Kind), Kind: r.Kind, SizeBytes: r.SizeBytes,
			SavedAt: r.SavedAt, RunID: r.RunID, Description: r.Description, Seq: r.Seq, CallerID: r.CallerID,
		})
	}
	return out, nil
}

func (s *sqlArtifacts) List(ctx context.Context, slug string) ([]SkillArtifact, error) {
	return s.list(ctx, slug)
}

func (s *sqlArtifacts) Get(ctx context.Context, slug, id string) (SkillArtifact, []byte, error) {
	r, err := s.q.GetSkillArtifact(ctx, db.GetSkillArtifactParams{Slug: slug, Name: id})
	if errors.Is(err, sql.ErrNoRows) {
		return SkillArtifact{}, nil, ErrNotFound
	}
	if err != nil {
		return SkillArtifact{}, nil, ErrStorage
	}
	return SkillArtifact{
		ID: r.Name, Name: r.Name + artifactExt(r.Kind), Kind: r.Kind, SizeBytes: r.SizeBytes,
		SavedAt: r.SavedAt, RunID: r.RunID, Description: r.Description, Seq: r.Seq, CallerID: r.CallerID,
	}, r.Content, nil
}

func (s *sqlArtifacts) Put(ctx context.Context, slug string, a SkillArtifact, content []byte) (SkillArtifact, error) {
	a, err := prepareArtifact(slug, a, content)
	if err != nil {
		return SkillArtifact{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.list(ctx, slug)
	if err != nil {
		return SkillArtifact{}, err
	}
	for _, id := range evictions(existing, a.ID, a.SizeBytes) {
		if _, err := s.q.DeleteSkillArtifact(ctx, db.DeleteSkillArtifactParams{Slug: slug, Name: id}); err != nil {
			return SkillArtifact{}, ErrStorage
		}
	}
	a.Seq = nextSeq(existing)
	err = s.q.PutSkillArtifact(ctx, db.PutSkillArtifactParams{
		Slug: slug, Name: a.ID, Kind: a.Kind, Content: content, SizeBytes: a.SizeBytes,
		Description: a.Description, RunID: a.RunID, SavedAt: a.SavedAt, Seq: a.Seq, CallerID: a.CallerID,
	})
	if err != nil {
		return SkillArtifact{}, ErrStorage
	}
	return a, nil
}

func (s *sqlArtifacts) Delete(ctx context.Context, slug, id string) error {
	n, err := s.q.DeleteSkillArtifact(ctx, db.DeleteSkillArtifactParams{Slug: slug, Name: id})
	if err != nil {
		return ErrStorage
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *sqlArtifacts) DeleteAll(ctx context.Context, slug string) error {
	if err := s.q.DeleteSkillArtifacts(ctx, slug); err != nil {
		return ErrStorage
	}
	return nil
}

func (s *Service) ListArtifacts(ctx context.Context, slug string) ([]SkillArtifact, error) {
	if _, err := s.Get(ctx, slug); err != nil {
		return nil, err
	}
	return s.arts.List(ctx, slug)
}

func (s *Service) GetArtifact(ctx context.Context, slug, id string) (SkillArtifact, []byte, error) {
	if !ValidSlug(slug) || !ValidArtifactID(id) {
		return SkillArtifact{}, nil, ErrNotFound
	}
	return s.arts.Get(ctx, slug, id)
}

func (a SkillArtifact) visibleTo(p auth.Principal) bool {
	return p.Kind == "owner" || p.TokenID != "" && a.CallerID == p.TokenID
}

func (s *Service) ListArtifactsAs(ctx context.Context, p auth.Principal, slug string) ([]SkillArtifact, error) {
	l, err := s.ListArtifacts(ctx, slug)
	return slices.DeleteFunc(l, func(a SkillArtifact) bool { return !a.visibleTo(p) }), err
}

func (s *Service) GetArtifactAs(ctx context.Context, p auth.Principal, slug, id string) (SkillArtifact, []byte, error) {
	a, content, err := s.GetArtifact(ctx, slug, id)
	if err == nil && !a.visibleTo(p) {
		return SkillArtifact{}, nil, ErrNotFound
	}
	return a, content, err
}

func (s *Service) DeleteArtifact(ctx context.Context, slug, id string) error {
	if !ValidSlug(slug) || !ValidArtifactID(id) {
		return ErrNotFound
	}
	return s.arts.Delete(ctx, slug, id)
}

type artifactRun struct {
	store   ArtifactStore
	slug    string
	runID   string
	device  string
	display int
	devices agenttools.Devices
	granted []string
	now     func() time.Time
}

func (r artifactRun) put(ctx context.Context, name, kind string, content []byte) (any, error) {
	id, err := ArtifactID(name, kind)
	if err != nil {
		return nil, errArgs
	}
	a, err := r.store.Put(ctx, r.slug, SkillArtifact{ID: id, Kind: kind, RunID: r.runID, SavedAt: r.now().Unix(), CallerID: runFrom(ctx).caller.ID}, content)
	if errors.Is(err, ErrArtifactTooLarge) {
		return nil, fmt.Errorf("%w: artifact size", scripthost.ErrTooLarge)
	}
	if errors.Is(err, ErrInvalid) {
		return nil, errArgs
	}
	if err != nil {
		return nil, fmt.Errorf("%w: artifact storage", scripthost.ErrScript)
	}
	return a, nil
}

func (r artifactRun) read(ctx context.Context, name, kind string) ([]byte, bool, error) {
	id, err := ArtifactID(name, kind)
	if err != nil {
		return nil, false, errArgs
	}
	a, content, err := r.store.Get(ctx, r.slug, id)
	if errors.Is(err, ErrNotFound) || err == nil && a.Kind != kind {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("%w: artifact storage", scripthost.ErrScript)
	}
	return content, true, nil
}

func (r artifactRun) screenshotPNG(ctx context.Context, device string, display int) ([]byte, error) {
	if !slices.Contains(r.granted, "devices") && !slices.Contains(r.granted, "*") {
		return nil, fmt.Errorf("%w: needs devices", scripthost.ErrCapability)
	}
	if device == "" {
		return nil, errArgs
	}
	img, err := agenttools.DevicesOr(r.devices).Screenshot(ctx, device, display)
	if err != nil {
		return nil, toolErr(err)
	}
	if img.Format == "png" && len(img.Data) <= MaxArtifactBytes {
		if _, err := png.DecodeConfig(bytes.NewReader(img.Data)); err == nil {
			return img.Data, nil
		}
	}
	decoded, _, err := images.Decode(img.Data)
	if err != nil {
		return nil, toolErr(err)
	}
	return fitPNG(decoded)
}

func fitPNG(img image.Image) ([]byte, error) {
	side := max(img.Bounds().Dx(), img.Bounds().Dy())
	for range 6 {
		scaled := img
		if max(img.Bounds().Dx(), img.Bounds().Dy()) > side {
			t, err := images.Thumb(img, side)
			if err != nil {
				return nil, toolErr(err)
			}
			scaled = t
		}
		b, err := images.Encode(scaled, "png", 0)
		if err != nil {
			return nil, toolErr(err)
		}
		if len(b) <= MaxArtifactBytes {
			return b, nil
		}
		side = side * 3 / 4
	}
	return nil, fmt.Errorf("%w: artifact size", scripthost.ErrTooLarge)
}

func artifactModule(r artifactRun) scripthost.Module {
	return scripthost.Module{
		"save": {Need: "artifacts", Call: func(ctx context.Context, a []any) (any, error) {
			name, err := str(a, 0)
			if err != nil || len(a) < 2 {
				return nil, errArgs
			}
			b, err := json.Marshal(a[1])
			if err != nil {
				return nil, errArgs
			}
			return r.put(ctx, name, ArtifactJSON, b)
		}},
		"json": {Need: "artifacts", Call: func(ctx context.Context, a []any) (any, error) {
			name, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			content, ok, err := r.read(ctx, name, ArtifactJSON)
			if err != nil {
				return nil, err
			}
			if !ok {
				if len(a) > 1 {
					return a[1], nil
				}
				return nil, nil
			}
			return json.RawMessage(content), nil
		}},
		"text": {Need: "artifacts", Call: func(ctx context.Context, a []any) (any, error) {
			name, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			if len(a) > 1 && a[1] != nil {
				text, ok := a[1].(string)
				if !ok {
					return nil, errArgs
				}
				return r.put(ctx, name, ArtifactText, []byte(text))
			}
			content, ok, err := r.read(ctx, name, ArtifactText)
			if err != nil || !ok {
				return nil, err
			}
			return string(content), nil
		}},
		"screenshot": {Need: "artifacts", Call: func(ctx context.Context, a []any) (any, error) {
			name, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			if _, err := ArtifactID(name, ArtifactPNG); err != nil {
				return nil, errArgs
			}
			device, display := r.device, r.display
			if d := optStr(a, 1); d != "" {
				device, display = d, optNum(a, 2)
			}
			b, err := r.screenshotPNG(ctx, device, display)
			if err != nil {
				return nil, err
			}
			return r.put(ctx, name, ArtifactPNG, b)
		}},
		"list": {Need: "artifacts", Call: func(ctx context.Context, _ []any) (any, error) {
			l, err := r.store.List(ctx, r.slug)
			if err != nil {
				return nil, fmt.Errorf("%w: artifact storage", scripthost.ErrScript)
			}
			return l, nil
		}},
	}
}

func (s *Service) runArtifacts(slug string, granted []string, h Hooks, alive *life) scripthost.Module {
	return artifactModule(artifactRun{
		store: livingArtifacts{ArtifactStore: s.arts, lives: &s.lives, life: alive}, slug: slug, runID: h.RunID, device: h.Device, display: h.Display,
		devices: s.deps.Devices, granted: granted, now: s.now,
	})
}

func testArtifacts(slug string) scripthost.Module {
	return artifactModule(artifactRun{
		store: MemoryArtifacts(), slug: slug, runID: "test", device: "pixel-1",
		devices: fake.New(), granted: []string{"*"}, now: fixedTestClock,
	})
}
