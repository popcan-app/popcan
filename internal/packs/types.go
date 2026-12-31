package packs

import (
	"context"
	"encoding/json"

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
	Code string `json:"code" enum:"tried-newer,language,authors,image,override,last-step,own-broken,away"`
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
	BackLoses []string              `json:"backLoses,omitempty" doc:"Files the owner changed after the last update. Go back brings their earlier state"`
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
	ID         string          `json:"id"`
	Slug       string          `json:"slug"`
	Source     string          `json:"source" doc:"The source it is made for"`
	SourceName string          `json:"sourceName"`
	Private    string          `json:"private,omitempty" doc:"The name of the private source this code came from, so that nobody shares it by mistake"`
	Working    bool            `json:"working,omitempty" doc:"It is being tried, cleaned and checked; ask again"`
	Ready      bool            `json:"ready,omitempty" doc:"Nothing is open: it can be sent and downloaded"`
	Failed     string          `json:"failed,omitempty" doc:"Why the last work on it did not end"`
	Digest     string          `json:"digest,omitempty" doc:"Of what was read here; send it back, so that nothing else is sent"`
	Header     packfile.Header `json:"header"`
	Readme     string          `json:"readme"`
	Recipe     string          `json:"recipe,omitempty"`

	Missing  []string        `json:"missing" doc:"Functions without a take"`
	Tried    []ShareTried    `json:"tried" doc:"What came of Try now"`
	Mattered []ShareMattered `json:"mattered" doc:"Runs that made no take, because a text that was replaced mattered. One of the texts goes into keep"`
	LeftOut  []string        `json:"leftOut" doc:"Tests that no longer pass with invented texts, so the pack goes without them"`
	Finds    []takes.Find    `json:"finds" doc:"What is still open"`
	Answers  []FindAnswer    `json:"answers"`
	Keep     []string        `json:"keep"`

	Stayed    []string           `json:"stayed" doc:"Texts and numbers of takes that were not replaced"`
	Constants []string           `json:"constants" doc:"Texts and long numbers that stand in the code"`
	Files     []string           `json:"files"`
	Problems  []packfile.Problem `json:"problems"`
	Look      []string           `json:"look"`
	Can       skills.Can         `json:"can"`
	Fork      *sources.Fork      `json:"fork,omitempty"`
	Agree     string             `json:"agree,omitempty" doc:"CLA.md, when it was not accepted yet"`
	Compare   string             `json:"compare,omitempty" doc:"The page where the owner asks the source to take it"`
}

type ShareTried struct {
	Function string `json:"function"`
	Error    string `json:"error,omitempty"`
}

type ShareMattered struct {
	Function string   `json:"function"`
	Why      string   `json:"why"`
	Texts    []string `json:"texts"`
}

// ShareEdit is what the owner answers before a share is sent. A nil field changes nothing.
type ShareEdit struct {
	Source  string           `json:"source,omitempty"`
	Answers []FindAnswer     `json:"answers,omitempty"`
	Keep    *[]string        `json:"keep,omitempty" doc:"All texts of takes that stay as they are"`
	Header  *packfile.Header `json:"header,omitempty" doc:"What people write in it counts; the version, the app and what was tried come from Popcan"`
	Readme  *string          `json:"readme,omitempty"`
	Recipe  *string          `json:"recipe,omitempty" doc:"The test.json of a server app: how a machine signs in, writes and reads"`
	Try     []ShareTry       `json:"try,omitempty" doc:"Functions to run once on the phone now. One that pays, sends or deletes stops before that"`
}

type ShareTry struct {
	Function string          `json:"function" doc:"slug#name"`
	Params   json.RawMessage `json:"params,omitempty"`
}

type FindAnswer struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Text    string `json:"text"`
	Do      string `json:"do" enum:"setting,replace,fine,ask" doc:"Setting and replace count for the text in every file, and for a secret for all of its kind. Only a text can become a setting; a secret is replaced. Ask takes an answer back"`
	Setting string `json:"setting,omitempty" doc:"The name of the new setting"`
}

type ShareSend struct {
	Agreed bool   `json:"agreed" doc:"The owner accepts CLA.md, when the share asks for it"`
	Digest string `json:"digest" doc:"Of the share the owner read"`
}

// Sharing makes a pack of the owner's own code.
type Sharing interface {
	Begin(ctx context.Context, slug string) (Share, error)
	Get(ctx context.Context, id string) (Share, error)
	Set(ctx context.Context, id string, in ShareEdit) (Share, error)
	Send(ctx context.Context, id string, in ShareSend) (Share, error)
	Zip(ctx context.Context, id string) ([]byte, error)
}
