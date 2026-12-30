package skills

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/takes"
)

type CanLine struct {
	Kind string `json:"kind" enum:"pays,sends,deletes,pair,app,host,slot,skill,mcp,hook,right,page"`
	What string `json:"what"`
	To   string `json:"to,omitempty"`
	New  bool   `json:"new,omitempty"`
}

type Can struct {
	Hash      string    `json:"hash"`
	Lines     []CanLine `json:"lines"`
	Functions []string  `json:"functions"`
}

type PackLanding struct {
	Pack    string
	Message string
	Files   map[string]string // by path in the workspace; all of the merged state
	Delete  []string
	CanHash string
	Fresh   bool // the data of an own skill of that name is set aside
}

type PackLanded struct {
	Commit   string
	Problems []CodeProblem
	Failed   []string
}

type PackOrigin struct {
	Pack       string            `json:"pack"`
	SourceName string            `json:"sourceName"`
	Version    int               `json:"version"`
	Authors    []packfile.Author `json:"authors"`
}

type SkillSetting struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Kind    string `json:"kind" enum:"text,number,switch,list,other"`
	Default any    `json:"default"`
	Value   any    `json:"value"`
	Changed bool   `json:"changed,omitempty"`
	Needed  bool   `json:"needed,omitempty"`
}

func (s *Service) Can(ctx context.Context, files map[string]string) (Can, []CodeProblem, error) {
	return Can{}, nil, errors.ErrUnsupported
}

// LandPack is for the owner only.
func (s *Service) LandPack(ctx context.Context, c Caller, l PackLanding) (PackLanded, error) {
	return PackLanded{}, errors.ErrUnsupported
}

// PackBase is the whole untouched pack of the installed version by its path in the pack's folder.
func (s *Service) PackBase(ctx context.Context, pack string) (map[string]string, error) {
	return nil, errors.ErrUnsupported
}

func (s *Service) SetPackBase(ctx context.Context, pack string, files map[string]string) error {
	return errors.ErrUnsupported
}

// PausePack without a reason lets them go on.
func (s *Service) PausePack(ctx context.Context, slugs []string, why string) error {
	return errors.ErrUnsupported
}

func (s *Service) Take(ctx context.Context, work, run string) (takes.Take, error) {
	return takes.Take{}, errors.ErrUnsupported
}

func (s *Service) Settings(ctx context.Context, slug string) ([]SkillSetting, error) {
	return nil, errors.ErrUnsupported
}

func (s *Service) SetSettings(ctx context.Context, slug string, values map[string]any) error {
	return errors.ErrUnsupported
}

func (s *Service) SetPackOrigin(of func(ctx context.Context, slug string) (PackOrigin, bool)) {}
