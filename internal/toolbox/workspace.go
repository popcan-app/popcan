package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

const maxReadBytes = 48 << 10

func workspaceRef() prop {
	return enum("draft (the default: main with your draft on it) or main", "draft", "main")
}

func folderProp() prop {
	return str("Only under this folder, e.g. shared or apps/com.example.app", 180)
}

// lines cuts text to the lines from first on (1 is the first) that fit limit bytes, and says where to go on.
func lines(text string, first, limit int) (out string, next int) {
	all := strings.SplitAfter(text, "\n")
	if first > len(all) {
		return "", 0
	}
	size := 0
	for i, l := range all[first-1:] {
		if size+len(l) > limit {
			if i == 0 {
				return cut(l, limit), first + 1
			}
			return strings.Join(all[first-1:first-1+i], ""), first + i
		}
		size += len(l)
	}
	return strings.Join(all[first-1:], ""), 0
}

type treeLine struct {
	skills.WorkspaceFile
	files int
}

const (
	examplesDir = workspace.Generated + "/examples/"
	typesDir    = workspace.Generated + "/types/"
)

// folded makes one line of each example and of the types, unless dir asks for what is in them.
func folded(files []skills.WorkspaceFile, dir string) []treeLine {
	deep := map[string]bool{}
	for _, f := range files {
		if rest, ok := strings.CutPrefix(f.Path, examplesDir); ok && strings.Count(rest, "/") == 1 {
			deep[path.Dir(rest)] = true
		}
	}
	folder := func(p string) string {
		if strings.HasPrefix(p, typesDir) && p != typesIndex && !strings.HasPrefix(dir+"/", typesDir) {
			return typesDir
		}
		rest, ok := strings.CutPrefix(p, examplesDir)
		if !ok || strings.HasPrefix(dir+"/", examplesDir) {
			return ""
		}
		parts := strings.SplitN(rest, "/", 3)
		if deep[parts[0]] || len(parts) < 3 {
			return examplesDir + parts[0] + "/"
		}
		return examplesDir + parts[0] + "/" + parts[1] + "/"
	}
	var out []treeLine
	at := map[string]int{}
	for _, f := range files {
		d := folder(f.Path)
		if d == "" {
			out = append(out, treeLine{WorkspaceFile: f})
			continue
		}
		i, ok := at[d]
		if !ok {
			i = len(out)
			at[d], out = i, append(out, treeLine{Path: d, Virtual: true})
		}
		out[i].files++
		out[i].Bytes += f.Bytes
	}
	return out
}

