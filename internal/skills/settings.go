package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

const (
	SettingText   = "text"
	SettingNumber = "number"
	SettingSwitch = "switch"
	SettingList   = "list"
	SettingOther  = "other"

	// SettingsFile holds what the settings answer in a test.
	SettingsFile = "fixtures/settings.json"

	maxSettings     = 24
	maxSettingLabel = 120
	maxSettingText  = 500
	maxSettingItems = 50
	// settingKept is how long the value of a setting the code no longer has is kept, in case it comes back.
	settingKept = 30 * 24 * time.Hour
)

func settingKind(v any) string {
	switch x := v.(type) {
	case string:
		return SettingText
	case float64:
		return SettingNumber
	case bool:
		return SettingSwitch
	case []any:
		if !slices.ContainsFunc(x, func(e any) bool { _, ok := e.(string); return !ok }) {
			return SettingList
		}
	}
	return SettingOther
}

// viewConfig is the settings a view names in its config, with their defaults.
func viewConfig(f scripthost.FnSpec) map[string]any {
	var defaults map[string]any
	if f.View == nil || len(f.View.Config) == 0 || json.Unmarshal(f.View.Config, &defaults) != nil {
		return nil
	}
	return defaults
}

// settingsIn are the settings of settings.ts and those the views name in their config; one name is one setting.
func settingsIn(meta Meta, fns []scripthost.FnSpec) []SkillSetting {
	out := []SkillSetting{}
	for _, s := range meta.Settings {
		out = append(out, SkillSetting{Name: s.Name, Label: s.Label, Kind: s.Kind, Default: s.Default, Value: s.Default, Needed: s.Needed})
	}
	for _, f := range fns {
		config := viewConfig(f)
		for _, name := range slices.Sorted(maps.Keys(config)) {
			kind := settingKind(config[name])
			i := slices.IndexFunc(out, func(s SkillSetting) bool { return s.Name == name })
			switch {
			case i < 0:
				out = append(out, SkillSetting{Name: name, Label: name, Kind: kind, Default: config[name], Value: config[name]})
			case out[i].Kind != kind:
				out[i].Kind = SettingOther
			}
		}
	}
	return out
}

func checkSettings(meta Meta, fns []scripthost.FnSpec) error {
	if len(meta.Settings) > maxSettings {
		return fmt.Errorf("%w: settings.ts has more than %d settings", ErrInvalid, maxSettings)
	}
	seen := map[string]bool{}
	for _, s := range meta.Settings {
		at := "the setting " + truncate(s.Name, 40)
		switch {
		case !validFnName(s.Name) || len(s.Name) > 40 || seen[s.Name]:
			return fmt.Errorf("%w: %s has no name of its own", ErrInvalid, at)
		case strings.TrimSpace(s.Label) == "" || !textcap.Valid(s.Label, maxSettingLabel) || textcap.Line(s.Label, maxSettingLabel) != s.Label:
			return fmt.Errorf("%w: %s: label is one short line", ErrInvalid, at)
		case askform.Secret(s.Name + " " + s.Label):
			return fmt.Errorf("%w: %s asks for a secret; name it in stash.ts", ErrInvalid, at)
		case s.Kind == SettingOther || settingKind(s.Default) != s.Kind:
			return fmt.Errorf("%w: %s: its default is a text, a number, true or false, or a list of texts", ErrInvalid, at)
		}
		if why := settingFits(s.Kind, s.Default); why != "" {
			return fmt.Errorf("%w: %s: its default %s", ErrInvalid, at, why)
		}
		seen[s.Name] = true
		for _, f := range fns {
			if v, ok := viewConfig(f)[s.Name]; ok && settingKind(v) != s.Kind {
				return fmt.Errorf("%w: %s is a %s in settings.ts and a %s in the view %s", ErrInvalid, at, s.Kind, settingKind(v), f.Name)
			}
		}
	}
	for _, h := range meta.declared().Hooks {
		for _, name := range h.Settings() {
			if !seen[name] {
				return fmt.Errorf("%w: tasks.ts takes the setting %s, which settings.ts does not have", ErrInvalid, truncate(name, 40))
			}
		}
	}
	return nil
}

