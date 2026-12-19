package mirror

import (
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

// Bridge holds one display's tree as ui.subscribe streams it.
type Bridge struct {
	display   int
	seq       int64
	windows   []deviceapi.Window
	nodes     map[string]deviceapi.BridgeNode
	order     []string
	truncated bool
	paused    *deviceapi.UIPause
	ready     bool
}

func NewBridge(display int) *Bridge {
	return &Bridge{display: display, nodes: map[string]deviceapi.BridgeNode{}}
}

func (b *Bridge) Ready() bool { return b.ready }

// Snapshot replaces the tree.
func (b *Bridge) Snapshot(s deviceapi.UISnapshot) {
	b.seq, b.windows, b.truncated, b.paused, b.ready = s.Seq, s.Windows, s.Truncated, s.Paused, true
	b.nodes = make(map[string]deviceapi.BridgeNode, len(s.Nodes))
	b.order = b.order[:0]
	for _, n := range s.Nodes {
		if _, ok := b.nodes[n.NodeID]; !ok {
			b.order = append(b.order, n.NodeID)
		}
		b.nodes[n.NodeID] = n
	}
}

// Delta applies a change; false means a gap in seq, and the caller subscribes again for a fresh snapshot.
func (b *Bridge) Delta(d deviceapi.UIDelta) bool {
	if !b.ready || d.Seq != b.seq+1 {
		return false
	}
	b.seq, b.truncated = d.Seq, d.Truncated
	if d.Windows != nil {
		b.windows = d.Windows
	}
	gone := map[string]bool{}
	for _, id := range d.Removed {
		delete(b.nodes, id)
		gone[id] = true
	}
	for _, n := range d.Changed {
		if _, ok := b.nodes[n.NodeID]; ok {
			b.nodes[n.NodeID] = n
		}
	}
	for _, n := range d.Added {
		if _, ok := b.nodes[n.NodeID]; !ok {
			b.order = append(b.order, n.NodeID)
		}
		b.nodes[n.NodeID] = n
	}
	kept := b.order[:0]
	for _, id := range b.order {
		if _, ok := b.nodes[id]; ok && !gone[id] {
			kept = append(kept, id)
		}
	}
	b.order = kept
	if len(b.nodes) > deviceapi.MaxBridgeNodes {
		b.ready = false
		return false
	}
	return true
}

func (b *Bridge) Node(id string) (deviceapi.BridgeNode, bool) {
	n, ok := b.nodes[id]
	return n, ok
}

// Screen builds the mirror from the tree as it stands.
func (b *Bridge) Screen(labels Labels, excluded Excluded) Screen {
	if b.paused != nil {
		return Screen{Windows: []Window{}, Paused: b.paused.Reason, Package: b.paused.Package}
	}
	made := make(map[string]*src, len(b.nodes))
	for _, id := range b.order {
		made[id] = &src{BridgeNode: b.nodes[id]}
	}
	roots := map[int][]*src{}
	linked := map[string]bool{}
	for _, id := range b.order {
		s := made[id]
		for _, k := range s.ChildIDs {
			if c, ok := made[k]; ok && !linked[k] && k != id {
				s.kids = append(s.kids, c)
				linked[k] = true
			}
		}
	}
	for _, id := range b.order {
		if !linked[id] {
			s := made[id]
			if s.Parent == "" || made[s.Parent] == nil {
				roots[s.WindowID] = append(roots[s.WindowID], s)
			}
		}
	}
	var ws []deviceapi.Window
	for _, w := range b.windows {
		if w.Display == b.display {
			ws = append(ws, w)
		}
	}
	return build(ws, roots, b.truncated, labels, excluded)
}

// Packages lists the apps of the display's windows.
func (b *Bridge) Packages() []string {
	var out []string
	for _, w := range b.windows {
		if w.Display == b.display && w.Package != "" && !slices.Contains(out, w.Package) {
			out = append(out, w.Package)
		}
	}
	return out
}
