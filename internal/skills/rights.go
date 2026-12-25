package skills

import (
	"context"
	"errors"
	"slices"
)

// SkillRight is one thing a skill may do or reach.
type SkillRight struct {
	Name  string `json:"name" doc:"A need such as net or calendar.read, or host:<name> or app:<package>"`
	Skill string `json:"skill"`
}

func rightsOf(needs []string, hosts, apps []string) []string {
	out := slices.Clone(needs)
	for _, h := range hosts {
		out = append(out, "host:"+h)
	}
	for _, a := range apps {
		out = append(out, "app:"+a)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func appsOf(m Meta) []string {
	if m.App == "" {
		return m.Apps
	}
	return append([]string{m.App}, m.Apps...)
}

// rights tells what a change asks for apart: what the owner has not approved yet, and what they have.
func (s *Service) rights(ctx context.Context, mods []landedModule) (added, kept []SkillRight, err error) {
	added, kept = []SkillRight{}, []SkillRight{}
	for _, m := range mods {
		needs := slices.Clone(m.meta.Needs)
		for _, f := range m.fns {
			needs = append(needs, f.Needs...)
		}
		var given []string
		if len(m.approvals) > 0 {
			sk, err := s.Get(ctx, m.Slug)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return nil, nil, err
			}
			has, hosts, apps := []string{}, []string{}, []string{}
			// Without a function approved as it is now, the owner has not looked at what the skill declares today.
			if slices.ContainsFunc(sk.Functions, func(f Function) bool { return f.Status == StatusApproved }) {
				has, apps = append(has, sk.Meta.Needs...), appsOf(sk.Meta)
			}
			for _, f := range sk.Functions {
				has = append(has, f.ApprovedNeeds...)
			}
			for _, a := range m.approvals {
				hosts = append(hosts, decodeList(a.Hosts)...)
			}
			given = rightsOf(has, hosts, apps)
		}
		for _, r := range rightsOf(needs, m.meta.Hosts, appsOf(m.meta)) {
			if slices.Contains(given, r) {
				kept = append(kept, SkillRight{Name: r, Skill: m.Slug})
			} else {
				added = append(added, SkillRight{Name: r, Skill: m.Slug})
			}
		}
	}
	return added, kept, nil
}