// workspaceTools reach what the skills_ tools, which work on one skill, do not: every file of the
// workspace to read, the files outside skills to change, and a draft of several skills to test and land.
func workspaceTools(d Deps) []Tool {
	return []Tool{
		{
			Name: "workspace_tree", Scope: "skills.read", Group: GroupSkill,
			Description: "Files of the workspace, the git repository with everything agents write: skills in apps/, browser/ and workflows/, code they share in shared/, notes and rules. AGENTS.md at its root says what goes where; read it before you change files. Files marked virtual are written by Popcan and cannot be edited. Examples and types are one line a folder; dir lists what is in one.",
			Schema:      obj(map[string]prop{"dir": folderProp(), "ref": workspaceRef()}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Dir string `json:"dir"`
					Ref string `json:"ref"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				files, err := d.Skills.WorkspaceTree(ctx, c.Skills(), in.Dir, in.Ref == "main")
				if err != nil {
					return Result{}, err
				}
				var b strings.Builder
				for _, f := range folded(files, strings.Trim(in.Dir, "/")) {
					mark := ""
					if f.files > 0 {
						mark = fmt.Sprintf(" in %d files", f.files)
					}
					if f.Virtual {
						mark += " virtual"
					}
					if f.Changed {
						mark = " changed in your draft"
					}
					_, _ = fmt.Fprintf(&b, "%s %d%s\n", f.Path, f.Bytes, mark)
				}
				if b.Len() == 0 {
					return Result{Text: "no files"}, nil
				}
				return Result{Text: b.String()}, nil
			},
		},
		{
			Name: "workspace_read", Scope: "skills.read", Group: GroupSkill,
			Card:        &CardSpec{Name: cards.Code},
			Description: "Read one file of the workspace by its path from the root, the virtual ones too (AGENTS.md, .popcan/types/index.md). A long file is cut: go on with line nextLine.",
			Schema: obj(map[string]prop{
				"path": str("Path from the root, e.g. shared/money.ts", 200),
				"line": integer("Line to start at (1 is the first)", 1, 1<<20),
				"ref":  workspaceRef(),
			}, "path"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Path string `json:"path"`
					Line int    `json:"line"`
					Ref  string `json:"ref"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				text, err := d.Skills.WorkspaceRead(ctx, c.Skills(), in.Path, in.Ref == "main")
				if err != nil {
					return Result{}, err
				}
				if !utf8.ValidString(text) {
					return Result{Text: fmt.Sprintf("%s is not text (%d bytes)", in.Path, len(text))}, nil
				}
				first := max(in.Line, 1)
				out, next := lines(text, first, c.share(maxReadBytes))
				if all := strings.SplitAfterN(text, "\n", first+1); next == first+1 && len(all) >= first {
					out = all[first-1]
				}
				code := out
				if next > 0 {
					out += fmt.Sprintf("\n[truncated; nextLine %d]", next)
				}
				return withCodeCard(Result{Text: out}, in.Path, code, first, next, in.Ref == "main"), nil
			},
		},
		{
			Name: "workspace_grep", Scope: "skills.read", Group: GroupSkill,
			Description: "Find lines in the files of the workspace with a regular expression (RE2). Answers path:line: text, at most 200 lines.",
			Schema: obj(map[string]prop{
				"pattern":    str("RE2 pattern", 500),
				"dir":        folderProp(),
				"ignoreCase": {"type": "boolean", "description": "Match upper and lower case alike"},
				"ref":        workspaceRef(),
			}, "pattern"),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Pattern    string `json:"pattern"`
					Dir        string `json:"dir"`
					IgnoreCase bool   `json:"ignoreCase"`
					Ref        string `json:"ref"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				found, more, err := d.Skills.WorkspaceGrep(ctx, c.Skills(), in.Pattern, in.Dir, in.IgnoreCase, in.Ref == "main")
				if err != nil {
					return Result{}, err
				}
				var b strings.Builder
				for _, m := range found {
					_, _ = fmt.Fprintf(&b, "%s:%d: %s\n", m.Path, m.Line, strings.ToValidUTF8(m.Text, "?"))
				}
				if more {
					b.WriteString("[more matches; narrow the pattern or dir]\n")
				}
				if b.Len() == 0 {
					return Result{Text: "no matches"}, nil
				}
				return Result{Text: b.String()}, nil
			},
		},
		{
			Name: "workspace_edit", Scope: draftScope, Mutates: true, Group: GroupSkill,
			Card:        &CardSpec{Name: cards.Diff},
			Description: "Change files outside skills in your draft: shared/, AGENTS.local.md, .agents/, tasks/<slug>/TASK.md, package.json, and pages for visitors, public/<name>/index.tsx. A skill's own files go through skills_save into the same draft. Answers everything the draft changes, the skills whose code changes with it, problems, and for each page in programs what visitors can read of it. Nothing runs differently until you apply.",
			Schema: obj(map[string]prop{
				"files": array("Files to write or delete", object("", map[string]prop{
					"path":    str("Path from the root of the workspace", 200),
					"content": str("The whole new content", skills.MaxFileBytes),
					"edits": array("Instead of content, changes to the file as it is in your draft: each old must appear exactly once, and they apply in order", object("", map[string]prop{
						"old": str("Text to replace, with enough lines around it to be unique", skills.MaxFileBytes),
						"new": str("Its replacement", skills.MaxFileBytes),
					}, "old", "new"), skills.MaxEdits),
					"delete": {"type": "boolean", "description": "Delete the file"},
				}, "path"), skills.MaxWorkspaceChanges),
				"message": str("What changed", 200),
				"fresh":   {"type": "boolean", "description": "Take these files from main first, e.g. after a conflict"},
				"discard": {"type": "boolean", "description": "Forget your whole draft, skills too; send nothing else"},
			}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Files   []skills.FileChange `json:"files"`
					Message string              `json:"message"`
					Fresh   bool                `json:"fresh"`
					Discard bool                `json:"discard"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				if in.Discard {
					if len(in.Files) > 0 {
						return Result{}, fmt.Errorf("%w: send files or discard, not both", ErrArgs)
					}
					if err := d.Skills.DiscardWorkspace(c.Skills()); err != nil && !errors.Is(err, skills.ErrNotFound) {
						return Result{}, err
					}
					return Result{Text: "your draft is gone"}, nil
				}
				out, err := d.Skills.EditWorkspace(ctx, c.Skills(), label(c), in.Files, in.Fresh, in.Message)
				if err != nil {
					return Result{}, err
				}
				res, err := jsonText(out)
				if err != nil {
					return Result{}, err
				}
				paths := make([]string, 0, len(in.Files))
				for _, f := range in.Files {
					paths = append(paths, f.Path)
				}
				if diff, err := d.Skills.WorkspaceDiff(c.Skills(), paths); err == nil {
					return withDiffCard(res, diff, out)
				}
				return res, nil
			},
		},
		{
			Name: "workspace_test", Scope: draftScope, Group: GroupSkill,
			Description: "Check and test everything your draft changes as workspace_apply would, and land nothing: every skill whose code changes, through shared/ too, and the tests in shared/. No reasons means that it passed.",
			Schema:      obj(nil),
			Call: func(ctx context.Context, c Caller, _ json.RawMessage) (Result, error) {
				out, err := d.Skills.TestWorkspace(ctx, c.Skills())
				if err != nil {
					return Result{}, noDraft(err)
				}
				return jsonText(out)
			},
		},
		{
			Name: "workspace_apply", Scope: draftScope, Mutates: true, Group: GroupSkill,
			Description: "Put your whole draft on main in one change, all of it or nothing, under the rules of skills_apply for every skill whose code changes, through shared/ too. Changes to instructions (AGENTS.local.md, .agents/, tasks/) and to package.json wait for the owner. Deleting or renaming a page that is published takes it offline, so it goes by the owner's answer about deleting.",
			Schema:      obj(map[string]prop{"note": str("Why, for the owner", 500)}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[struct {
					Note string `json:"note"`
				}](args)
				if err != nil {
					return Result{}, err
				}
				out, err := d.Skills.ApplyWorkspace(ctx, c.Skills(), label(c), in.Note)
				if err != nil {
					return Result{}, noDraft(err)
				}
				return jsonText(out)
			},
		},
	}
}

func noDraft(err error) error {
	if errors.Is(err, skills.ErrNotFound) {
		return fmt.Errorf("%w: you have no draft; start one with skills_save or workspace_edit", skills.ErrNotFound)
	}
	return err
}
