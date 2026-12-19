package mirror

import "github.com/popcan-app/popcan/internal/textcap"

// Find looks a node up by id anywhere on the screen.
func (s Screen) Find(id string) (Node, bool) {
	for _, w := range s.Windows {
		if n, ok := find(w.Nodes, id); ok {
			return n, true
		}
	}
	return Node{}, false
}

func find(ns []Node, id string) (Node, bool) {
	for _, n := range ns {
		if n.ID == id {
			return n, true
		}
		if c, ok := find(n.Children, id); ok {
			return c, true
		}
	}
	return Node{}, false
}

// Expect is what the panel showed for the element it acts on.
type Expect struct {
	Role string
	Name string
}

// Same says whether the element still is what the panel showed: a ref names a path, and a path can point at another
// element once the screen changed, so an act goes ahead only while role and name agree.
func Same(n Node, e Expect) bool {
	return n.Role == e.Role && n.Name == textcap.Line(e.Name, maxName)
}
