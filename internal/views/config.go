package views

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/skills"
)

const (
	configText   = "text"
	configNumber = "number"
	configSwitch = "switch"
	configList   = "list"
	configOther  = "other"

	maxSetting  = 500
	maxSettings = 50
)

// ViewConfigField is one setting of the views of a skill. Its kind is that of its default.
type ViewConfigField struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind" enum:"text,number,switch,list,other" doc:"list is a list of texts; other cannot be edited here"`
	Value   any      `json:"value" doc:"What the views get now"`
	Default any      `json:"default"`
	Changed bool     `json:"changed,omitempty" doc:"Whether something else than the default is stored"`
	Views   []string `json:"views" doc:"The views that take it"`
}

// ViewConfig is what the views of a skill can be set to.
type ViewConfig struct {
	Skill  string            `json:"skill"`
	Fields []ViewConfigField `json:"fields"`
}

func configKind(v any) string {
	switch x := v.(type) {
	case string:
		return configText
	case float64:
		return configNumber
	case bool:
		return configSwitch
	case []any:
		if !slices.ContainsFunc(x, func(e any) bool { _, ok := e.(string); return !ok }) {
			return configList
		}
	}
	return configOther
}

// storedConfig is what is kept over the defaults. ErrInvalid says that the skill keeps something else under the key.
func (s *Service) storedConfig(ctx context.Context, slug string) (map[string]any, error) {
	e, err := s.Data.KVGet(ctx, agentdata.Owner{Kind: "skill", ID: slug}, skills.ViewConfig)
	if errors.Is(err, agentdata.ErrNotFound) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if json.Unmarshal(e.Value, &out) != nil || out == nil {
		return map[string]any{}, fmt.Errorf("%w: the skill keeps something else than settings under %s", ErrInvalid, skills.ViewConfig)
	}
	return out, nil
}

// Config lists the settings of a skill's views: the defaults in their code and what is stored over them.
func (s *Service) Config(ctx context.Context, slug string) (ViewConfig, error) {
	sk, err := s.Skills.Get(ctx, slug)
	if errors.Is(err, skills.ErrNotFound) {
		return ViewConfig{}, ErrNotFound
	}
	if err != nil {
		return ViewConfig{}, err
	}
	stored, err := s.storedConfig(ctx, slug)
	if err != nil && !errors.Is(err, ErrInvalid) {
		return ViewConfig{}, err
	}
	out := ViewConfig{Skill: slug, Fields: []ViewConfigField{}}
	for _, f := range sk.Functions {
		if f.View == nil || len(f.View.Config) == 0 {
			continue
		}
		var defaults map[string]any
		if json.Unmarshal(f.View.Config, &defaults) != nil {
			continue
		}
		for _, name := range sortedKeys(defaults) {
			if i := slices.IndexFunc(out.Fields, func(c ViewConfigField) bool { return c.Name == name }); i >= 0 {
				c := &out.Fields[i]
				c.Views = append(c.Views, f.Name)
				if c.Kind != configKind(defaults[name]) {
					c.Kind = configOther
				}
				continue
			}
			c := ViewConfigField{Name: name, Kind: configKind(defaults[name]), Value: defaults[name], Default: defaults[name], Views: []string{f.Name}}
			if v, ok := stored[name]; ok {
				c.Value, c.Changed = v, true
			}
			out.Fields = append(out.Fields, c)
		}
	}
	slices.SortFunc(out.Fields, func(a, b ViewConfigField) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// SetConfig stores settings over the defaults; nil takes one back to its default. The views are drawn again because the
// skill's data changed.
func (s *Service) SetConfig(ctx context.Context, slug string, values map[string]any) (ViewConfig, error) {
	s.config.Lock()
	defer s.config.Unlock()
	cur, err := s.Config(ctx, slug)
	if err != nil {
		return ViewConfig{}, err
	}
	next, err := s.storedConfig(ctx, slug)
	if err != nil {
		return ViewConfig{}, err
	}
	for _, name := range sortedKeys(values) {
		i := slices.IndexFunc(cur.Fields, func(c ViewConfigField) bool { return c.Name == name })
		if i < 0 {
			return ViewConfig{}, fmt.Errorf("%w: no view of the skill takes %s", ErrInvalid, clip(name))
		}
		if values[name] == nil {
			delete(next, name)
			continue
		}
		if why := fits(cur.Fields[i].Kind, values[name]); why != "" {
			return ViewConfig{}, fmt.Errorf("%w: %s %s", ErrInvalid, name, why)
		}
		next[name] = values[name]
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return ViewConfig{}, ErrInvalid
	}
	o := agentdata.Owner{Kind: "skill", ID: slug}
	if len(next) == 0 {
		err = s.Data.KVDelete(ctx, o, skills.ViewConfig)
	} else {
		err = s.Data.KVSet(ctx, o, skills.ViewConfig, raw, "owner")
	}
	if err != nil {
		return ViewConfig{}, err
	}
	return s.Config(ctx, slug)
}

func fits(kind string, v any) string {
	text := func(s string) bool {
		return utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxSetting && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' })
	}
	if kind == configOther {
		return "cannot be edited here"
	}
	if got := configKind(v); got != kind {
		return "is a " + kind + ", not a " + got
	}
	switch x := v.(type) {
	case string:
		if !text(x) {
			return fmt.Sprintf("takes at most %d plain characters", maxSetting)
		}
	case float64:
		if math.IsNaN(x) || math.Abs(x) > 1e15 {
			return "is too large"
		}
	case []any:
		if len(x) > maxSettings || slices.ContainsFunc(x, func(e any) bool { s, _ := e.(string); return !text(s) || strings.TrimSpace(s) == "" }) {
			return fmt.Sprintf("takes at most %d entries of at most %d characters", maxSettings, maxSetting)
		}
	}
	return ""
}
