package run

import (
	"path"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Part is one folder that goes over when an app moves: its own one, or a shared one with all that is in it.
type Part struct {
	Shared bool
	// Path is a name among the shared folders, empty for the app's own.
	Path string
	// Deep are the folders of databases in it. All of it is ".".
	Deep []string
	// Made is how many names it has when Prepare just made it.
	Made int64
}

var databases = []string{"postgres", "postgis", "pgvector", "timescale", "mariadb", "mysql", "percona", "mongo", "redis", "valkey", "influxdb", "clickhouse", "couchdb", "cassandra", "etcd", "elasticsearch", "opensearch"}

func isDatabase(p spec.Plan, s spec.Service) bool {
	name := strings.ToLower(path.Base(s.Image.Source))
	return slices.ContainsFunc(databases, func(d string) bool { return strings.Contains(name, d) }) ||
		slices.ContainsFunc(p.Copies.Databases, func(d spec.Database) bool { return d.Service == s.Name })
}

// Parts are the same on both sides of a move, since both have the plan.
func Parts(p spec.Plan) []Part {
	out, shared := []Part{}, []string{}
	for _, f := range p.Folders {
		if f.Kind == spec.Shared {
			shared = append(shared, f.Name)
		} else if len(out) == 0 {
			out = append(out, Part{})
		}
	}
	slices.Sort(shared)
	for _, name := range shared {
		if !slices.ContainsFunc(out, func(x Part) bool { return x.Shared && within(name, x.Path) }) {
			out = append(out, Part{Shared: true, Path: name})
		}
	}
	for i := range out {
		names := map[string]bool{".": true}
		for _, f := range p.Folders {
			if (f.Kind == spec.Shared) == out[i].Shared && (!out[i].Shared || within(f.Name, out[i].Path)) {
				for n := f.Name; n != "." && n != "/" && n != out[i].Path; n = path.Dir(n) {
					names[n] = true
				}
			}
		}
		out[i].Made = int64(len(names))
	}
	for i := range out {
		x := &out[i]
		x.Deep = []string{}
		for _, s := range p.Services {
			if !isDatabase(p, s) {
				continue
			}
			for _, m := range s.Mounts {
				name := m.Name
				if x.Shared {
					name = "."
					if m.Name != x.Path {
						name = strings.TrimPrefix(m.Name, x.Path+"/")
					}
				}
				if (m.Kind == spec.FromShared) == x.Shared && (m.Kind == spec.FromShared || m.Kind == spec.FromOwn) &&
					(!x.Shared || within(m.Name, x.Path)) && !slices.Contains(x.Deep, name) {
					x.Deep = append(x.Deep, name)
				}
			}
		}
	}
	return out
}

func within(x, y string) bool { return y == "." || x == y || strings.HasPrefix(x, y+"/") }
