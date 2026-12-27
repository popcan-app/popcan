package skills

import (
	"context"
	"fmt"
	"slices"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

var errPageText = fmt.Errorf("%w: the owner does not let agents read screen text, so a skill gets no text of pages and no answers through the browser", agenttools.ErrDenied)

// pageText is the owner's rule for agents, which counts for skills too: what a run answers goes to them.
func (s *Service) pageText(ctx context.Context) error {
	if s.deps.ScreenText != nil && !s.deps.ScreenText(ctx) {
		return errPageText
	}
	return nil
}

// withoutPages is the tree without the text of what the browser shows.
func withoutPages(n agenttools.UINode) agenttools.UINode {
	return blanked(n, false)
}

func blanked(n agenttools.UINode, inside bool) agenttools.UINode {
	if n.Package != "" {
		inside = n.Package == agenttools.Browser
	}
	if inside {
		n.Name, n.Text, n.Desc = "", "", ""
	}
	n.Children = slices.Clone(n.Children)
	for i, c := range n.Children {
		n.Children[i] = blanked(c, inside)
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
	if k.quiet && (n.Package == "" || n.Package == agenttools.Browser) {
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
