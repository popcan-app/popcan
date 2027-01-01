package podman

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// kind is a database with the words for the shell of its own image. Nothing in them comes from outside: what they need
// they read from the settings of their container.
type kind struct {
	// folders are where it keeps its open files.
	folders           []string
	dump, load, ready string
	env               map[string]string
}

const (
	dumpAt = "/popcan-dump"
	filled = "/docker-entrypoint-initdb.d"

	postgresUser = `u="${POSTGRES_USER:-}"; [ -z "${POSTGRES_USER_FILE:-}" ] || u="$(cat "$POSTGRES_USER_FILE")"; u="${u:-postgres}"
p="${POSTGRES_PASSWORD:-}"; [ -z "${POSTGRES_PASSWORD_FILE:-}" ] || p="$(cat "$POSTGRES_PASSWORD_FILE")"; export PGPASSWORD="$p"
`
	mariaUser = `v() { eval "x=\${MARIADB_$1:-\${MYSQL_$1:-}}; f=\${MARIADB_$1_FILE:-\${MYSQL_$1_FILE:-}}"; if [ -n "$f" ]; then cat "$f"; else printf %s "$x"; fi; }
r="$(v ROOT_PASSWORD)"; d="$(v DATABASE)"
if [ -n "$r" ]; then u=root; export MYSQL_PWD="$r"; else u="$(v USER)"; MYSQL_PWD="$(v PASSWORD)"; export MYSQL_PWD; fi
tool() { command -v "mariadb${1:+-$1}" 2>/dev/null || command -v "mysql$1"; }
`
	mongoUser = `v() { eval "x=\${MONGO_INITDB_ROOT_$1:-}; f=\${MONGO_INITDB_ROOT_$1_FILE:-}"; if [ -n "$f" ]; then cat "$f"; else printf %s "$x"; fi; }
u="$(v USERNAME)"; p="$(v PASSWORD)"
[ -z "$u" ] || set -- --username "$u" --password "$p" --authenticationDatabase admin
`
	// first is true once the entry point is done: until then the first process is the shell that sets the database up.
	first = `case "$(cat /proc/1/comm)" in postgres|mariadbd|mysqld|mongod) ;; *) exit 1;; esac
`
)

var maria = kind{
	folders: []string{"/var/lib/mysql"},
	dump: `set -eu
` + mariaUser + `if [ "$u" = root ]; then set -- --all-databases --events; else [ -n "$d" ]; set -- --no-tablespaces --databases "$d"; fi
exec "$(tool dump)" -u "$u" --single-transaction --quick --routines --triggers "$@"
`,
	load: `set -eu
` + mariaUser + `"$(tool '')" -u "$u" <"$DUMP"
`,
	ready: `set -eu
` + first + mariaUser + `exec "$(tool admin)" -u "$u" ping
`,
}

var kinds = map[string]kind{
	"postgres": {
		folders: []string{"/var/lib/postgresql"},
		dump: `set -eu
` + postgresUser + `exec pg_dumpall -U "$u" --database=postgres
`,
		// The user who loads is there already. An empty search path keeps some extensions from finding their own types.
		load: `set -eu
` + postgresUser + `q="$(printf %s "$u" | sed 's/[][\.*^$/]/\\&/g')"
sed -e "/^CREATE ROLE \"\{0,1\}$q\"\{0,1\};\$/d" -e "s/^SELECT pg_catalog.set_config('search_path', '', false);\$/SELECT pg_catalog.set_config('search_path', 'public, pg_catalog', true);/" "$DUMP" |
	psql -X -q -v ON_ERROR_STOP=1 -U "$u" -d postgres >/dev/null
`,
		ready: `set -eu
` + first + postgresUser + `exec psql -X -U "$u" -d postgres -c 'select 1'
`,
		env: map[string]string{"POSTGRES_DB": "postgres"},
	},
	"mariadb": maria,
	"mysql": {
		folders: maria.folders, load: maria.load, ready: maria.ready,
		dump: strings.Replace(maria.dump, "--single-transaction", "--set-gtid-purged=OFF --single-transaction", 1),
	},
	"mongo": {
		folders: []string{"/data/db"},
		dump: `set -eu
` + mongoUser + `exec mongodump --quiet --archive "$@"
`,
		load: `set -eu
` + mongoUser + `exec mongorestore --quiet --archive="$DUMP" "$@"
`,
		ready: `set -eu
` + first + mongoUser + `s="$(command -v mongosh || command -v mongo)"; exec "$s" --quiet "$@" --eval 'db.runCommand({ping: 1}).ok' admin
`,
	},
}

