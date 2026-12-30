package skills

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/scripthost"
)

// Declared is what Settings would answer for the skills of files, by their paths in the workspace, once they are on main.
func (s *Service) Declared(ctx context.Context, files map[string]string) (map[string][]SkillSetting, error) {
	all, _ := packModules(files)
	out := map[string][]SkillSetting{}
	for m, own := range all {
		meta, fns, err := s.Check(ctx, own)
		if errors.Is(err, scripthost.ErrUnavailable) || ctx.Err() != nil {
			return nil, errors.Join(err, ctx.Err())
		}
		if err != nil {
			continue
		}
		values, err := s.settingValues(ctx, m.Slug)
		if err != nil {
			return nil, err
		}
		list := settingsIn(meta, fns)
		for i := range list {
			if v, ok := values[list[i].Name]; ok && settingFits(list[i].Kind, v) == "" {
				list[i].Value, list[i].Changed = v, true
			}
		}
		if len(list) > 0 {
			out[m.Slug] = list
		}
	}
	return out, nil
}
