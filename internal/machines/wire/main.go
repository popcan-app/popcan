package wire

import (
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/netip"
	"path"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const (
	// MainGround makes the machine ready to be the main one: it asks its root for the ports of a server and goes on helping.
	MainGround Kind = "main.ground"
	// MainFetch brings the data of the main machine here, as often as wanted. The last time is after that one stands still.
	MainFetch Kind = "main.fetch"
	// MainDrop deletes what was brought. Its answer is a promise on the disk that the machine never begins this job, so the
	// main machine may go on after it. A machine that began already refuses it as devices.ErrState.
	MainDrop Kind = "main.drop"
	// MainBegin makes the machine the main one. It answers once that is on its disk.
	MainBegin Kind = "main.begin"
	// MainClear deletes what a machine keeps of the time when it was the main one.
	MainClear Kind = "main.clear"

	// AskAppPlan answers the plan of an app here, which has no value of a secret.
	AskAppPlan Kind = "app.plan"
)

const (
	// PortMain is where the main machine gives its data to the one that takes its place, and to no other.
	PortMain = 7440
	// MainListPath answers a MainList and MainFilePath the bytes of one file from the offset on: ?job=&after= and ?job=&name=&from=&most=.
	MainListPath = "/v1/main/list"
	MainFilePath = "/v1/main/file"
	// NewerPath is at the panel's address. It takes a Newer and answers a HeardNewer, or 404 to one that proves nothing.
	NewerPath = "/machines/newer"

	MaxMainFiles = 1000
	maxFileName  = 1024
)

// MainGrounds is what the machine that takes the place needs to know at first.
type MainGrounds struct {
	Job string `json:"job"`
	// Digest is the image the main machine runs. Another one could change the data so that there is no way back.
	Digest string `json:"digest"`
}

func (g MainGrounds) Check() error {
	if !ids.Valid(g.Job, JobID) {
		return ErrMessage
	}
	return Update{Digest: g.Digest}.Check()
}

type MainFetches struct {
	Job  string `json:"job"`
	Last bool   `json:"last"`
}

func (f MainFetches) Check() error { return jobAlone(f.Job) }

type MainDrops struct {
	Job string `json:"job"`
}

func (d MainDrops) Check() error { return jobAlone(d.Job) }

func jobAlone(job string) error {
	if !ids.Valid(job, JobID) {
		return ErrMessage
	}
	return nil
}

// MainCopied is what MainFetch answers. Sum is that of the whole list and is there after the last one alone, when the
// machine opened the database and the Stash as well.
type MainCopied struct {
	Files int64  `json:"files"`
	Bytes int64  `json:"bytes"`
	Sum   string `json:"sum"`
	// Addresses are where the machine is found once it is the main one.
	Addresses Addresses `json:"addresses"`
}

func (c MainCopied) Check() error {
	if c.Files < 0 || c.Bytes < 0 || c.Sum != "" && !hashed(c.Sum) {
		return ErrMessage
	}
	return c.Addresses.Check()
}

// MainBegins has the new Term, made by the machine that gives the role away. The order itself carries the old one.
type MainBegins struct {
	Job  string `json:"job"`
	Sum  string `json:"sum"`
	Term Term   `json:"term"`
	// Was is the machine that was the main one, with the key and the address it has as a helper.
	Was     string     `json:"was"`
	Key     Key        `json:"key"`
	Address netip.Addr `json:"address"`
	// Keep leaves the old data for a way back.
	Keep bool `json:"keep"`
}

func (b MainBegins) Check() error {
	if !ids.Valid(b.Job, JobID) || !hashed(b.Sum) || !ValidMachine(b.Was) || b.Key.IsZero() || !Helper(b.Address) {
		return ErrMessage
	}
	return b.Term.Check()
}

type MainClears struct{}

func (MainClears) Check() error { return nil }

// MainSide is how far a machine is with being, or having been, the main one. State is one of internal/machines/role.
type MainSide struct {
	State string `json:"state"`
	Job   string `json:"job"`
	// Ready says that root gave it the ports of a server.
	Ready bool `json:"ready"`
	// Code says why it could not begin.
	Code string `json:"code"`
	// Keeps says that the data of its time as the main one still lies there.
	Keeps bool `json:"keeps"`
	// After is the machine that got the role from this one in a move.
	After string `json:"after,omitempty"`
	// Addresses are where the machine is found once it is the main one, as far as it is Ready.
	Addresses Addresses `json:"addresses,omitzero"`
}

func (s *MainSide) ok() bool {
	return s == nil || word(s.State, 16) && word(s.Code, 32) && (s.Job == "" || ids.Valid(s.Job, JobID)) && (s.After == "" || ValidMachine(s.After)) && s.Addresses.Check() == nil
}

// MainFile is one file of the data of a main machine, named from its data folder on.
type MainFile struct {
	Name string `json:"name"`
	// Folder is there for a folder, also an empty one: a git repository is none without some of them.
	Folder bool  `json:"folder"`
	Size   int64 `json:"size"`
	// Sum is empty for a folder, and while the main machine still runs and the file may change.
	Sum string `json:"sum"`
	// Changed is when, in nanoseconds of Unix time, 0 for a folder.
	Changed int64 `json:"changed"`
}

// MainList is a part of the list, sorted by name. More says that the next part begins after the last name.
type MainList struct {
	Files []MainFile `json:"files"`
	More  bool       `json:"more"`
}

func (l MainList) Check() error {
	if l.Files == nil || len(l.Files) > MaxMainFiles || l.More && len(l.Files) == 0 {
		return ErrMessage
	}
	last := ""
	for _, f := range l.Files {
		if !fileName(f.Name) || f.Name <= last || f.Size < 0 || f.Sum != "" && !hashed(f.Sum) || f.Folder && (f.Size != 0 || f.Sum != "") {
			return ErrMessage
		}
		last = f.Name
	}
	return nil
}

func fileName(n string) bool {
	return n != "" && n != "." && n != ".." && word(n, maxFileName) && path.Clean(n) == n && !path.IsAbs(n) && !strings.HasPrefix(n, "../") && !strings.Contains(n, `\`)
}

// Newer tells a main machine that came back that another one took over. Whoever holds the main key alone can make it.
type Newer struct {
	Term  Term   `json:"term"`
	Panel string `json:"panel"`
	Proof string `json:"proof"`
}

func (n Newer) Check() error {
	if !word(n.Panel, 512) || !word(n.Proof, 64) || n.Proof == "" {
		return ErrMessage
	}
	return n.Term.Check()
}

func (p PrivateKey) SayNewer(t Term, panel string) Newer {
	return Newer{Term: t, Panel: panel, Proof: p.newer("popcan main newer", t, panel)}
}

// ProvesNewer says that the message was made with this key and is of a term after last.
func (p PrivateKey) ProvesNewer(n Newer, last int64) bool {
	return p.Proves(n.Term) && n.Term.Number > last && sealed(n.Proof, p.newer("popcan main newer", n.Term, n.Panel))
}

// HeardNewer is the answer of a server that wrote down that it is not the main one any more. Whoever has its address now
// cannot make it.
type HeardNewer struct {
	Proof string `json:"proof"`
}

func (h HeardNewer) Check() error {
	if h.Proof == "" || !word(h.Proof, 64) {
		return ErrMessage
	}
	return nil
}

func (p PrivateKey) HearNewer(n Newer) HeardNewer {
	return HeardNewer{Proof: p.newer("popcan main heard", n.Term, n.Proof)}
}

func (p PrivateKey) WasHeard(n Newer, h HeardNewer) bool {
	return sealed(h.Proof, p.HearNewer(n).Proof)
}

func (p PrivateKey) newer(what string, t Term, panel string) string {
	if p.open == nil {
		return ""
	}
	b := p.open()
	key, err := hkdf.Key(sha256.New, b[:], nil, what, sha256.Size)
	if err != nil {
		return ""
	}
	h := hmac.New(sha256.New, key)
	h.Write([]byte(strconv.FormatInt(t.Number, 10) + "\x00" + t.Proof + "\x00" + panel))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func (q Question) checkPlan() error {
	if q.Logs != nil || !spec.ValidApp(q.App) {
		return ErrMessage
	}
	return nil
}
