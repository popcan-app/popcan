package compose

import (
	"bytes"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
)

const bucketOf = "PopcanBucket_"

// storageValues are what an app gets with its buckets, beside the name of each.
var storageValues = []string{"PopcanS3Address", "PopcanS3Host", "PopcanS3Port", "PopcanS3Region", "PopcanS3Key", "PopcanS3Secret"}

func isPopcans(name string) bool {
	return strings.EqualFold(strings.TrimSuffix(name, "."), spec.PopcanHost)
}

// knowStorage makes the values of the buckets known everywhere in the files once a slot goes into one.
func (r *reader) knowStorage(base, over *node) {
	uses := map[string]bool{}
	for _, root := range []*node{base, over} {
		slots := root.get("x-popcan").get("storage")
		if slots == nil {
			continue
		}
		for _, f := range slots.keys {
			switch n := f.node.get("use"); {
			case f.node.op == "!reset":
				delete(uses, f.name)
			case f.node.op != "", n != nil:
				uses[f.name] = n != nil && n.kind == scalar && strings.EqualFold(n.raw, "true")
			}
		}
	}
	for name, used := range uses {
		if used && spec.ValidSlot(name) {
			r.give(name)
		}
	}
}

func (r *reader) give(slot string) {
	for _, name := range storageValues {
		r.known[name] = spec.Text{{Given: name}}
	}
	r.known[bucketOf+slot] = spec.Text{{Given: bucketOf + slot}}
}

func (r *reader) storage(n *node) {
	r.each(n, r.eachName(n, func(key string, at, n *node) {
		s := spec.Storage{Name: key, Set: map[string][]spec.Var{}}
		if !spec.ValidSlot(key) {
			r.refuse(at, spec.BadName, key)
			return
		}
		if len(r.plan.Storage) == spec.MaxStorage {
			r.refuse(at, spec.TooMuch, strconv.Itoa(spec.MaxStorage))
			return
		}
		r.strict(n, map[string]func(*node){
			"ask": func(n *node) {
				v, _ := r.word(n)
				if s.Ask = textcap.Line(v, 200); s.Ask == "" {
					r.refuse(n, spec.BadValue, "ask")
				}
			},
			"needed":  r.set(&s.Needed),
			"browser": r.set(&s.Browser),
			"use":     r.set(&s.Use),
			"set":     func(n *node) { r.storageSet(&s, n) },
		})
		if n.get("ask") == nil {
			r.refuse(at, spec.Missing, "ask")
		}
		if s.Use && s.Browser {
			r.refuse(n.get("browser"), spec.Later, "browser")
		}
		if s.Use || s.Needed {
			r.say(spec.Asks, at, spec.OwnBucket, s.Ask)
		}
		r.plan.Storage = append(r.plan.Storage, s)
	}))
	sortBy(r.plan.Storage, func(s spec.Storage) string { return s.Name })
}

// storageSet reads the variables of a slot also while it is not used, so that a fault in them shows before the owner chooses.
func (r *reader) storageSet(s *spec.Storage, n *node) {
	was := maps.Clone(r.known)
	r.give(s.Name)
	defer func() { r.known = was }()
	r.setInto(s.Set, n)
}

// setInto reads the variables that some choice gives the services.
func (r *reader) setInto(set map[string][]spec.Var, n *node) {
	r.each(n, r.eachName(n, func(name string, at, n *node) {
		if _, ok := r.plan.Service(name); !ok {
			r.refuse(at, spec.UnknownService, name)
			return
		}
		r.pairs(n)
		for _, f := range n.keys {
			if f.node.kind == scalar {
				f.node.text = r.expand(f.node)
			}
		}
		to := spec.Service{Name: name, Env: []spec.Var{}}
		r.environment(&to, n)
		sortBy(to.Env, func(v spec.Var) string { return v.Name })
		set[name] = to.Env
	}))
}

// useStorage gives the services what a slot sets once its files go into a bucket.
func (r *reader) useStorage() {
	for _, slot := range r.plan.Storage {
		if !slot.Use {
			continue
		}
		for i := range r.plan.Services {
			s := &r.plan.Services[i]
			for _, v := range slot.Set[s.Name] {
				s.Env = append(slices.DeleteFunc(s.Env, func(o spec.Var) bool { return o.Name == v.Name }), v)
			}
		}
	}
}

// SetStorage writes into an override which slots go into a bucket. The rest of it stays.
func SetStorage(override []byte, uses map[string]bool) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(override, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}, HeadComment: doc.HeadComment}
	}
	slots, err := within(doc.Content[0], "x-popcan", "storage")
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(uses)) {
		slot, err := within(slots, name)
		if err != nil {
			return nil, err
		}
		value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(uses[name])}
		if i := slices.IndexFunc(slot.Content, func(n *yaml.Node) bool { return n.Value == "use" }); i >= 0 && i%2 == 0 {
			slot.Content[i+1] = value
			continue
		}
		slot.Content = append(slot.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "use"}, value)
	}
	var out bytes.Buffer
	e := yaml.NewEncoder(&out)
	e.SetIndent(2)
	if err := e.Encode(&doc); err != nil {
		return nil, err
	}
	return out.Bytes(), e.Close()
}

// within goes down to a map and makes those that are missing.
func within(n *yaml.Node, path ...string) (*yaml.Node, error) {
	for _, key := range path {
		if n.Kind != yaml.MappingNode {
			return nil, spec.ErrPlan
		}
		var next *yaml.Node
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				next = n.Content[i+1]
			}
		}
		if next == nil {
			next = &yaml.Node{Kind: yaml.MappingNode}
			n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, next)
		}
		if next.Kind == yaml.ScalarNode && next.Tag == "!!null" {
			*next = yaml.Node{Kind: yaml.MappingNode}
		}
		n = next
	}
	if n.Kind != yaml.MappingNode {
		return nil, spec.ErrPlan
	}
	return n, nil
}
