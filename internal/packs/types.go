package packs

import (
	"context"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/packs/sources"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/takes"
)

type State string

const (
	Free    State = "free"
	Adding  State = "adding"
	Added   State = "added"
	Failed  State = "failed"
	Stopped State = "stopped"
)

type Row struct {
	Source     string          `json:"source"`
	SourceName string          `json:"sourceName"`
	Header     packfile.Header `json:"header"`
	Mark       string          `json:"mark" enum:"checked,community,source"`
	State      State           `json:"state" enum:"free,adding,added,failed,stopped"`
	Waiting    int             `json:"waiting,omitempty" doc:"The version that waits"`
	Fits       string          `json:"fits,omitempty" enum:",popcan,app,signer,processor,broken,withdrawn,refused"`
}

type Step struct {
	Name  string `json:"name" enum:"app,signer,settings,keys,land,server,signin,first,done"`
	State string `json:"state" enum:"waits,runs,asks,done,failed,skipped"`
	Code  string `json:"code,omitempty"`
}

type Change struct {
	Path     string `json:"path"`
	Mine     bool   `json:"mine"`
	New      bool   `json:"new"`
	Conflict bool   `json:"conflict"`
	Choice   string `json:"choice,omitempty" enum:",mine,new,joined"`
	// Why and Offers are for a conflict: what clashes, and the answers it takes.
	Why    string   `json:"why,omitempty" enum:",both,mine-deleted,new-deleted,both-added,folder-dropped,migrations,failing" doc:"What clashes: both changed the file, one deleted it, both added it, the new version drops its folder, both added steps to the database, or the two versions do not work together"`
	Offers []string `json:"offers,omitempty" enum:"mine,new,join" doc:"The answers this conflict takes"`
}

// Note is a line of the card that asks nothing.
type Note struct {
	Code string `json:"code" enum:"tried-newer,language,authors,image,override,last-step,own-broken"`
	What string `json:"what,omitempty"`
	Was  string `json:"was,omitempty"`
}

type View struct {
	Row
	Digest    string                `json:"digest"`
	Can       skills.Can            `json:"can"`
	CardHash  string                `json:"cardHash" doc:"Over the digest, can, wishes, changes and choices: what the owner says yes to"`
	Wishes    []spec.Wish           `json:"wishes,omitempty"`
	AppHere   string                `json:"appHere,omitempty"`
	Installed int                   `json:"installed,omitempty"`
	OwnSkill  bool                  `json:"ownSkill,omitempty"`
	Steps     []Step                `json:"steps,omitempty"`
	Settings  []skills.SkillSetting `json:"settings,omitempty"`
	Changes   []Change              `json:"changes,omitempty"`
	Failing   []string              `json:"failing,omitempty"`
	Files     []string              `json:"files"`
	Withdrawn *packfile.Withdrawal  `json:"withdrawn,omitempty"`
	Anyway    bool                  `json:"anyway,omitempty" doc:"It runs although the source took it back, because the owner said so"`
	Notes     []Note                `json:"notes,omitempty"`
	Problems  []packfile.Problem    `json:"problems,omitempty" doc:"Why a pack is not offered"`
	Back      int                   `json:"back,omitempty" doc:"The version Go back brings"`
	Gone      bool                  `json:"gone,omitempty" doc:"Its source does not offer it any more"`
}

type Yes struct {
	Digest   string            `json:"digest"`
	CardHash string            `json:"cardHash"`
	Settings map[string]any    `json:"settings,omitempty"`
	Choices  map[string]string `json:"choices,omitempty"`
	Replace  bool              `json:"replace,omitempty"`
}

type Share struct {
	ID       string             `json:"id"`
	Header   packfile.Header    `json:"header"`
	Missing  []string           `json:"missing" doc:"Functions without a take"`
	Finds    []takes.Find       `json:"finds"`
	Stayed   []string           `json:"stayed"`
	Problems []packfile.Problem `json:"problems"`
	Can      skills.Can         `json:"can"`
	Fork     *sources.Fork      `json:"fork,omitempty"`
	Agree    string             `json:"agree,omitempty" doc:"CLA.md, when it was not accepted yet"`
	Compare  string             `json:"compare,omitempty"`
}

// ShareEdit is what the owner answers before a share is sent. A nil field changes nothing.
type ShareEdit struct {
	Answers []FindAnswer     `json:"answers,omitempty"`
	Keep    []string         `json:"keep,omitempty" doc:"Texts of takes that stay as they are"`
	Header  *packfile.Header `json:"header,omitempty"`
}

type FindAnswer struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Text    string `json:"text"`
	Do      string `json:"do" enum:"setting,replace,fine"`
	Setting string `json:"setting,omitempty" doc:"The name of the new setting"`
}

// Sharing makes a pack of the owner's own code.
type Sharing interface {
	Begin(ctx context.Context, slug string) (Share, error)
	Get(ctx context.Context, id string) (Share, error)
	Set(ctx context.Context, id string, in ShareEdit) (Share, error)
	Send(ctx context.Context, id string, agreed bool) (Share, error)
	Zip(ctx context.Context, id string) ([]byte, error)
}
