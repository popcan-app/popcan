package admin

import (
	"context"
	"runtime/debug"
	"slices"
	"strings"
)

const maxModules = 500

type AdminModule struct {
	Path    string `json:"path"`
	Version string `json:"version"`
}

type AdminLicences struct {
	License string        `json:"license"`
	Modules []AdminModule `json:"modules"`
}

type Forgotten struct {
	Chats     int   `json:"chats"`
	Stores    int   `json:"stores"`
	Artifacts int64 `json:"artifacts"`
}

func Licences(read func() (*debug.BuildInfo, bool)) AdminLicences {
	out := AdminLicences{License: "PolyForm Shield License 1.0.0", Modules: []AdminModule{}}
	bi, ok := read()
	if !ok {
		return out
	}
	for _, d := range bi.Deps {
		if len(out.Modules) == maxModules {
			break
		}
		m := d
		if d.Replace != nil {
			m = d.Replace
		}
		out.Modules = append(out.Modules, AdminModule{Path: m.Path, Version: m.Version})
	}
	slices.SortFunc(out.Modules, func(a, b AdminModule) int { return strings.Compare(a.Path, b.Path) })
	return out
}

func (s *Service) Licences() AdminLicences { return Licences(debug.ReadBuildInfo) }

func (s *Service) ForgetAgents(ctx context.Context) (Forgotten, error) {
	if s.forget == nil {
		return Forgotten{}, nil
	}
	return s.forget(ctx)
}
