//go:build network

package compose

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	catalogue = "https://raw.githubusercontent.com/IceWhaleTech/CasaOS-AppStore/330930fffbbf3c9b7f066e8ed1bf100d44f51bb8/Apps/"

	catalogueFiles   = 183
	leastAccepted    = 132
	leastAskNothing  = 98
	leastWithAPage   = 127
	leastWithAnImage = 132
	withWords        = 45
)

var (
	ownAddresses = []string{
		"Blinko NEXTAUTH_URL", "Blinko NEXT_PUBLIC_BASE_URL", "Docmost APP_URL", "Karakeep NEXTAUTH_URL",
		"LibreChat DOMAIN_CLIENT", "LibreChat DOMAIN_SERVER", "Linkwarden NEXTAUTH_URL", "Nametag NEXTAUTH_URL",
		"Teable PUBLIC_ORIGIN", "Wallabag SYMFONY__ENV__DOMAIN_NAME",
	}
	samples = []string{
		"2FAuth APP_KEY", "ArchiveBox SEARCH_BACKEND_PASSWORD", "BeaverHabitTracker TRUSTED_LOCAL_EMAIL", "ConvertX JWT_SECRET",
		"HFS HFS_INITIAL_ADMIN_PASSWORD", "Karakeep MEILI_MASTER_KEY", "Karakeep NEXTAUTH_SECRET", "Monica APP_KEY", "PdfDing SECRET_KEY",
	}
)

