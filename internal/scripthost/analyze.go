package scripthost

type LintFn struct {
	Name    string   `json:"name"`
	Needs   []string `json:"needs"`
	Mutates bool     `json:"mutates"`
}

type LintHost struct {
	Need    string `json:"need,omitempty"`
	Mutates bool   `json:"mutates,omitempty"`
}

type LintPackage struct {
	Arg  int    `json:"arg"`
	Need string `json:"need"`
}

// LintSpec is what Analyze checks the code against: the described functions, the host
// modules' needs, the allowed hosts, which arguments name a host or a package, which
// modules give secrets, where secrets must not go, which modules act on a screen and
// the skill's meta.needs, if it lists any.
type LintSpec struct {
	Functions []LintFn                       `json:"functions"`
	Modules   map[string]map[string]LintHost `json:"modules"`
	Hosts     []string                       `json:"hosts"`
	HostArgs  map[string]int                 `json:"hostArgs"`
	Packages  map[string]LintPackage         `json:"packages"`
	Sources   []string                       `json:"sources"`
	Sinks     []string                       `json:"sinks"`
	// Sends are calls a value of a source must not reach, while a credential of another origin may.
	Sends     []string `json:"sends,omitempty"`
	Actions   []string `json:"actions"`
	Strict    []string `json:"strict,omitempty"`
	MetaNeeds []string `json:"metaNeeds,omitempty"`
}

const (
	CheckHard   = "checkpoint"
	CheckSoft   = "soft"
	CheckAssert = "assert"
	// CheckApp is a call that moves to an app (withApp, switchTo, devices.launch); its
	// Name is the package when written as a literal.
	CheckApp = "app"
	// CheckUses is a call that needs a device resource; its Name is the resource
	// (clipboard for devices.paste, keyboard for devices.text).
	CheckUses = "uses"

	MaxChecks = 2000
)

// Check is one checkpoint, checkpoint.soft or assert call, or one call that moves to an
// app, found in a skill's code.
type Check struct {
	File string            `json:"file"`
	Line int               `json:"line,omitempty"`
	Kind string            `json:"kind"`
	Name string            `json:"name"`
	Args map[string]string `json:"args"`
}
