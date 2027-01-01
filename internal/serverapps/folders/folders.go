// Package folders makes, shares, measures, checks and removes the folders of server apps, without following a link. An
// app writes into them, so any name below may be one. It runs in a container of its own in the apps' engine.
package folders

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

// Where the container has what it works on.
const (
	// Root holds Apps and Shared, for a job that moves files between them.
	Root   = "/apps"
	Apps   = "/apps/data"
	Shared = "/apps/shared"
	// Files has the versions of the owner's own files, one folder for each: <app>/<version>.
	Files = "/apps/files"
	// Filled is where the values of files are, by number.
	Filled = "/run/popcan-fill"
	Doors  = "/doors"
	Images = "/images"
)

var (
	ErrLink  = errors.New("folders: a link is in the way")
	ErrUser  = errors.New("folders: the image has no such user")
	ErrOther = errors.New("folders: another folder is mounted")
	ErrJob   = errors.New("folders: not a job")
	ErrNone  = errors.New("folders: it is not there")
	ErrThere = errors.New("folders: something of this name is there")
	// ErrPart is a part that does not begin where the last one ended, or an end before the last one.
	ErrPart = errors.New("folders: not the next part")
	ErrFull = errors.New("folders: the disk is full")
	// ErrAway is a folder of the apps that does not lie on the disk of the job.
	ErrAway = errors.New("folders: the disk is not there")
)

// User is a user or `user:group` by number or name. A name is looked up in the image with this number.
type User struct {
	Name  string `json:"name"`
	Image int    `json:"image"`
}

// Folder is a path below Apps or Shared.
type Folder struct {
	Shared bool   `json:"shared,omitempty"`
	Path   string `json:"path"`
	Owner  User   `json:"owner"`
}

// Share lets a user into a shared folder and into all that is in it now and later.
type Share struct {
	Path  string `json:"path"`
	User  User   `json:"user"`
	Write bool   `json:"write"`
}

// Mounted is a folder that has to be mounted in the container whose first process is 1 here.
type Mounted struct {
	Shared bool   `json:"shared,omitempty"`
	Files  bool   `json:"files,omitempty"`
	Path   string `json:"path"`
}

type Job struct {
	// Device is the number of the file system that Apps and all mounted below it have to lie on, as mountinfo has it. Without
	// it any will do.
	Device string `json:"device,omitempty"`

	Make    []Folder  `json:"make,omitempty"`
	Share   []Share   `json:"share,omitempty"`
	Door    string    `json:"door,omitempty"`
	Mounted []Mounted `json:"mounted,omitempty"`
	Remove  string    `json:"remove,omitempty"`
	// Unshare deletes shared folders with what is in them.
	Unshare []string `json:"unshare,omitempty"`
	// Look asks what is there of the places of images, Seed fills the folders for them.
	Look    *Look  `json:"look,omitempty"`
	Seed    []Seed `json:"seed,omitempty"`
	Measure bool   `json:"measure,omitempty"`
	// Own reads a Version and what is in its files from the standard input, the files in their order.
	Own bool `json:"own,omitempty"`
	// Data is something in the own folder of an app, done for its owner. A part is read from the standard input.
	Data *Data `json:"data,omitempty"`
	// Erase empties all three places.
	Erase bool `json:"erase,omitempty"`

	// Fresh makes a folder beside those of the apps anew, Drop removes one, Besides all that lie beside that of a name
	// but Spare.
	Fresh   string `json:"fresh,omitempty"`
	Drop    string `json:"drop,omitempty"`
	Besides string `json:"besides,omitempty"`
	Spare   string `json:"spare,omitempty"`
	// Put writes a small file, Fill one from the standard input, Get reads one.
	Put  *Text  `json:"put,omitempty"`
	Fill string `json:"fill,omitempty"`
	Get  string `json:"get,omitempty"`
	// Plain are files that have to be there and to be no links.
	Plain []string `json:"plain,omitempty"`
	// There asks which of these folders are there. A link is none.
	There []string `json:"there,omitempty"`
	// Lite copies the SQLite databases of folders, Place puts such copies where they came from.
	Lite  *Lite   `json:"lite,omitempty"`
	Place *Placed `json:"place,omitempty"`
	// Mark notes which folders a Swap puts in place.
	Mark *Swap `json:"mark,omitempty"`
	Swap *Swap `json:"swap,omitempty"`
	// Settle moves files that lie beside into the shared folders. Both have to be in one mount.
	Settle *Settled `json:"settle,omitempty"`
	// Hand puts a file from the standard input into a folder an app watches, Handed waits until it is gone from there.
	Hand   *Handed `json:"hand,omitempty"`
	Handed *Handed `json:"handed,omitempty"`
}

// Handed is a file for the app. Folder is a path below Apps. It is written under a hidden name that starts with
// HandedPrefix and gets its own one when it is whole, so that the app never sees half of it.
type Handed struct {
	Folder string        `json:"folder"`
	Name   string        `json:"name"`
	Wait   time.Duration `json:"wait,omitempty"`
}