func settingFits(kind string, v any) string {
	text := func(s string) bool {
		return utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxSettingText && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' })
	}
	if kind == SettingOther {
		return "cannot be edited here"
	}
	if got := settingKind(v); got != kind {
		return "is a " + kind + ", not a " + got
	}
	switch x := v.(type) {
	case string:
		if !text(x) {
			return fmt.Sprintf("takes at most %d plain characters", maxSettingText)
		}
		if sketch.SecretValue(x) {
			return "is no place for a secret; keep it in Stash"
		}
	case float64:
		if math.IsNaN(x) || math.Abs(x) > 1e15 {
			return "is too large"
		}
	case []any:
		if len(x) > maxSettingItems || slices.ContainsFunc(x, func(e any) bool {
			s, _ := e.(string)
			return !text(s) || strings.TrimSpace(s) == "" || sketch.SecretValue(s)
		}) {
			return fmt.Sprintf("takes at most %d entries of at most %d characters", maxSettingItems, maxSettingText)
		}
	}
	return ""
}

func settingEmpty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	}
	return false
}

// settingValues is what the owner set for a skill, by name.
func (s *Service) settingValues(ctx context.Context, slug string) (map[string]any, error) {
	rows, err := s.q.SkillSettingList(ctx, slug)
	if err != nil {
		return nil, ErrStorage
	}
	out := map[string]any{}
	for _, r := range rows {
		var v any
		if r.GoneAt == 0 && json.Unmarshal([]byte(r.Value), &v) == nil {
			out[r.Name] = v
		}
	}
	return out, nil
}

func (s *Service) settingsOf(ctx context.Context, slug string, meta Meta, fns []Function) ([]SkillSetting, error) {
	set, err := s.settingValues(ctx, slug)
	if err != nil {
		return nil, err
	}
	out := settingsIn(meta, specsOf(fns))
	for i := range out {
		if v, ok := set[out[i].Name]; ok && settingFits(out[i].Kind, v) == "" {
			out[i].Value, out[i].Changed = v, true
		}
	}
	return out, nil
}

func specsOf(fns []Function) []scripthost.FnSpec {
	out := make([]scripthost.FnSpec, len(fns))
	for i, f := range fns {
		out[i] = f.FnSpec
	}
	return out
}

// Settings lists what the owner can set for a skill, with the values in force.
func (s *Service) Settings(ctx context.Context, slug string) ([]SkillSetting, error) {
	sk, err := s.Get(ctx, slug)
	if err != nil {
		return nil, err
	}
	return s.settingsOf(ctx, slug, sk.Meta, sk.Functions)
}

// SetSettings stores values over the defaults; nil takes one back to its default. Neither the code nor its approval changes.
func (s *Service) SetSettings(ctx context.Context, slug string, values map[string]any) error {
	if err := s.setSettings(ctx, slug, values); err != nil {
		return err
	}
	s.codeMoved(slug)
	s.declaredChanged(ctx)
	return nil
}

