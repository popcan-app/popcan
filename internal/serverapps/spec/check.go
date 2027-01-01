package spec

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
)

var (
	appForm     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)
	serviceForm = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
	userForm    = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31}(:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,31})?$`)
	digestForm  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	sourceForm  = regexp.MustCompile(`^[a-z0-9][a-zA-Z0-9._:/-]{0,254}$`)
)

// ValidApp leaves out the names whose inner names the engine uses for the machine itself.
func ValidApp(name string) bool {
	return appForm.MatchString(name) && name != "containers" && name != "docker"
}

// The shared folders of a machine are copied under a name of their own, which ends as the name of no app does.
const (
	sharedName = "files-"
	sharedMain = "main"
	machineID  = "m_"
)

// SharedOf is the name of the shared folders of a machine, empty for that of the server.
func SharedOf(machine string) string {
	if machine == "" {
		return sharedName + sharedMain + "-"
	}
	return sharedName + strings.TrimPrefix(machine, machineID) + "-"
}

// SharedIn is the machine behind a name of SharedOf.
func SharedIn(name string) (machine string, ok bool) {
	rest, ok := strings.CutSuffix(strings.TrimPrefix(name, sharedName), "-")
	if !ok {
		return "", false
	}
	if rest == sharedMain {
		return "", SharedOf("") == name
	}
	machine = machineID + rest
	return machine, ids.Valid(machine, machineID) && SharedOf(machine) == name
}

const (
	awayName = "away-"
	// AwayID begins the id of an app that was put away.
	AwayID = "aw_"
)

// AwayOf is the name the copies of an app that was put away are kept under. No app has it, so another one can be installed
// under the name of this one.
func AwayOf(id string) string { return awayName + strings.TrimPrefix(id, AwayID) + "-" }

// AwayIn is the id behind a name of AwayOf.
func AwayIn(name string) (id string, ok bool) {
	rest, ok := strings.CutPrefix(name, awayName)
	if !ok {
		return "", false
	}
	id = AwayID + strings.TrimSuffix(rest, "-")
	return id, ids.Valid(id, AwayID) && AwayOf(id) == name
}

const (
	bucketName = "bucket-"
	// maxBucket leaves room for what the folder of the copies adds to the name.
	maxBucket = 32
)

var bucketForm = regexp.MustCompile(`^bucket-[a-z0-9][a-z0-9-]{1,30}[a-z0-9]-$`)

// BucketOf is the name the copies of a bucket are kept under, short enough for every place. Like that of shared folders it
// ends as the name of no app does.
func BucketOf(bucket string) string {
	if len(bucket) > maxBucket {
		sum := sha256.Sum256([]byte(bucket))
		bucket = bucket[:maxBucket-11] + "-" + hex.EncodeToString(sum[:5])
	}
	return bucketName + bucket + "-"
}

// IsBucket says that a name is one of BucketOf.
func IsBucket(name string) bool { return bucketForm.MatchString(name) }

// ValidCopied is a name copies are kept under.
func ValidCopied(name string) bool {
	_, shared := SharedIn(name)
	_, away := AwayIn(name)
	return shared || away || IsBucket(name) || ValidApp(name)
}

func ValidService(name string) bool { return serviceForm.MatchString(name) }

// ValidUser takes a user of an image, by name or number, with or without a group.
func ValidUser(name string) bool { return userForm.MatchString(name) }

// Fixed says that the image names a program that can never change.
func (i Image) Fixed() bool {
	return digestForm.MatchString(i.Digest) && sourceForm.MatchString(i.Source)
}

// MaxGrace is the longest a service may take to end.
const MaxGrace = 10 * time.Minute

const MaxConnections = 20

// Check says whether a machine may run the plan, whoever sends it. It is a second lock behind the reader of the file:
// an image without a digest, a path out of the app's folders or a service without limits never runs.
func Check(p Plan) error {
	if !appForm.MatchString(p.App) || len(p.Services) == 0 || len(p.Order) != len(p.Services) ||
		!p.firstOK() || !p.partsOK() || !p.pagesOK() || !p.wantedOK() {
		return ErrPlan
	}
	folders := map[string]bool{}
	for _, f := range p.Folders {
		if f.Kind != Own && f.Kind != Shared || !below(f.Name) {
			return ErrPlan
		}
		folders[string(f.Kind)+":"+f.Name] = true
	}
	started := map[string]bool{}
	for _, name := range p.Order {
		s, ok := p.Service(name)
		if !ok || started[name] {
			return ErrPlan
		}
		for _, n := range s.Needs {
			if _, there := p.Service(n.Service); there && !started[n.Service] || !there && !n.Optional {
				return ErrPlan
			}
		}
		started[name] = true
		if !s.runs(p, folders) {
			return ErrPlan
		}
	}
	if len(p.Connect) > MaxConnections || !p.filesOK(folders) || !storageOK(p) || len(p.SignInFaults()) > 0 {
		return ErrPlan
	}
	for i, c := range p.Connect {
		if !started[c.From] || !appForm.MatchString(c.App) || c.App == p.App || !serviceForm.MatchString(c.Service) || slices.Contains(p.Connect[:i], c) {
			return ErrPlan
		}
	}
	if p.Takes != "" && !p.CanTake(p.Takes) {
		return ErrPlan
	}
	if w := p.Web; w != nil && (!started[w.Service] || w.Port < 1 || w.Port > 65535) {
		return ErrPlan
	}
	return nil
}

// CanTake says that new files may be put into a folder: it is the app's own, a service writes in it and it holds no database.
func (p Plan) CanTake(folder string) bool {
	if folder == "." || !below(folder) || !slices.ContainsFunc(p.Folders, func(f Folder) bool { return f.Kind == Own && f.Name == folder }) {
		return false
	}
	writes := false
	for _, s := range p.Services {
		for _, m := range s.Mounts {
			if m.Kind == FromOwn && m.Name == folder {
				if DatabaseKind(s.Image.Source) != "" {
					return false
				}
				writes = writes || !m.ReadOnly
			}
		}
	}
	return writes
}

func (s Service) runs(p Plan, folders map[string]bool) bool {
	l := s.Limits
	if !serviceForm.MatchString(s.Name) || !s.Image.Fixed() || s.isPopcan() ||
		l.Memory <= 0 || l.MemoryAndSwap != l.Memory || l.Processes <= 0 || l.MilliCPU < 0 || l.SharedMemory < 0 || l.Reserved < 0 || l.Reserved > l.Memory || l.Soft < 0 || l.Soft > l.Memory ||
		s.Stop.Grace < 0 || s.Stop.Grace > MaxGrace {
		return false
	}
	var targets []string
	for _, m := range s.Mounts {
		if !mountable(m.Target) || slices.Contains(targets, m.Target) {
			return false
		}
		targets = append(targets, m.Target)
		switch m.Kind {
		case FromOwn, FromShared:
			if !folders[string(m.Kind)+":"+m.Name] {
				return false
			}
		case FromConfig:
			if !slices.ContainsFunc(p.Configs, func(c Config) bool { return c.Name == m.Name }) {
				return false
			}
		case FromFiles:
			if !m.ReadOnly || len(FilesAt(p.Files, m.Name)) == 0 {
				return false
			}
		case FromMemory:
		default:
			return false
		}
	}
	return true
}

// isPopcan says that a service would be found where the app looks for Popcan.
func (s Service) isPopcan() bool {
	is := func(name string) bool { return strings.EqualFold(strings.TrimSuffix(name, "."), PopcanHost) }
	return is(s.Name) || slices.ContainsFunc(s.Names, is) || slices.ContainsFunc(s.Hosts, func(h Host) bool { return is(h.Name) })
}

func below(name string) bool {
	return name == "." || name != "" && len(name) <= 200 && path.Clean(name) == name && name[0] != '/' && name != ".." &&
		!strings.HasPrefix(name, "../") && !strings.ContainsAny(name, "\\:\x00")
}

func mountable(target string) bool {
	if len(target) < 2 || target[0] != '/' || path.Clean(target) != target || strings.ContainsAny(target, ":\x00") {
		return false
	}
	for _, d := range []string{"/proc", "/sys", "/dev"} {
		if target == d || strings.HasPrefix(target, d+"/") && !strings.HasPrefix(target, "/dev/shm") {
			return false
		}
	}
	return true
}