// folder is the app's own folder with the open files of the database, empty when they lie somewhere else.
func (k kind) folder(v spec.Service) string {
	for _, m := range v.Mounts {
		for _, f := range k.folders {
			if m.Kind == spec.FromOwn && !m.ReadOnly && m.Name != "." && (m.Target == f || strings.HasPrefix(m.Target, f+"/")) {
				return m.Name
			}
		}
	}
	return ""
}

// load starts the database alone, without a network and on the new folders, and lets it read its dump.
func (r *Runtime) load(ctx context.Context, g ground, p spec.Plan, x record, to string, d saved) error {
	v, ok := p.Service(d.Service)
	k, known := kinds[d.Kind]
	if !ok || !known || k.folder(v) != d.Folder {
		return run.ErrDatabase
	}
	if _, err := r.work(ctx, g, folders.Job{Plain: []string{to + "/copy/" + d.Service + ".dump"}}, nil, nil); err != nil {
		return err
	}
	image, err := r.image(ctx, v.Image)
	if err != nil {
		return err
	}
	from := named(p.App, x.NextMark, v.Name)
	n := 0
	c := r.service(g, run.Slot{Plan: p}, x.NextMark, v, image, func(string) string {
		n++
		return numbered(from, n)
	})
	var there struct{ Config struct{ Entrypoint []string } }
	if err := r.e.Do(ctx, http.MethodGet, "/containers/"+url.PathEscape(from)+"/json", nil, nil, &there); err != nil {
		return r.mapErr("load", err)
	}
	c.Entrypoint = there.Config.Entrypoint
	c.Name = "popcan-load-" + rand.Text()
	c.Labels = map[string]string{labelRole: roleCopy, labelBoot: r.boot}
	c.NetNS, c.Networks, c.Hosts, c.Hostname, c.Health, c.Init = &namespace{Mode: "none"}, nil, nil, "", nil, false
	c.Grace = loadGrace
	if m := &c.Limits.Memory; m.Limit < loadMemory {
		m.Limit, m.Swap = loadMemory, loadMemory
	}
	for name, value := range k.env {
		c.Env[name] = value
		delete(c.SecretEnv, name)
	}
	data := g.data("")
	mounts := []mount{
		bind(data+to+"/copy/"+d.Service+".dump", dumpAt, true),
		{Destination: filled, Type: "tmpfs", Source: "tmpfs", Options: []string{"ro", "nosuid", "nodev", "mode=0755", "notmpcopyup"}},
	}
	for _, m := range c.Mounts {
		own, ok := strings.CutPrefix(m.Source, data+p.App)
		if !ok && m.Type == "bind" && !strings.HasPrefix(m.Source, r.c.Folders+"/"+ownStore+"/") || strings.HasPrefix(m.Destination, filled) {
			continue
		}
		if ok {
			m.Source = data + to + "/app" + own
		}
		mounts = append(mounts, m)
	}
	c.Mounts = mounts
	secrets := c.Secrets[:0]
	for _, s := range c.Secrets {
		if !strings.HasPrefix(s.Target, filled) {
			secrets = append(secrets, s)
		}
	}
	c.Secrets = secrets
	defer r.dropLater(ctx, c.Name)
	if err := r.create(ctx, c); err != nil {
		return err
	}
	if err := r.act(ctx, c.Name, "start", nil); err != nil {
		return err
	}
	if err := r.awaken(ctx, c.Name, k); err != nil {
		return err
	}
	if err := r.exec(ctx, c.Name, "DUMP="+dumpAt+"\n"+k.load, io.Discard); err != nil {
		return err
	}
	return r.act(ctx, c.Name, "stop", url.Values{"timeout": {"120"}})
}

func (r *Runtime) awaken(ctx context.Context, name string, k kind) error {
	end := time.Now().Add(loadWait)
	for {
		err := r.ask(ctx, name, k.ready, io.Discard)
		if err == nil || !errors.Is(err, run.ErrDatabase) {
			return err
		}
		if time.Now().After(end) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
