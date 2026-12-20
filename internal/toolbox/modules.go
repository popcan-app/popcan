package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/examples"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

const (
	VariantsPropose = "variants_propose"
	variantsChoose  = "variants_choose"

	maxExampleBytes = 48 << 10
	maxHistory      = 30
	docsSkills      = "skills"
)

// moduleSlug takes a slug or a path in the workspace, such as widgets/weather-now or widgets/weather-now/index.tsx.
func moduleSlug(v string) string {
	if !strings.Contains(v, "/") {
		return v
	}
	if m, _, ok := workspace.Split(strings.TrimSuffix(v, "/") + "/" + workspace.WidgetEntry); ok {
		return m.Slug
	}
	if m, _, ok := workspace.Split(v); ok {
		return m.Slug
	}
	return v
}

func moduleProp() prop {
	return str("Slug of the widget module or skill, or its folder, e.g. weather-now or widgets/weather-now", 200)
}

func moduleTools(d Deps) []Tool {
	return []Tool{
		{
			Name: "examples_search", Scope: "skills.read",
			Description: "Find tested widget modules in the house style to start a widget or page from: by words of what it shows or uses (weather, capture, check list, source, useAction). Without words, every example. examples_get has the files.",
			Schema: obj(map[string]prop{
				"query": str("Words of what you want to build", 200),
				"kind":  enum("Only widgets or only modules with pages", examples.Kinds...),
				"limit": integer("At most", 1, examples.MaxResults),
			}),
			Call: func(_ context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Query string `json:"query"`
					Kind  string `json:"kind"`
					Limit int    `json:"limit"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				found, err := examples.Search(in.Query, in.Kind, in.Limit)
				if err != nil {
					return Result{}, err
				}
				return jsonText(found)
			},
		},
		{
			Name: "examples_get", Scope: "skills.read", Group: GroupSkill,
			Description: "The files of one example: README.md says what it shows, index.tsx, test.ts and fixture.json are the module. Copy them into widgets/<slug>/ with skills_save and change them; keep test.ts and fixture.json up to date.",
			Schema:      obj(map[string]prop{"id": str("Id from examples_search", 48)}, "id"),
			Call: func(_ context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					ID string `json:"id"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				e, err := examples.Get(in.ID)
				if errors.Is(err, examples.ErrNotFound) {
					return Result{}, skills.ErrNotFound
				}
				if err != nil {
					return Result{}, err
				}
				type file struct {
					Path    string `json:"path"`
					Content string `json:"content"`
				}
				out := struct {
					examples.Summary
					Files []file `json:"files"`
				}{Summary: e.Short(), Files: []file{}}
				for _, p := range slices.Sorted(func(yield func(string) bool) {
					for p := range e.Files {
						if p != examples.MetaFile && !yield(p) {
							return
						}
					}
				}) {
					out.Files = append(out.Files, file{Path: p, Content: e.Files[p]})
				}
				res, err := jsonText(out)
				res.Text = cut(res.Text, maxExampleBytes)
				return res, err
			},
		},
		{
			Name: "docs_get", Scope: "skills.read", Group: GroupSkill,
			Description: "Guides to writing for Popcan, by topic: modules (widget modules: render, sources, actions, links), style (the house style), sources, pages, variants, history, and skills (skills_guide). Without a topic, the list.",
			Schema:      obj(map[string]prop{"topic": str("A topic from the list", 40)}),
			Call: func(_ context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Topic string `json:"topic"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				topics, err := examples.Topics()
				if err != nil {
					return Result{}, err
				}
				topics = append(topics, docsSkills)
				switch in.Topic {
				case "":
					return Result{Text: "Topics: " + strings.Join(topics, ", ")}, nil
				case docsSkills:
					return Result{Text: skills.Guide}, nil
				}
				text, err := examples.Doc(in.Topic)
				if errors.Is(err, examples.ErrNotFound) {
					return Result{}, fmt.Errorf("%w: no topic %q; topics: %s", skills.ErrInvalid, cut(in.Topic, 40), strings.Join(topics, ", "))
				}
				return Result{Text: text}, err
			},
		},
		{
			Name: VariantsPropose, Scope: draftScope, Mutates: true, Group: GroupSkill, NoClients: true,
			Description: "Show the owner 2 or 3 variants of a widget module to choose from, for a new widget or page or a new look of one. Each variant is the files you change against your draft (or main), kept apart from your draft; each is checked, and its widgets in every size and its pages are drawn from the fixture alone (yours, else the variant's fixture.json): no source runs, nothing is fetched. Make them differ in layout or picture, not only colour. The owner picks one on the card; it becomes your draft of the module and the others are deleted; variants_list tells you which. Do not change the module's draft until the owner chose: a choice made after that is refused. Never pick one yourself.",
			Schema: obj(map[string]prop{
				"module": moduleProp(),
				"variants": array("The variants, each the whole change of the module's files", object("", map[string]prop{
					"note": str("What sets this variant apart, for the owner", 200),
					"files": array("Files to write or delete, as skills_save takes them", object("", map[string]prop{
						"path":    str("Path in the module, e.g. index.tsx", 200),
						"content": str("The whole new content", skills.MaxFileBytes),
						"edits": array("Instead of content, changes to the file as you have it now", object("", map[string]prop{
							"old": str("Text to replace", skills.MaxFileBytes),
							"new": str("Its replacement", skills.MaxFileBytes),
						}, "old", "new"), skills.MaxEdits),
						"delete": {"type": "boolean", "description": "Delete the file"},
					}, "path"), skills.MaxSkillFiles*2),
				}, "files"), skills.MaxVariants),
				"fixture": freeObject("Data to draw every variant with: { config, sources: { <source>: { data } }, sql: [statements], clock, params: { <page>: { <param>: value } } }"),
			}, "module", "variants"),
			Card: &CardSpec{Name: cards.Variants, Calls: []string{variantsChoose}},
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Module   string                `json:"module"`
					Variants []skills.VariantInput `json:"variants"`
					Fixture  json.RawMessage       `json:"fixture"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				set, err := d.Skills.ProposeVariants(ctx, c.Skills(), moduleSlug(in.Module), in.Variants, in.Fixture)
				if err != nil {
					return Result{}, err
				}
				return variantsResult(set, c.Kind == "owner")
			},
		},
		{
			Name: variantsChoose, Scope: draftScope, Mutates: true, Group: GroupCard, NoClients: true,
			Description: "The owner's choice of a variant on its card. Only the owner's own session chooses.",
			Schema: obj(map[string]prop{
				"module": moduleProp(),
				"actor":  str("Who proposed the variants, as the card says", 48),
				"n":      integer("The variant", 1, skills.MaxVariants),
				"commit": str("The variant as the card shows it", 40),
			}, "module", "actor", "n", "commit"),
			Call: func(_ context.Context, c Caller, args json.RawMessage) (Result, error) {
				if c.Kind != "owner" {
					return Result{}, skills.ErrOwnerChooses
				}
				in, err := decode[struct {
					Module string `json:"module"`
					Actor  string `json:"actor"`
					N      int    `json:"n"`
					Commit string `json:"commit"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				dr, err := d.Skills.ChooseVariant(c.Skills(), in.Actor, moduleSlug(in.Module), in.N, in.Commit)
				if err != nil {
					return Result{}, err
				}
				return jsonText(struct {
					Chosen int             `json:"chosen"`
					Draft  skills.DraftRef `json:"draft"`
				}{in.N, dr})
			},
		},
		{
			Name: "variants_list", Scope: draftScope, Group: GroupSkill, NoClients: true,
			Description: "Your variants of a module that wait for the owner, and the one the owner chose, which is now your draft: test and apply it as any draft.",
			Schema:      obj(map[string]prop{"module": moduleProp()}, "module"),
			Call: func(_ context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Module string `json:"module"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				waiting, chosen, err := d.Skills.Variants(c.Skills(), moduleSlug(in.Module))
				if err != nil {
					return Result{}, err
				}
				if waiting == nil {
					waiting = []skills.StoredVariant{}
				}
				return jsonText(struct {
					Waiting []skills.StoredVariant `json:"waiting"`
					Chosen  *skills.StoredVariant  `json:"chosen,omitempty"`
				}{waiting, chosen})
			},
		},
		{
			Name: "module_history", Scope: "skills.read", Group: GroupSkill,
			Description: "The commits that changed a widget module or a skill, newest first, each with the files it changed and how many lines. module_diff shows one.",
			Schema:      obj(map[string]prop{"module": moduleProp(), "limit": integer("At most", 1, maxHistory)}, "module"),
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Module string `json:"module"`
					Limit  int    `json:"limit"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				if in.Limit <= 0 || in.Limit > maxHistory {
					in.Limit = 10
				}
				slug := moduleSlug(in.Module)
				hist, err := d.Skills.History(ctx, slug, in.Limit)
				if err != nil {
					return Result{}, err
				}
				type changed struct {
					Path    string `json:"path"`
					Status  string `json:"status"`
					Added   int    `json:"added"`
					Removed int    `json:"removed"`
				}
				type commit struct {
					skills.Commit
					When  string    `json:"when"`
					Files []changed `json:"files"`
				}
				out := []commit{}
				for _, h := range hist {
					diff, err := d.Skills.Diff(ctx, slug, h.Hash)
					if err != nil {
						return Result{}, err
					}
					cm := commit{Commit: h, When: time.Unix(h.At, 0).UTC().Format(time.RFC3339), Files: []changed{}}
					for _, f := range diff {
						a, r := countPatch(f.Patch)
						cm.Files = append(cm.Files, changed{Path: f.Path, Status: f.Status, Added: a, Removed: r})
					}
					out = append(out, cm)
				}
				res, err := jsonText(out)
				res.Text = cut(res.Text, maxAuthorText)
				return res, err
			},
		},
		{
			Name: "module_diff", Scope: "skills.read", Group: GroupSkill,
			Description: "What one commit from module_history changed in a widget module or a skill, as patches.",
			Schema:      obj(map[string]prop{"module": moduleProp(), "commit": str("Commit hash from module_history", 40)}, "module", "commit"),
			Card:        &CardSpec{Name: cards.Diff},
			Call: func(ctx context.Context, _ Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Module string `json:"module"`
					Commit string `json:"commit"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				diff, err := d.Skills.Diff(ctx, moduleSlug(in.Module), in.Commit)
				if err != nil {
					return Result{}, err
				}
				var b strings.Builder
				paths := []string{}
				for _, f := range diff {
					b.WriteString(f.Patch)
					paths = append(paths, f.Path)
				}
				if b.Len() == 0 {
					b.WriteString("no changes")
				}
				return withDiffCard(Result{Text: cut(b.String(), maxAuthorText)}, diff, skills.WorkspaceEdit{Changed: paths})
			},
		},
	}
}

type variantCard struct {
	skills.VariantSet
	CanChoose bool `json:"canChoose"`
}

const variantsNext = "The owner sees the variants side by side and picks one on the card; it then becomes your draft of the module. Leave the module's draft alone until then: a choice made after you changed it is refused. Call variants_list to learn which, then test and apply it. Never pick one yourself."

func variantsResult(set skills.VariantSet, owner bool) (Result, error) {
	type brief struct {
		N        int                  `json:"n"`
		Note     string               `json:"note"`
		Widgets  []string             `json:"widgets"`
		Error    string               `json:"error,omitempty"`
		Problems []skills.CodeProblem `json:"problems,omitempty"`
	}
	out := struct {
		Module   string  `json:"module"`
		Actor    string  `json:"actor"`
		Variants []brief `json:"variants"`
		Next     string  `json:"next"`
	}{set.Slug, set.Actor, []brief{}, variantsNext}
	for _, v := range set.Variants {
		b := brief{N: v.N, Note: v.Note, Widgets: []string{}, Error: v.Error, Problems: v.Problems}
		for _, w := range v.Widgets {
			sizes := slices.Sorted(func(yield func(string) bool) {
				for s := range w.Sizes {
					if !yield(s) {
						return
					}
				}
			})
			b.Widgets = append(b.Widgets, w.Name+" ("+strings.Join(sizes, ", ")+")")
		}
		out.Variants = append(out.Variants, b)
	}
	res, err := jsonText(out)
	if err != nil {
		return Result{}, err
	}
	data, err := withData(res.Text, variantCard{VariantSet: set, CanChoose: owner})
	if err != nil {
		return Result{}, err
	}
	res.Card = &Card{Name: cards.Variants, Data: data}
	return res, nil
}