const (
	HandedPrefix = ".popcan-"
	maxHandName  = 180
	maxHandTries = 1000
)

// HandName is a name an app sees as a usual file: one part, printable, not hidden and not too long.
func HandName(s string) string {
	s = strings.Map(func(c rune) rune {
		if c == '/' || c == '\\' || c == utf8.RuneError || !unicode.IsPrint(c) {
			return -1
		}
		return c
	}, s)
	s = strings.TrimLeft(strings.TrimSpace(s), ". ")
	ext := path.Ext(s)
	if len(ext) > 20 {
		ext = ""
	}
	stem := strings.TrimSuffix(s, ext)
	for len(stem)+len(ext) > maxHandName {
		_, n := utf8.DecodeLastRuneInString(stem)
		stem = stem[:len(stem)-n]
	}
	if ext == "" {
		stem = strings.TrimSpace(stem)
	}
	if stem == "" {
		stem = "file"
	}
	return stem + ext
}

func handTry(name string, n int) string {
	if n == 0 {
		return name
	}
	ext := path.Ext(name)
	return strings.TrimSuffix(name, ext) + " (" + strconv.Itoa(n) + ")" + ext
}

// Data is run.DataOrder with its part on another way.
type Data struct {
	App string `json:"app"`
	run.DataOrder
	Length int64 `json:"length,omitempty"`
}

// Version is one set of the owner's own files of an app. It is written once and never changed after that.
type Version struct {
	App string `json:"app"`
	// Name is empty for an app without such files. Every version but this one and those of Keep goes.
	Name  string    `json:"name,omitempty"`
	Keep  []string  `json:"keep,omitempty"`
	Files []OwnFile `json:"files,omitempty"`
	// Start are the copies the app gets of them, each only while nothing is there.
	Start []OwnCopy `json:"start,omitempty"`
}

type OwnFile struct {
	Path string `json:"path"`
	Sum  string `json:"sum"`
	Size int64  `json:"size"`
	Run  bool   `json:"run,omitempty"`
	// Fill is the number of its text below Filled, from 1, for a copy.
	Fill int `json:"fill,omitempty"`
}

type OwnCopy struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Clash ends the name of what could not take its place.
const Clash = ".restored"

// Settled is a folder below Apps whose files go into the shared folder Into, "." for all of them. What is there stays,
// unless Over is set: then a file takes the place of a file of the same name. Where a file and a folder have one name, the
// one of the copy goes beside it with Clash at its end.
type Settled struct {
	From string `json:"from"`
	Into string `json:"into"`
	Over bool   `json:"over,omitempty"`
}

// Place is a path in the image with this number, or in another folder below Images.
type Place struct {
	In   string `json:"in"`
	Path string `json:"path"`
}

// Look asks which of the places are no folders but something else, and what lies in Dir, two levels deep.
type Look struct {
	Places []Place `json:"places,omitempty"`
	Dir    string  `json:"dir,omitempty"`
}

// Seed copies all of a place into a folder of an app, with owners and rights, but only while that folder is empty. It is
// there whole or not at all.
type Seed struct {
	From Place  `json:"from"`
	To   string `json:"to"`
}

type Text struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

// Lite looks through folders of an app and writes a copy of each database below Into.
type Lite struct {
	App     string   `json:"app"`
	Folders []string `json:"folders"`
	Into    string   `json:"into"`
	// Skip are folders below those that are not looked through.
	Skip []string `json:"skip,omitempty"`
}

// LiteFile is a database by its path in the app's folder and the number of its copy.
type LiteFile struct {
	Path string `json:"path"`
	Copy string `json:"copy"`
}

type Placed struct {
	App   string     `json:"app"`
	From  string     `json:"from"`
	Files []LiteFile `json:"files"`
}

// Swap exchanges the folder of an app with Beside. Left are folders in it that stay with the app.
type Swap struct {
	App    string   `json:"app"`
	Beside string   `json:"beside"`
	Left   []string `json:"left,omitempty"`
	Back   bool     `json:"back,omitempty"`
	// Look only answers whether the new folders are in place.
	Look bool `json:"look,omitempty"`
}

type Result struct {
	// Error is one of the words of Fault.
	Error  string           `json:"error,omitempty"`
	Apps   map[string]int64 `json:"apps,omitempty"`
	Shared map[string]int64 `json:"shared,omitempty"`
	Text   string           `json:"text,omitempty"`
	Lite   []LiteFile       `json:"lite,omitempty"`
	In     bool             `json:"in,omitempty"`
	// Other are the places of Look that are no folders, Names what lies in its Dir, or what is there of There.
	Other []Place  `json:"other,omitempty"`
	Names []string `json:"names,omitempty"`
	// Seeded are the folders that got something from Seed.
	Seeded []string        `json:"seeded,omitempty"`
	Data   *run.DataAnswer `json:"data,omitempty"`
}

