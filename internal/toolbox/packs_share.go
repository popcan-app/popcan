package toolbox

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/skills"
)

// PackSharing prepares a pack of the owner's own code. What it answers has private texts: shareNeeds takes them out.
type PackSharing interface {
	Prepare(ctx context.Context, slug string, by skills.Caller, label string, news *string, params map[string]json.RawMessage, runs bool) (packs.Share, error)
}

const (
	shareWorks = "It is still being made. Call packs_share again."
	shareOwner = "The owner decides what becomes public and sends it on the page of the share. Tell them that it is there and what is missing."
)

type shareFind struct {
	Kind string `json:"kind"`
	File string `json:"file"`
	Line int    `json:"line"`
}

type shareFor struct {
	Page     string             `json:"page"`
	Working  bool               `json:"working,omitempty"`
	Ready    bool               `json:"ready,omitempty"`
	Failed   string             `json:"failed,omitempty"`
	Missing  []string           `json:"missing"`
	Tried    []packs.ShareTried `json:"tried,omitempty"`
	Mattered []string           `json:"ownerChoosesTexts,omitempty"`
	LeftOut  []string           `json:"testsLeftOut,omitempty"`
	Private  []shareFind        `json:"private,omitempty"`
	Problems []packfile.Problem `json:"problems,omitempty"`
	Next     string             `json:"next"`
}

// shareNeeds is a share without anything private: of what was found an agent learns the kind and the place.
func shareNeeds(s packs.Share) shareFor {
	out := shareFor{
		Page: "/apps/packs/share/" + s.ID, Working: s.Working, Ready: s.Ready, Failed: s.Failed, Missing: s.Missing, LeftOut: s.LeftOut, Next: shareOwner,
	}
	if s.Working {
		out.Next = shareWorks
	}
	for _, t := range s.Tried {
		if t.Error != "" && slices.Contains(s.Missing, t.Function) {
			out.Tried = append(out.Tried, t)
		}
	}
	for _, m := range s.Mattered {
		out.Mattered = append(out.Mattered, m.Function)
	}
	for _, f := range s.Finds {
		out.Private = append(out.Private, shareFind{Kind: f.Kind, File: f.File, Line: f.Line})
	}
	for _, p := range s.Problems {
		if p.Code == "private" || p.Code == "secret" {
			p.Text = "Something private stands here."
		}
		out.Problems = append(out.Problems, p)
	}
	return out
}

func packShareTool(d Deps) Tool {
	return Tool{
		Name: "packs_share", Scope: packs.ScopeWrite, Mutates: true,
		Description: "Prepare a skill or server app of the owner for sharing: collect, record a real run of each function that needs one, clean, check. Answers only what is missing. Nothing leaves the server.",
		Schema: obj(map[string]prop{
			"slug":   str("Skill or server app", 64),
			"news":   str("What is new in this version, one sentence", 200),
			"params": anyValue("Parameters for functions that need some, by function name"),
		}, "slug"),
		Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
			in, err := decode[struct {
				Slug   string                     `json:"slug"`
				News   *string                    `json:"news"`
				Params map[string]json.RawMessage `json:"params"`
			}](args)
			if err != nil {
				return Result{}, err
			}
			wait, stop := context.WithTimeout(ctx, d.Wait)
			defer stop()
			s, err := d.PackSharing.Prepare(wait, in.Slug, c.Skills(), label(c), in.News, in.Params, c.can("skills.run"))
			if err != nil {
				return Result{}, err
			}
			b, err := json.Marshal(shareNeeds(s))
			return Result{Text: packs.Framed(string(b))}, err
		},
	}
}