func fetchCatalogue(t *testing.T) map[string][]byte {
	t.Helper()
	list, err := os.ReadFile("testdata/catalogue.txt")
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(strings.TrimSpace(string(list)), "\n")
	bodies := make([][]byte, len(rows))
	group, ctx := errgroup.WithContext(t.Context())
	group.SetLimit(8)
	for i, row := range rows {
		sum, app, _ := strings.Cut(row, " ")
		group.Go(func() error {
			b, err := fetch(ctx, catalogue+url.PathEscape(app)+"/docker-compose.yml")
			if err != nil {
				return fmt.Errorf("%s: %w", app, err)
			}
			if got := sha256.Sum256(b); hex.EncodeToString(got[:]) != sum {
				return fmt.Errorf("%s: another file than the one that was counted", app)
			}
			bodies[i] = b
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for i, row := range rows {
		_, app, _ := strings.Cut(row, " ")
		out[app] = bodies[i]
	}
	return out
}

func fetch(ctx context.Context, address string) ([]byte, error) {
	var last error
	for try := range 5 {
		if try > 0 {
			select {
			case <-ctx.Done():
				return nil, errors.Join(ctx.Err(), last)
			case <-time.After(time.Second << try):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, err
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			last = err
			continue
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, MaxFile+1))
		_ = res.Body.Close()
		if err == nil && res.StatusCode == http.StatusOK {
			return b, nil
		}
		if last = err; err == nil {
			last = fmt.Errorf("status %d", res.StatusCode)
		}
	}
	return nil, last
}

func TestTheRealCatalogueIsRead(t *testing.T) {
	files := fetchCatalogue(t)
	if len(files) != catalogueFiles {
		t.Fatalf("%d files", len(files))
	}
	reasons := map[spec.Code]map[string]bool{}
	accepted := map[string]spec.Plan{}
	asking := map[string][]string{}
	quiet, pages, icons, words := 0, 0, 0, 0
	found := map[spec.Code]map[string]bool{spec.AddressHere: {}, spec.SampleValue: {}, spec.Placeholder: {}}
	for _, app := range slices.Sorted(maps.Keys(files)) {
		plan, lines := Read(Files{Compose: files[app]}, berlin)
		if names := spec.Unanswered(lines); len(names) > 0 {
			asking[app] = names
			plan, lines = Read(Files{Compose: files[app]}, answering(names))
		}
		for _, code := range codes(lines) {
			if reasons[code] == nil {
				reasons[code] = map[string]bool{}
			}
			reasons[code][app] = true
		}
		if spec.Blocked(lines) {
			continue
		}
		sound(t, plan)
		for _, l := range lines {
			if found[l.Code] != nil {
				found[l.Code][app+" "+l.Detail] = true
			}
		}
		if Tips(files[app]) != "" {
			words++
		}
		accepted[app] = plan
		if len(plan.Wishes()) == 0 {
			quiet++
		}
		if plan.Web != nil {
			pages++
		}
		if plan.Icon != "" && plan.Title != "" {
			icons++
		}
	}
	for _, code := range slices.Sorted(maps.Keys(reasons)) {
		t.Logf("%-18s %2d %s", code, len(reasons[code]), strings.Join(slices.Sorted(maps.Keys(reasons[code])), " "))
	}
	t.Logf("accepted %d of %d, %d without a wish, %d with a page, %d with title and icon, %d after an answer", len(accepted), len(files), quiet, pages, icons, len(asking))
	if len(accepted) < leastAccepted || quiet < leastAskNothing || pages < leastWithAPage || icons < leastWithAnImage {
		t.Error("the reader takes less of the catalogue than before")
	}
	for code, want := range map[spec.Code][]string{
		spec.AddressHere: ownAddresses, spec.SampleValue: samples, spec.Placeholder: nil,
	} {
		if got := slices.Sorted(maps.Keys(found[code])); !slices.Equal(got, want) {
			t.Errorf("%s: %q", code, got)
		}
	}
	if words != withWords || len(accepted) != leastAccepted {
		t.Errorf("%d files with words, %d accepted", words, len(accepted))
	}
	for app, over := range map[string]string{
		"Maybe":  "x-popcan: { version: 1, secrets: { OPENAI_ACCESS_TOKEN: { ask: Key } } }",
		"Sure":   "x-popcan: { version: 1, secrets: { OPENAI_ACCESS_TOKEN: { ask: Key } } }",
		"WebDav": "services: { webdav: { volumes: ['/DATA/Media:/media'] } }",
	} {
		if _, lines := Read(Files{Compose: files[app], Override: []byte(over)}, berlin); spec.Blocked(lines) || len(spec.Unanswered(lines)) > 0 {
			t.Errorf("%s with the owner's change: %v", app, codes(lines))
		}
	}
	t.Run("as docker compose reads it", func(t *testing.T) { compare(t, files, accepted, asking) })
}

type composed struct {
	Services map[string]struct {
		Image       string
		Command     []string
		Entrypoint  []string
		Environment map[string]*string
		User        string
		Restart     string
		Ports       []struct {
			Target   int
			Protocol string
		}
		Volumes []struct {
			Target   string
			ReadOnly bool `json:"read_only"`
		}
		DependsOn map[string]struct {
			Condition string
		} `json:"depends_on"`
		Healthcheck *struct {
			Test []string
		}
	}
}

func compare(t *testing.T, files map[string][]byte, accepted map[string]spec.Plan, asking map[string][]string) {
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("no docker compose here")
	}
	dir := t.TempDir()
	group, ctx := errgroup.WithContext(t.Context())
	group.SetLimit(4)
	for app, plan := range accepted {
		group.Go(func() error {
			path := filepath.Join(dir, plan.App+".yaml")
			if err := os.WriteFile(path, files[app], 0o600); err != nil {
				return err
			}
			cmd := exec.CommandContext(ctx, docker, "compose", "-f", path, "config", "--format", "json") //nolint:gosec // the test's own file
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "AppID=" + plan.App, "TZ=" + berlin.TZ, "PUID=1000", "PGID=1000"}
			for _, name := range asking[app] {
				cmd.Env = append(cmd.Env, name+"="+answering(asking[app]).Answers[name])
			}
			var said bytes.Buffer
			cmd.Stderr = &said
			out, err := cmd.Output()
			if err != nil {
				return fmt.Errorf("%s: %w: %s", app, err, said.String())
			}
			var c composed
			if err := json.Unmarshal(out, &c); err != nil {
				return fmt.Errorf("%s: %w", app, err)
			}
			for _, difference := range differences(plan, c) {
				t.Errorf("%s: %s", app, difference)
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		t.Fatal(err)
	}
}

func differences(p spec.Plan, c composed) (out []string) {
	say := func(service, what string, ours, theirs any) {
		if a, b := fmt.Sprint(ours), fmt.Sprint(theirs); a != b {
			out = append(out, fmt.Sprintf("%s: %s: %s, docker compose has %s", service, what, a, b))
		}
	}
	plain := func(in []spec.Text) []string {
		var out []string
		for _, t := range in {
			out = append(out, t.String())
		}
		return out
	}
	theirs := func(in []string) []string {
		var out []string
		for _, s := range in {
			out = append(out, strings.ReplaceAll(s, "$$", "$"))
		}
		return out
	}
	say("", "services", len(p.Services), len(c.Services))
	for _, s := range p.Services {
		o := c.Services[s.Name]
		image, _ := imageOf(o.Image)
		say(s.Name, "image", s.Image, image)
		say(s.Name, "command", plain(s.Command), theirs(o.Command))
		say(s.Name, "entrypoint", plain(s.Entrypoint), theirs(o.Entrypoint))
		say(s.Name, "user", s.User, o.User)
		env, other := map[string]string{}, map[string]string{}
		for _, v := range s.Env {
			if (spec.Plan{Services: []spec.Service{{Env: []spec.Var{v}}}}).HoldsAddress() {
				continue
			}
			env[v.Name] = v.Value.String()
		}
		for name, v := range o.Environment {
			if v != nil {
				other[name] = strings.ReplaceAll(*v, "$$", "$")
			}
		}
		for name := range other {
			if _, ok := env[name]; !ok && slices.ContainsFunc(s.Env, func(v spec.Var) bool { return v.Name == name }) {
				delete(other, name)
			}
		}
		if _, ok := other["TZ"]; !ok {
			delete(env, "TZ")
		}
		say(s.Name, "environment", env, other)
		var mounts, others []string
		for _, m := range s.Mounts {
			mounts = append(mounts, fmt.Sprint(m.Target, m.ReadOnly))
		}
		for _, m := range o.Volumes {
			if m.Target != "/etc/localtime" && m.Target != "/etc/timezone" {
				others = append(others, fmt.Sprint(trimmed(m.Target), m.ReadOnly))
			}
		}
		mounts = slices.DeleteFunc(mounts, func(m string) bool { return !slices.Contains(others, m) && extra(s, m) })
		slices.Sort(mounts)
		slices.Sort(others)
		say(s.Name, "mounts", mounts, others)
		needs, waits := map[string]string{}, map[string]string{}
		for _, n := range s.Needs {
			needs[n.Service] = "service_" + string(n.Until)
		}
		for name, n := range o.DependsOn {
			waits[name] = strings.TrimSuffix(n.Condition, "_successfully")
		}
		say(s.Name, "needs", needs, waits)
		ports := map[string]bool{}
		for _, q := range s.Ports {
			for n := q.First; n <= q.Last; n++ {
				ports[fmt.Sprint(n, q.Protocol)] = true
			}
		}
		for _, q := range o.Ports {
			if !ports[fmt.Sprint(q.Target, strings.ToLower(q.Protocol))] {
				say(s.Name, "port", "none", q.Target)
			}
		}
		if s.Health != nil && o.Healthcheck != nil {
			say(s.Name, "health", plain(s.Health.Test), theirs(o.Healthcheck.Test))
		}
	}
	return out
}

func extra(s spec.Service, shown string) bool {
	return slices.ContainsFunc(s.Mounts, func(m spec.Mount) bool {
		return (m.Kind == spec.FromConfig || m.Kind == spec.FromMemory) && fmt.Sprint(m.Target, m.ReadOnly) == shown
	})
}