func (s *Service) setSettings(ctx context.Context, slug string, values map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sk, err := s.Get(ctx, slug)
	if err != nil {
		return err
	}
	all, err := s.settingsOf(ctx, slug, sk.Meta, sk.Functions)
	if err != nil {
		return err
	}
	next := map[string]any{}
	for _, x := range all {
		next[x.Name] = x.Value
	}
	names := slices.Sorted(maps.Keys(values))
	for _, name := range names {
		i := slices.IndexFunc(all, func(x SkillSetting) bool { return x.Name == name })
		if i < 0 {
			return fmt.Errorf("%w: the skill has no setting %s", ErrInvalid, truncate(name, 40))
		}
		if values[name] == nil {
			next[name] = all[i].Default
			continue
		}
		if why := settingFits(all[i].Kind, values[name]); why != "" {
			return fmt.Errorf("%w: %s %s", ErrInvalid, name, why)
		}
		next[name] = values[name]
	}
	was, err := s.inForce(ctx, slug)
	if err != nil {
		return err
	}
	for _, h := range slices.Concat(was.Hooks, sk.Meta.declared().Hooks) {
		if !slices.ContainsFunc(h.Settings(), func(n string) bool { return slices.Contains(names, n) }) {
			continue
		}
		if h = h.With(textsOf(next)); h.Waits() {
			continue
		}
		if _, err := h.Valid(); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrInvalid, strings.Join(h.Settings(), ", "), err)
		}
	}
	for _, name := range names {
		if values[name] == nil {
			_, err = s.q.SkillSettingDelete(ctx, db.SkillSettingDeleteParams{Slug: slug, Name: name})
		} else {
			raw, _ := json.Marshal(values[name])
			err = s.q.SkillSettingPut(ctx, db.SkillSettingPutParams{Slug: slug, Name: name, Value: string(raw)})
		}
		if err != nil {
			return ErrStorage
		}
	}
	return nil
}

// textsOf reads settings as a hook takes them: a text is one entry, and an empty one is none.
func textsOf(values map[string]any) func(string) []string {
	return func(name string) []string {
		switch x := values[name].(type) {
		case string:
			if !settingEmpty(x) {
				return []string{strings.TrimSpace(x)}
			}
		case []any:
			var out []string
			for _, e := range x {
				if t, ok := e.(string); ok && !settingEmpty(t) {
					out = append(out, strings.TrimSpace(t))
				}
			}
			return out
		}
		return nil
	}
}

// withSettings puts the values of settings into the hooks that take them.
func (s *Service) withSettings(ctx context.Context, all map[string]declare.Declared) (map[string]declare.Declared, error) {
	for slug, d := range all {
		if !slices.ContainsFunc(d.Hooks, func(h declare.DeclaredHook) bool { return len(h.Settings()) > 0 }) {
			continue
		}
		values := map[string]any{}
		if sk, err := s.Get(ctx, slug); err == nil {
			list, err := s.settingsOf(ctx, slug, sk.Meta, sk.Functions)
			if err != nil {
				return nil, err
			}
			for _, x := range list {
				values[x.Name] = x.Value
			}
		}
		d.Hooks = slices.Clone(d.Hooks)
		for i, h := range d.Hooks {
			d.Hooks[i] = h.With(textsOf(values))
		}
		all[slug] = d
	}
	return all, nil
}

// sweepSettings marks the values of settings the code no longer has, takes back those it has again and forgets old ones.
func (s *Service) sweepSettings(ctx context.Context, slug string, meta Meta, fns []scripthost.FnSpec) error {
	rows, err := s.q.SkillSettingList(ctx, slug)
	if err != nil {
		return ErrStorage
	}
	now, all := s.now().Unix(), settingsIn(meta, fns)
	for _, r := range rows {
		has := slices.ContainsFunc(all, func(x SkillSetting) bool { return x.Name == r.Name })
		switch {
		case !has && r.GoneAt == 0:
			_, err = s.q.SkillSettingGone(ctx, db.SkillSettingGoneParams{Now: now, Slug: slug, Name: r.Name})
		case has && r.GoneAt > 0:
			_, err = s.q.SkillSettingBack(ctx, db.SkillSettingBackParams{Slug: slug, Name: r.Name})
		}
		if err != nil {
			return ErrStorage
		}
	}
	if _, err := s.q.SkillSettingsPrune(ctx, now-int64(settingKept.Seconds())); err != nil {
		return ErrStorage
	}
	return nil
}

func (s *Service) settingsModule(slug string) scripthost.Module {
	return scripthost.Module{"get": {Call: func(ctx context.Context, a []any) (any, error) {
		name, err := str(a, 0)
		if err != nil {
			return nil, err
		}
		set, err := s.settingValues(ctx, slug)
		return set[name], err
	}}}
}
