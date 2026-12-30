package app

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/scripthost"
)

type oneSource struct {
	pack  packfile.Pack
	taken []packfile.Withdrawal
}

func (o *oneSource) List(context.Context) ([]sources.Source, error) {
	return []sources.Source{{ID: "src_a", Name: "Friends"}}, nil
}

func (o *oneSource) Packs(context.Context) ([]sources.Listed, error) {
	return []sources.Listed{{Source: "src_a", Header: o.pack.Header, Digest: o.pack.Digest}}, nil
}

func (o *oneSource) Pack(context.Context, string, string) (packfile.Pack, error) { return o.pack, nil }

func (o *oneSource) Withdrawn(context.Context, string) ([]packfile.Withdrawal, error) {
	return o.taken, nil
}

func (o *oneSource) Look(context.Context, string) (sources.Source, error) {
	return sources.Source{}, nil
}

const leaf = "com-greenleaf-example"

func (o *oneSource) offers(t *testing.T, version int, change map[string]string) {
	t.Helper()
	root := filepath.Join("..", "packs", "packfile", "testdata", "example", "packs", leaf)
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.Contains(p, "/takes/") {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		files[filepath.ToSlash(rel)], err = os.ReadFile(p)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	w := "files/apps/com.greenleaf.example/widgets.tsx"
	files[w] = []byte(strings.NewReplacer("import { Face }", "import { Face, Widget }", "<Face ", "<Widget title=\"Promos\"><Face ", " />,", " /></Widget>,").Replace(string(files[w])))
	for p, text := range change {
		files["files/apps/com.greenleaf.example/"+p] = []byte(text)
	}
	o.pack = packfile.Pack{Files: files, Digest: packfile.Digest(files), ID: leaf, Format: 1, Version: version, Name: "Greenleaf promos", Text: "Lists promos.", Popcan: "0.1.0", Authors: []packfile.Author{{Name: "Ada"}}}
}

func TestASkillOfAPackLivesItsWholeLife(t *testing.T) {
	t.Parallel()
	a := buildWithSkills(t)
	from := &oneSource{}
	o := a.packOptions(from)
	o.Agreed = func(context.Context) int { return packs.NoticeVersion }
	o.Log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	svc := packs.New(o)
	t.Cleanup(func() { _ = svc.Close() })
	ctx := api.WithPrincipal(t.Context(), auth.Principal{Kind: "owner"})
	rests := func(v packs.View, err error) packs.View {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(time.Minute); v.State == packs.Adding && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if v, err = svc.Get(ctx, "src_a", leaf, nil); err != nil {
				t.Fatal(err)
			}
		}
		if v.State != packs.Added {
			t.Fatalf("%+v", v)
		}
		return v
	}
	card := func() packs.View {
		t.Helper()
		v, err := svc.Get(ctx, "src_a", leaf, nil)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	from.offers(t, 1, nil)
	v := card()
	if len(v.Can.Lines) == 0 || len(v.Settings) != 1 || v.Settings[0].Name != "only" || len(v.Failing) != 0 {
		t.Fatalf("%+v", v)
	}
	rests(svc.Add(ctx, "src_a", leaf, packs.Yes{Digest: v.Digest, CardHash: v.CardHash, Replace: v.OwnSkill, Settings: map[string]any{"only": "milk"}}))
	sk, err := a.Agents.Skills.Get(ctx, leaf)
	if err != nil || len(sk.Functions) == 0 {
		t.Fatalf("%+v %v", sk, err)
	}
	for _, f := range sk.Functions {
		if f.Status != "approved" {
			t.Errorf("%s waits for a review", f.Name)
		}
	}
	if set, err := a.Agents.Skills.Settings(ctx, leaf); err != nil || set[0].Value != "milk" {
		t.Fatalf("%+v %v", set, err)
	}

	files, _, _, err := a.Agents.Skills.WorkingCode(skillsOwner, leaf)
	if err != nil {
		t.Fatal(err)
	}
	mine := scripthost.Files{}
	maps.Copy(mine, files)
	mine["parse.ts"] += "\nexport const mine = 1\n"
	if _, err := a.Agents.Skills.Save(ctx, leaf, mine, "Mine", "Owner"); err != nil {
		t.Fatal(err)
	}
	from.offers(t, 2, map[string]string{"types.ts": files["types.ts"] + "\nexport interface More {\n  text: string\n}\n"})
	v = card()
	if v.Waiting != 2 || len(v.Changes) != 2 || len(v.Failing) != 0 {
		t.Fatalf("%+v", v)
	}
	rests(svc.Update(ctx, "src_a", leaf, packs.Yes{Digest: v.Digest, CardHash: v.CardHash}))
	if files, _, _, err = a.Agents.Skills.WorkingCode(skillsOwner, leaf); err != nil || !strings.Contains(files["parse.ts"], "mine = 1") || !strings.Contains(files["types.ts"], "More") {
		t.Fatalf("%v %v", files, err)
	}

	from.taken = []packfile.Withdrawal{{Pack: leaf, Versions: []int{2}, Why: "It sent too much."}}
	svc.Withdraw(ctx, "src_a")
	if v = card(); v.State != packs.Stopped {
		t.Fatalf("%+v", v)
	}
	from.taken = nil
	if v, err = svc.Back(ctx, "src_a", leaf); err != nil {
		t.Fatal(err)
	}
	if v = rests(v, nil); v.Installed != 1 {
		t.Fatalf("%+v", v)
	}
	if err := svc.Remove(ctx, "src_a", leaf, true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Agents.Skills.Get(ctx, leaf); err == nil {
		t.Error("the skill is still there")
	}
}
