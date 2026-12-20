package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

// VariantInput is one variant an agent proposes: changes to the module's files as the agent has them now.
type VariantInput struct {
	Note  string       `json:"note,omitempty"`
	Files []FileChange `json:"files"`
}

// Variant is a variant drawn from a fixture, or why it could not be.
type Variant struct {
	N        int           `json:"n"`
	Note     string        `json:"note"`
	Widgets  []DrawnWidget `json:"widgets"`
	Pages    []DrawnPage   `json:"pages"`
	Problems []CodeProblem `json:"problems"`
	Error    string        `json:"error,omitempty"`
	// Commit is the variant as it is kept; a choice names it, so that only the variant shown is chosen.
	Commit string `json:"commit,omitempty"`
}

// VariantSet is the variants of a module one actor proposed for the owner to pick from.
type VariantSet struct {
	Slug     string    `json:"slug"`
	Actor    string    `json:"actor"`
	Variants []Variant `json:"variants"`
}

// DrawLane is what a batch of variants takes one place of while it is drawn: the views' share of the host's jobs.
type DrawLane interface {
	Acquire(ctx context.Context) error
	Release()
}

func (s *Service) SetDrawLane(l DrawLane) { s.drawLane.Store(&l) }

var (
	// ErrOwnerChooses is a choice of a variant by anyone but the owner (SEC-12).
	ErrOwnerChooses = errors.New("skills: only the owner chooses a variant")
	// ErrVariantChanged is a choice of a variant that is no longer the one shown, or whose draft moved on since.
	ErrVariantChanged = errors.New("skills: the variants changed since they were shown")
)

const (
	variantFiles = MaxSkillFiles
	// FixtureFile is the data a module is drawn with for variants, and the one its tests import.
	FixtureFile = "fixture.json"
)

// ProposeVariants keeps two or three variants of a module apart from the caller's draft and draws each from the
// fixture alone. The fixture is the one given, or the variant's own fixture.json.
func (s *Service) ProposeVariants(ctx context.Context, c Caller, slug string, ins []VariantInput, fixture json.RawMessage) (VariantSet, error) {
	if err := s.notRenaming(); err != nil {
		return VariantSet{}, err
	}
	if !ValidSlug(slug) || len(ins) < 2 || len(ins) > MaxVariants {
		return VariantSet{}, fmt.Errorf("%w: propose 2 to %d variants of one module", ErrInvalid, MaxVariants)
	}
	var given *Fixture
	if len(fixture) > 0 && string(fixture) != "null" {
		fx, err := ParseFixture(fixture)
		if err != nil {
			return VariantSet{}, err
		}
		given = &fx
	}
	actor := ActorOf(c)
	start, base, work, err := s.variantStart(actor, slug)
	if err != nil {
		return VariantSet{}, err
	}
	notes, all := make([]string, 0, len(ins)), make([]scripthost.Files, 0, len(ins))
	for i, in := range ins {
		files, err := changed(start, in.Files)
		if err != nil {
			return VariantSet{}, fmt.Errorf("variant %d: %w", i+1, err)
		}
		if _, ok := files[workspace.WidgetEntry]; !ok {
			return VariantSet{}, fmt.Errorf("%w: variant %d has no %s: variants are of widget modules", ErrInvalid, i+1, workspace.WidgetEntry)
		}
		notes, all = append(notes, strings.TrimSpace(in.Note)), append(all, files)
	}
	var lane DrawLane
	if l := s.drawLane.Load(); l != nil {
		lane = *l
	}
	set := VariantSet{Slug: slug, Actor: actor, Variants: []Variant{}}
	drawn := make([]json.RawMessage, 0, len(all))
	for i := range all {
		v := s.drawVariant(ctx, actor, slug, i+1, notes[i], all[i], given, lane)
		raw, err := json.Marshal(v)
		if err != nil {
			return VariantSet{}, ErrStorage
		}
		if len(raw) > maxDrawnBytes {
			v.Widgets, v.Pages = []DrawnWidget{}, []DrawnPage{}
			v.Error = fmt.Sprintf("its drawing takes more than %d KiB, too much to keep: draw fewer widgets, pages or sizes", maxDrawnBytes>>10)
			if raw, err = json.Marshal(v); err != nil {
				return VariantSet{}, ErrStorage
			}
		}
		set.Variants, drawn = append(set.Variants, v), append(drawn, raw)
	}
	stored, err := s.repo.PutVariants(actor, slug, base, work, notes, all, drawn)
	if err != nil {
		return VariantSet{}, err
	}
	for i := range set.Variants {
		set.Variants[i].Commit = stored[i].Commit
	}
	return set, nil
}

