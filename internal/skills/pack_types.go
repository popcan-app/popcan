package skills

import "github.com/popcan-app/popcan/internal/packs/packfile"

type CanLine struct {
	Kind string `json:"kind" enum:"pays,sends,deletes,pair,app,host,slot,skill,mcp,hook,right,page"`
	What string `json:"what"`
	To   string `json:"to,omitempty"`
	New  bool   `json:"new,omitempty"`
}

type Can struct {
	Hash      string    `json:"hash"`
	Lines     []CanLine `json:"lines"`
	Functions []string  `json:"functions"`
}

type PackLanding struct {
	Pack    string
	Message string
	Files   map[string]string // by path in the workspace; all of the merged state
	Delete  []string
	CanHash string
	Fresh   bool // the data of an own skill of that name is set aside
	// Replaced are the skills that had other files at the yes. What is left of them goes also when a server that stopped
	// halfway had their new files on main already.
	Replaced []string
}

type PackLanded struct {
	Commit   string
	Problems []CodeProblem
	Failed   []string
}

type PackOrigin struct {
	Pack       string            `json:"pack"`
	SourceName string            `json:"sourceName"`
	Version    int               `json:"version"`
	Authors    []packfile.Author `json:"authors"`
}

type SkillSetting struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Kind    string `json:"kind" enum:"text,number,switch,list,other"`
	Default any    `json:"default"`
	Value   any    `json:"value"`
	Changed bool   `json:"changed,omitempty"`
	Needed  bool   `json:"needed,omitempty"`
}
