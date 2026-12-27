package machines

import (
	"context"
	"database/sql"
	"errors"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

// MainJobs is the thing of the jobs that move Popcan itself.
const MainJobs = "popcan"

var (
	// ErrWord: the owner did not say that the other server is off.
	ErrWord = errors.New("machines: the owner has to say that the other server is off")
	// ErrLater: another Popcan took these servers over after the backup, and they say so with a proof.
	ErrLater = errors.New("machines: a later main server already has these machines")
	// ErrStore: no copy is known here, because the place that has them is missing.
	ErrStore = errors.New("machines: no copy of it is known here")
	// ErrMainMoves: Popcan itself moves now, so nothing else begins.
	ErrMainMoves = errors.New("machines: Popcan moves to another server")
	// ErrCopying: a backup is made or brought back now, and a move of Popcan would cut it.
	ErrCopying = errors.New("machines: a backup is made or brought back now")
	// ErrTaking: this server was made from a backup, and its owner has not said yet whether it takes over the others.
	ErrTaking = errors.New("machines: the other servers were not taken over yet")
)

type MainStep string

const (
	// MainChecks looks at both sides, MainPrepares gives the other one the ports of a server.
	MainChecks   MainStep = "check"
	MainPrepares MainStep = "prepare"
	MainWarms    MainStep = "warm"
	// MainFreezes stops everything this server does. From here to MainBegins nobody gives orders.
	MainFreezes MainStep = "freeze"
	MainLast    MainStep = "last"
	// MainSwitches is one write on the disk of the old server. Before it the old one goes on, after it the new one.
	MainSwitches MainStep = "switch"
	MainBegins   MainStep = "begin"
	// MainFollows waits until the others and the old server obey the new one.
	MainFollows MainStep = "follow"
)

// MainMoveSteps are the steps in their order.
var MainMoveSteps = []MainStep{MainChecks, MainPrepares, MainWarms, MainFreezes, MainLast, MainSwitches, MainBegins, MainFollows}

// MainTarget is a machine that could be the main one.
type MainTarget struct {
	Machine  string    `json:"machine"`
	Name     string    `json:"name" doc:"The owner's word for it"`
	Problems []Problem `json:"problems" doc:"What speaks against it"`
	Bytes    int64     `json:"bytes" doc:"What has to go over, 0 when that is not known"`
	Seconds  int64     `json:"seconds" doc:"How long the copy takes while everything runs, 0 when the line was never measured"`
	Pause    int64     `json:"pause" doc:"How long Popcan stands still, in seconds, 0 when that is not known"`
	// Panel is empty while nobody knows the address.
	Panel string `json:"panel" doc:"The address of the panel afterwards, empty when that is not known"`
	Same  bool   `json:"same" doc:"The panel keeps its address, because it goes along with a tunnel"`
}

// MainThing is a part of the owner's life that hangs on the address of the server.
type MainThing string

const (
	ThingAddress  MainThing = "address"
	ThingPasskeys MainThing = "passkeys"
	ThingSignIns  MainThing = "sign-ins"
	ThingClients  MainThing = "clients"
	ThingHooks    MainThing = "hooks"
	ThingGit      MainThing = "git"
	ThingCalls    MainThing = "calls"
	ThingBackups  MainThing = "backups"
	ThingAgents   MainThing = "agents"
)

// MainChange says what happens to it.
type MainChange struct {
	Thing MainThing `json:"thing" enum:"address,passkeys,sign-ins,clients,hooks,git,calls,backups,agents" doc:"clients are agents and apps with a token, hooks what other services send here, backups those on the disk of this server, agents the sign-ins of the agents that run here"`
	Fate  string    `json:"fate" enum:"goes,again,stays" doc:"goes along by itself, has to be set up again at the new address, or stays on the old server"`
}

// MainMove is a move of Popcan itself that runs, or the last one.
type MainMove struct {
	ID       string     `json:"id"`
	Step     MainStep   `json:"step" enum:"check,prepare,warm,freeze,last,switch,begin,follow"`
	Steps    []MainStep `json:"steps" doc:"All steps in their order"`
	Status   string     `json:"status" enum:"running,done,failed,back" doc:"back undid what it had begun"`
	Code     string     `json:"code" doc:"Why it failed or went back; while it runs, what it waits for"`
	Stopping bool       `json:"stopping"`
	From     string     `json:"from"`
	To       string     `json:"to"`
	Keep     bool       `json:"keep" doc:"The old server keeps its data for a way back"`
	Started  int64      `json:"started"`
	Ended    int64      `json:"ended"`
	Bytes    int64      `json:"bytes" doc:"What went over"`
	Total    int64      `json:"total" doc:"What has to go over, 0 when that is not known"`
}

// MainBefore is the server that was the main one before this.
type MainBefore struct {
	Machine string `json:"machine"`
	Name    string `json:"name"`
	Way     string `json:"way" enum:"move,loss"`
	Since   int64  `json:"since" doc:"Since when this server is the main one"`
	// Back is false after a loss: the way back there is the same move in the other direction, once it joined again.
	Back    bool  `json:"back" doc:"Popcan can go back to it with everything written since"`
	Keeps   bool  `json:"keeps" doc:"The data of its time as the main server still lies there"`
	ClearAt int64 `json:"clearAt" doc:"When that data is deleted by itself, 0 when it waits for the owner"`
	Heard   bool  `json:"heard" doc:"It knows that this server is the main one"`
}

type MainMoveState struct {
	Targets []MainTarget `json:"targets"`
	Changes []MainChange `json:"changes" doc:"What of the owner's life hangs on the address, when it changes"`
	Job     *MainMove    `json:"job,omitempty" doc:"The move that runs, else the last one"`
	Before  *MainBefore  `json:"before,omitempty" doc:"The server that was the main one before"`
}

// MainMover moves Popcan itself while both servers run. internal/machines/handover implements it.
type MainMover interface {
	State(ctx context.Context) (MainMoveState, error)
	// Move answers as soon as the job is written down. Without keep the old data is deleted once the new server has a good backup.
	Move(ctx context.Context, machine string, keep bool) (MainMove, error)
	// Stop is ErrNoWay from MainSwitches on.
	Stop(ctx context.Context) (MainMove, error)
	// Back is a Move to the server before, and ErrNoWay when that has nothing any more.
	Back(ctx context.Context) (MainMove, error)
	// Clear is the owner's word that all works: the old server deletes what it kept.
	Clear(ctx context.Context) error
}

// MainAside is what a server says of itself to anybody, also while it is not the main one and has no panel.
type MainAside struct {
	State string `json:"state" enum:"main,waits,frozen,given,begun,helps,replaced"`
	Step  string `json:"step" enum:",freeze,last,switch,begin,follow"`
	Since int64  `json:"since"`
	// Panel is told to anybody who opens the old address, as a redirect would.
	Panel string `json:"panel" doc:"Where the panel is now, empty when that is not known"`
	Code  string `json:"code" doc:"What it waits for. silent: the other server says nothing and was not asked to begin; asked: it was, and may be the main one already; restored: it was made from a backup and gives no orders before its owner says so"`
	Until int64  `json:"until,omitempty" doc:"With silent: when this server is the main one again by itself, in Unix seconds"`
}

// AsidePath is where a server answers a MainAside in each of its roles.
const AsidePath = "/api/v1/main-server/aside"

// AsideRestored is the code of a server made from a backup that did not take over.
const AsideRestored = "restored"

// MainTaking is how a server made from a backup takes over the machines of a lost one.
type MainTaking struct {
	State    string        `json:"state" enum:"none,asks,takes,taken,left" doc:"none: there is nothing to take over; asks: it waits for the owner and gives no orders"`
	Machine  string        `json:"machine" doc:"The lost server"`
	Name     string        `json:"name"`
	BackupAt int64         `json:"backupAt" doc:"When the backup was made"`
	Command  string        `json:"command" doc:"For a server that does not come by itself: what to run there"`
	Machines []MainFound   `json:"machines"`
	Things   []MainFinding `json:"things"`
	Lost     []string      `json:"lost" doc:"Where the lost server is looked for, to tell it that it is not the main one. Without any it goes on beside this one when it comes back"`
	Stores   []MainStore   `json:"stores" doc:"Places of its backups that are not used yet, so nothing comes back from them"`
	// Heard says that the lost server came back and knows it is not the main one.
	Heard bool `json:"heard" doc:"The lost server came back, heard of this one and turned itself off"`
}

// MainFound is a machine of the lost server.
type MainFound struct {
	Machine string `json:"machine"`
	Name    string `json:"name"`
	State   string `json:"state" enum:"away,here,taken,refuses" doc:"away: it has not come yet; here: it came and waits for the owner"`
	Code    string `json:"code" enum:",outdated,term,removed" doc:"Why it refuses"`
}

// MainFinding is a phone or an app, as the backup has it and as the machine has it.
type MainFinding struct {
	Machine string `json:"machine" doc:"Where it lies, or where the backup has it when it is missing"`
	Kind    string `json:"kind" enum:"phone,app"`
	ID      string `json:"id"`
	Title   string `json:"title" doc:"Display text, empty for one the backup does not know"`
	Fate    string `json:"fate" enum:"known,newer,elsewhere,older,unknown,missing" doc:"known: as in the backup; newer: changed after it; elsewhere: the backup has it on another server; unknown: made after the backup; missing: it was on the lost server or is gone; older: what an app left behind when it moved to the lost server, and a copy may be newer. It can be taken instead also after the copy is back"`
	Answer  string `json:"answer" enum:",take,leave" doc:"Empty while the owner has to say. What is known needs no answer. What is left is kept off and never deleted"`
	At      int64  `json:"at" doc:"How old it is: when the newest copy of a missing app was made, or when an older app was left behind. 0 when that is not known"`
	Back    string `json:"back" enum:",waits,comes,back,failed,none" doc:"How far a missing app is that main-taking-bring ordered back, or a phone that the owner wants back and that does not run yet (comes)"`
	Code    string `json:"code" doc:"Why it did not come back, one of the codes of server apps. side, while it waits: a server that has not come may have a newer one, and main-taking-answer brings the copy all the same. reads: what lies on another server may be newer, and the copies are still read. asks: that is newer than the copy, and the owner has to choose"`
	Copy    string `json:"copy" enum:",has,looks,waits,none" doc:"For a missing app: whether a copy is known. looks: the backups are still read. waits: one of their places is not used yet. none: all were read and there is none"`
}

// MainStore is a place of the lost server's backups.
type MainStore struct {
	ID      string `json:"id" doc:"For backups-places-accept"`
	Name    string `json:"name"`
	Looks   bool   `json:"looks" doc:"It is being taken over, which takes a minute or two"`
	Trouble string `json:"trouble" doc:"Why it is not used, one of the troubles of a place of backups. locked: the lost server was cut off there while it deleted, or another one works there"`
}

// MainFoundApp is what an app that was found would do here, from the plan the machine runs.
type MainFoundApp struct {
	Title  string      `json:"title" doc:"The app's own word, untrusted display text"`
	Images []string    `json:"images"`
	Wishes []spec.Wish `json:"wishes"`
}

// MainTaker takes over the machines of a main server that is lost. internal/machines/service implements it.
type MainTaker interface {
	Taking(ctx context.Context) (MainTaking, error)
	// TakeOver is the owner's word. Without off, that the lost server is off and stays off, it is ErrWord. It is ErrLater
	// while a machine obeys a later main server, unless the owner says again that this one is off too.
	TakeOver(ctx context.Context, off, again bool) (MainTaking, error)
	// GoWithout goes on without the machines of the backup. They are kept as removed ones.
	GoWithout(ctx context.Context) (MainTaking, error)
	// AnswerFinding says what becomes of one MainFinding.
	AnswerFinding(ctx context.Context, machine, kind, id string, take bool) (MainTaking, error)
	// BringApps orders every missing app back from its newest copy, one after another, and turns server apps on.
	BringApps(ctx context.Context) (MainTaking, error)
	// FoundApp says what an app that was found may do, before the owner takes it.
	FoundApp(ctx context.Context, machine, id string) (MainFoundApp, error)
}

// MainBusy is ErrMainMoves while Popcan moves. A move whose part was turned off holds up nothing.
func MainBusy(ctx context.Context, q *db.Queries) error {
	j, err := q.ServerJobLast(ctx, MainJobs)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || j.Status != "running" {
		return err
	}
	switch on, err := q.GetSetting(ctx, Setting); {
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return err
	case on != "true":
		return nil
	}
	return ErrMainMoves
}