// variantStart is the module's own files as the actor works on them: its draft, else main, else none; base is the
// version they started from and work names them, so that a choice made later sees whether they moved on.
func (s *Service) variantStart(actor, slug string) (scripthost.Files, string, string, error) {
	work, err := s.repo.WorkingTree(actor, slug)
	if err != nil {
		return nil, "", "", err
	}
	main, base, err := s.mainCode(slug)
	if err != nil {
		return nil, "", "", err
	}
	files := main
	if d, df, err := s.repo.Draft(actor, slug); err == nil {
		files, base = df, d.Base
	} else if !errors.Is(err, ErrNotFound) {
		return nil, "", "", err
	}
	own, _ := splitShared(files)
	if own == nil {
		own = scripthost.Files{}
	}
	return own, base, work, nil
}

func changed(start scripthost.Files, changes []FileChange) (scripthost.Files, error) {
	if len(changes) == 0 || len(changes) > variantFiles*2 {
		return nil, fmt.Errorf("%w: 1 to %d files", ErrInvalid, variantFiles*2)
	}
	files := maps.Clone(start)
	for _, ch := range changes {
		if strings.HasPrefix(ch.Path, workspace.SharedUp) {
			return nil, fmt.Errorf("%w: %s is outside the module", ErrInvalid, ch.Path)
		}
		if err := cleanName(ch.Path); err != nil {
			return nil, err
		}
		src, exists := files[ch.Path]
		if !exists && !ch.Delete {
			if err := workspace.CheckModulePath(ch.Path); err != nil {
				return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
			}
		}
		next, keep, err := changeFile(ch, src, exists)
		if err != nil {
			return nil, err
		}
		if keep {
			files[ch.Path] = next
		} else {
			delete(files, ch.Path)
		}
	}
	return files, nil
}

func (s *Service) drawVariant(ctx context.Context, actor, slug string, n int, note string, own scripthost.Files, given *Fixture, lane DrawLane) Variant {
	v := Variant{N: n, Note: note, Widgets: []DrawnWidget{}, Pages: []DrawnPage{}, Problems: []CodeProblem{}}
	fail := func(err error) Variant {
		v.Error = truncate(problemText(err), 600)
		return v
	}
	code, err := s.repo.Compose(actor, own)
	if err != nil {
		return fail(err)
	}
	_, _, ps, err := s.CheckProblems(ctx, code)
	for _, p := range ps {
		if p.Severity == scripthost.SeverityError {
			v.Problems = append(v.Problems, p)
		}
	}
	if err != nil {
		return fail(err)
	}
	if len(v.Problems) > 0 {
		return fail(fmt.Errorf("%w: the code has errors", ErrInvalid))
	}
	fx := Fixture{}
	if given != nil {
		fx = *given
	} else if raw, ok := own[FixtureFile]; ok {
		if fx, err = ParseFixture(json.RawMessage(raw)); err != nil {
			return fail(err)
		}
	}
	d, err := s.drawFixtureIn(ctx, slug, code, fx, lane)
	if err != nil {
		return fail(err)
	}
	v.Widgets, v.Pages = d.Widgets, d.Pages
	return v
}

// VariantSets are the variants of a module that wait for the owner, of every actor, as they were drawn.
func (s *Service) VariantSets(slug string) ([]VariantSet, error) {
	actors, err := s.repo.VariantActors(slug)
	if err != nil {
		return nil, err
	}
	out := []VariantSet{}
	for _, a := range actors {
		waiting, _, err := s.repo.Variants(a, slug)
		if err != nil {
			return nil, err
		}
		set := VariantSet{Slug: slug, Actor: a, Variants: []Variant{}}
		for _, w := range waiting {
			v := Variant{N: w.N, Note: w.Note, Widgets: []DrawnWidget{}, Pages: []DrawnPage{}, Problems: []CodeProblem{}}
			if len(w.Drawn) == 0 || json.Unmarshal(w.Drawn, &v) != nil {
				v.Widgets, v.Pages = []DrawnWidget{}, []DrawnPage{}
				v.Error = "Popcan kept no drawing of this variant"
			}
			if v.Pages == nil {
				v.Pages = []DrawnPage{}
			}
			v.N, v.Note, v.Commit = w.N, w.Note, w.Commit
			set.Variants = append(set.Variants, v)
		}
		if len(set.Variants) > 0 {
			out = append(out, set)
		}
	}
	return out, nil
}

// Variants are the caller's variants of a module that wait, and the one the owner chose.
func (s *Service) Variants(c Caller, slug string) ([]StoredVariant, *StoredVariant, error) {
	return s.repo.Variants(ActorOf(c), slug)
}

// ChooseVariant is the owner's tap on a variant: it becomes the draft of the actor that proposed it, which then goes
// through the usual checks and approvals when it is applied, and the other variants are deleted. commit is the
// variant the owner saw; the choice is refused when it is no longer the one waiting or the draft moved on since.
func (s *Service) ChooseVariant(c Caller, actor, slug string, n int, commit string) (DraftRef, error) {
	if !c.owner() {
		return DraftRef{}, ErrOwnerChooses
	}
	if err := s.notRenaming(); err != nil {
		return DraftRef{}, err
	}
	return s.repo.ChooseVariant(actor, slug, n, commit, "Owner")
}
