package skills

import (
	"context"
	"fmt"
	"slices"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

var errPageText = fmt.Errorf("%w: the owner does not let agents read screen text, so a skill gets no screen text, screenshots, pages, or answers through the browser", agenttools.ErrDenied)

// pageText is the owner's rule for agents, which counts for skills too: what a run answers goes to them.
func (s *Service) pageText(ctx context.Context) error {
	if s.deps.ScreenText != nil && !s.deps.ScreenText(ctx) {
		return errPageText
	}
	return nil
}

// withoutPages clears text on every node of every app while keeping structure, ids, roles, and bounds.
func withoutPages(n agenttools.UINode) agenttools.UINode {
	n.Name, n.Text, n.Desc = "", "", ""
	n.Children = slices.Clone(n.Children)
	for i, c := range n.Children {
		n.Children[i] = withoutPages(c)
	}
	return n
}

func (k *checker) shown(root agenttools.UINode) *agenttools.UINode {
	if k.quiet {
		root = withoutPages(root)
	}
	return &root
}

func (k *checker) view(n agenttools.UINode) NodeView {
	v := view(n)
	if k.quiet {
		v.Text, v.Desc = "", ""
	}
	return v
}

func (k *checker) page(p agenttools.Page) pageView {
	v := pageView{URL: sketch.MaskURL(p.URL), Title: textcap.Line(p.Title, 200)}
	if k.quiet {
		v.Title = ""
	}
	return v
}
