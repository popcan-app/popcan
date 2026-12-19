package mirror

import (
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

const (
	OriginGuessed   = "guessed"
	OriginSynthetic = "synthetic"
)

const (
	MaxNodes  = 1500
	maxName   = 500
	maxValue  = 4000
	maxDepth  = 64
	maxWindow = 200
)

var Roles = []string{
	"button", "link", "checkbox", "switch", "radio", "slider", "progressbar", "textbox", "tab",
	"heading", "text", "image", "list", "listitem", "tablist", "pane", "group",
}

var MenuActions = []string{"longClick", "expand", "collapse", "dismiss", "copy", "cut", "paste", "scrollForward", "scrollBackward"}

var leafRoles = []string{"button", "link", "checkbox", "switch", "radio", "slider", "progressbar", "textbox", "tab", "heading", "text", "image"}

type Range struct {
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Value float64 `json:"value"`
}

type CustomAction struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

// Node is one element of the mirror, shaped like the kit's MirrorNode.
type Node struct {
	ID            string         `json:"id"`
	Key           string         `json:"key,omitempty"`
	Role          string         `json:"role"`
	Name          string         `json:"name,omitempty"`
	Description   string         `json:"description,omitempty"`
	State         string         `json:"state,omitempty"`
	Value         string         `json:"value,omitempty"`
	Placeholder   string         `json:"placeholder,omitempty"`
	Bounds        []int          `json:"bounds,omitempty"`
	Checked       any            `json:"checked,omitempty"`
	Selected      bool           `json:"selected,omitempty"`
	Expanded      *bool          `json:"expanded,omitempty"`
	Disabled      bool           `json:"disabled,omitempty"`
	Required      bool           `json:"required,omitempty"`
	Invalid       bool           `json:"invalid,omitempty"`
	Error         string         `json:"error,omitempty"`
	Password      bool           `json:"password,omitempty"`
	TextLength    *int           `json:"textLength,omitempty"`
	MultiLine     bool           `json:"multiLine,omitempty"`
	Range         *Range         `json:"range,omitempty"`
	SetSize       int            `json:"setSize,omitempty"`
	PosInSet      int            `json:"posInSet,omitempty"`
	Actions       []string       `json:"actions,omitempty"`
	CustomActions []CustomAction `json:"customActions,omitempty"`
	Origin        string         `json:"origin,omitempty"`
	Children      []Node         `json:"children,omitempty"`
}

type Window struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	App     string `json:"app,omitempty"`
	Package string `json:"package,omitempty"`
	Title   string `json:"title,omitempty"`
	Nodes   []Node `json:"nodes"`
}

// Screen is what the panel draws: the windows of one display, or why there are none.
type Screen struct {
	Windows   []Window `json:"windows"`
	Truncated bool     `json:"truncated,omitempty"`
	Paused    string   `json:"paused,omitempty"`
	Focus     string   `json:"focus,omitempty"`
	Package   string   `json:"package,omitempty"`
}

func isLeaf(role string) bool { return slices.Contains(leafRoles, role) }

// src is a device node with its children, whichever way the device sent it.
type src struct {
	deviceapi.BridgeNode
	kids []*src
}