var faults = map[string]error{"link": ErrLink, "user": ErrUser, "other": ErrOther, "job": ErrJob, "none": ErrNone, "there": ErrThere, "part": ErrPart, "full": ErrFull, "away": ErrAway}

// Fault is the error behind the word of a result.
func (r Result) Fault() error {
	if r.Error == "" {
		return nil
	}
	if err := faults[r.Error]; err != nil {
		return err
	}
	return errors.New("folders: it did not work")
}

func word(err error) string {
	if err == nil {
		return ""
	}
	for w, e := range faults {
		if errors.Is(err, e) {
			return w
		}
	}
	return "failed"
}

func Decode(s string) (Job, error) {
	var j Job
	d := json.NewDecoder(strings.NewReader(s))
	d.DisallowUnknownFields()
	if d.Decode(&j) != nil {
		return Job{}, ErrJob
	}
	return j, nil
}

// Within says that a folder is one of others or lies below one.
func Within(name string, others []string) bool {
	return slices.ContainsFunc(others, func(o string) bool { return o == "." || name == o || strings.HasPrefix(name, o+"/") })
}

// Chunk frames a part of what Fill reads. An empty one is the end: without it the file is not whole.
func Chunk(b []byte) []byte {
	return append(binary.BigEndian.AppendUint32(make([]byte, 0, len(b)+4), uint32(len(b))), b...)
}

// parts takes a path that climbs nowhere. "." has none.
func parts(p string) ([]string, error) {
	if p == "." {
		return nil, nil
	}
	out := strings.Split(p, "/")
	for _, x := range out {
		if x == "" || x == "." || x == ".." || strings.ContainsRune(x, 0) {
			return nil, ErrJob
		}
	}
	return out, nil
}

// who finds the numbers of a user in the files of an image.
func who(name string, passwd, group []byte) (uid, gid int, err error) {
	user, grp, grouped := strings.Cut(name, ":")
	if user == "" {
		user = "0"
	}
	if uid, err = number(user); err != nil {
		uid = -1
	}
	for l := range strings.Lines(string(passwd)) {
		f := strings.Split(strings.TrimSpace(l), ":")
		if len(f) < 4 || uid < 0 && f[0] != user || uid >= 0 && f[2] != strconv.Itoa(uid) {
			continue
		}
		u, err1 := number(f[2])
		g, err2 := number(f[3])
		if err1 != nil || err2 != nil {
			return 0, 0, ErrUser
		}
		uid, gid = u, g
		break
	}
	if uid < 0 {
		return 0, 0, ErrUser
	}
	if !grouped {
		return uid, gid, nil
	}
	if gid, err = number(grp); err == nil {
		return uid, gid, nil
	}
	for l := range strings.Lines(string(group)) {
		if f := strings.Split(strings.TrimSpace(l), ":"); len(f) >= 3 && f[0] == grp {
			if gid, err = number(f[2]); err == nil {
				return uid, gid, nil
			}
		}
	}
	return 0, 0, ErrUser
}

func number(s string) (int, error) {
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n > 1<<20 {
		return 0, ErrUser
	}
	return int(n), nil
}

type mountLine struct{ device, root, at string }

// mounts reads the lines of mountinfo.
func mounts(b []byte) []mountLine {
	var out []mountLine
	for l := range strings.Lines(string(b)) {
		if f := strings.Fields(l); len(f) >= 5 {
			out = append(out, mountLine{f[2], unescape(f[3]), unescape(f[4])})
		}
	}
	return out
}

func unescape(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

// lieOn looks at what the kernel mounted. A folder that is there proves nothing: the one of a disk that is away may be looked
// for on another.
func lieOn(device string, here []mountLine) error {
	some := false
	for _, m := range here {
		if m.at == Apps || strings.HasPrefix(m.at, Apps+"/") {
			if m.device != device {
				return ErrAway
			}
			some = true
		}
	}
	if !some {
		return ErrAway
	}
	return nil
}

// same says whether each folder is mounted, by what the kernel mounted and not by its name. Where it is mounted says
// nothing: a link of the image can be on the way there.
func same(want []Mounted, here, there []mountLine) error {
	there = slices.Clone(there)
	for _, w := range want {
		base := Apps
		switch {
		case w.Files:
			base = Files
		case w.Shared:
			base = Shared
		}
		i := slices.IndexFunc(here, func(m mountLine) bool { return m.at == base })
		if i < 0 {
			return ErrOther
		}
		b := here[i]
		root := strings.TrimSuffix(b.root, "/")
		if w.Path != "." {
			root += "/" + w.Path
		}
		if root == "" {
			root = "/"
		}
		if i = slices.IndexFunc(there, func(m mountLine) bool { return m.device == b.device && m.root == root }); i < 0 {
			return ErrOther
		}
		there = slices.Delete(there, i, i+1)
	}
	return nil
}
