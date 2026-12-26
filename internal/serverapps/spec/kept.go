package spec

import (
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"
)

// KeptDir holds, below the folder of an app, one folder for each place that an image declares as a volume and the file
// does not name. No folder of a file has this name.
const KeptDir = ".popcan"

// maxKept is the longest name of such a folder that every file system takes.
const maxKept = 240

// KeptName is the folder of a place. The name leads back to it, so a folder that came from elsewhere needs no list.
func KeptName(service, target string) string {
	return KeptDir + "/" + service + "/" + url.PathEscape(strings.TrimPrefix(target, "/"))
}

// KeptPlace is the way back from KeptName.
func KeptPlace(name string) (service, target string, ok bool) {
	parts := strings.Split(name, "/")
	if len(parts) != 3 || parts[0] != KeptDir || !serviceForm.MatchString(parts[1]) {
		return "", "", false
	}
	target, err := url.PathUnescape(parts[2])
	target = "/" + target
	return parts[1], target, err == nil && mountable(target) && KeptName(parts[1], target) == name
}

// Keeps are the declared places that need a folder: not one the file mounts something on, nor one below a folder of the
// file that is written to, since what lies there is kept with that folder.
func (s Service) Keeps(declared []string) []string {
	out := []string{}
	for _, d := range declared {
		at := path.Clean(d)
		if !mountable(at) || len(url.PathEscape(at)) > maxKept || slices.Contains(out, at) {
			continue
		}
		over := Mount{Kind: FromMemory}
		for _, m := range s.Mounts {
			if (at == m.Target || strings.HasPrefix(at, m.Target+"/")) && len(m.Target) > len(over.Target) {
				over = m
			}
		}
		if at == over.Target || (over.Kind == FromOwn || over.Kind == FromShared) && !over.ReadOnly {
			continue
		}
		out = append(out, at)
	}
	slices.Sort(out)
	return out
}

// Keeping is the plan with a folder at each of these places, by the names of the services.
func (p Plan) Keeping(places map[string][]string) Plan {
	p.Services, p.Folders = slices.Clone(p.Services), slices.Clone(p.Folders)
	for _, name := range slices.Sorted(maps.Keys(places)) {
		i := slices.IndexFunc(p.Services, func(s Service) bool { return s.Name == name })
		if i < 0 {
			continue
		}
		s := &p.Services[i]
		s.Mounts = slices.Clone(s.Mounts)
		for _, at := range s.Keeps(places[name]) {
			folder := KeptName(name, at)
			s.Mounts = append(s.Mounts, Mount{Kind: FromOwn, Name: folder, Target: at})
			p.Folders = append(p.Folders, Folder{Kind: Own, Name: folder, User: s.User, From: name})
		}
		slices.SortStableFunc(s.Mounts, func(a, b Mount) int { return strings.Compare(a.Target, b.Target) })
	}
	return p
}

// Kept are the places a plan has from Keeping.
func (p Plan) Kept() map[string][]string {
	var out map[string][]string
	for _, s := range p.Services {
		for _, m := range s.Mounts {
			if _, at, ok := KeptPlace(m.Name); ok && m.Kind == FromOwn {
				if out == nil {
					out = map[string][]string{}
				}
				out[s.Name] = append(out[s.Name], at)
			}
		}
	}
	return out
}
