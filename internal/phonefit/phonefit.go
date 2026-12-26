// Package phonefit makes the data of a phone that is off fit another type of processor, without Android.
package phonefit

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const (
	// Data is where the container has the data of the phone.
	Data = "/data"
	// Drop is where files for Swap wait, in the shared storage of the phone and named by File.
	Drop = ".popcan-move"
	// Kept is where the container has the files that a job with Save put aside, outside the data.
	Kept = "/kept"

	// MaxSwaps is how many files one job may bring.
	MaxSwaps = 500
	// MaxAnswer is the longest Report there can be.
	MaxAnswer = 4 << 20
)

var (
	ErrJob = errors.New("phonefit: not a job")
	// ErrSwap: a file for an app is not there, or is not the one that was promised.
	ErrSwap = errors.New("phonefit: a file for an app is not the right one")
	// ErrArch: only amd64 and arm64 run a phone.
	ErrArch = errors.New("phonefit: no phone runs on this processor")
)

// Fate is what happens to an app when the phone goes to the other processor.
type Fate string

const (
	// Runs needs nothing: the app has no code for a processor, or its file has code for both.
	Runs Fate = "runs"
	// Swapped gets the file for the other processor in its place.
	Swapped Fate = "swapped"
	// Off is switched off and keeps its data until a fitting file is installed over it.
	Off Fate = "off"
)

// App is one app that is not part of the phone's image.
type App struct {
	Package string `json:"package"`
	Code    int64  `json:"code"`
	// Signers are SHA-256 digests of the certificates, ABIs what its files have code for.
	Signers []string `json:"signers"`
	ABIs    []string `json:"abis"`
	Fate    Fate     `json:"fate"`
}

// Swap is the file for an app: its digest is also its name in Drop. Code is the version the app had when the file was
// chosen, and an app that has another one by now does not get it.
type Swap struct {
	Package string `json:"package"`
	Code    int64  `json:"code"`
	SHA256  string `json:"sha256"`
}

// File is the name of a swap in Drop.
func (s Swap) File() string { return s.SHA256 + ".apk" }

// Job is one run. With Look nothing is changed, and the report says what would be.
type Job struct {
	Look bool `json:"look,omitempty"`
	// Arch is the processor to fit, amd64 or arm64.
	Arch  string `json:"arch"`
	Swaps []Swap `json:"swaps,omitempty"`
	// Save changes nothing in the data and puts the files of the apps in Kept aside. The job that fits the data then gives
	// them back to these apps in place of others of the same version and signer.
	Save bool     `json:"save,omitempty"`
	Kept []string `json:"kept,omitempty"`
}

type Report struct {
	// Was is the processor the data was made for, empty when no app says.
	Was     string `json:"was"`
	Changed bool   `json:"changed"`
	Apps    []App  `json:"apps"`
	// Error is a word of Fault.
	Error string `json:"error,omitempty"`
}

var faults = map[string]error{"format": ErrFormat, "job": ErrJob, "swap": ErrSwap, "arch": ErrArch}

// Fault is the error behind the word of a report.
func (r Report) Fault() error {
	if r.Error == "" {
		return nil
	}
	if err := faults[r.Error]; err != nil {
		return err
	}
	return errors.New("phonefit: it did not work")
}

func word(err error) string {
	for w, e := range faults {
		if errors.Is(err, e) {
			return w
		}
	}
	return "failed"
}

func abiOf(arch string) string {
	switch arch {
	case "amd64":
		return "x86_64"
	case "arm64":
		return "arm64-v8a"
	}
	return ""
}

func archOf(abi string) string {
	switch abi {
	case "x86_64", "x86":
		return "amd64"
	case "arm64-v8a", "armeabi-v7a", "armeabi":
		return "arm64"
	}
	return ""
}

// folder is what Android calls the folder of an app's unpacked libraries.
func folder(arch string) string {
	if arch == "amd64" {
		return "x86_64"
	}
	return arch
}

func digest(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && s == strings.ToLower(s)
}

func (j Job) Check() error {
	if abiOf(j.Arch) == "" {
		return ErrArch
	}
	if len(j.Swaps) > MaxSwaps || len(j.Kept) > MaxSwaps || j.Save && (j.Look || len(j.Swaps) > 0) {
		return ErrJob
	}
	seen := map[string]bool{}
	for _, s := range j.Swaps {
		if seen[s.Package] || !name(s.Package) || !digest(s.SHA256) {
			return ErrJob
		}
		seen[s.Package] = true
	}
	for _, p := range j.Kept {
		if seen[p] || !name(p) {
			return ErrJob
		}
		seen[p] = true
	}
	return nil
}

func name(pkg string) bool {
	return pkg != "" && len(pkg) <= 255 && !strings.ContainsFunc(pkg, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '.' && r != '_'
	})
}

// Decode reads a job as the container gets it.
func Decode(s string) (Job, error) {
	var j Job
	d := json.NewDecoder(strings.NewReader(s))
	d.DisallowUnknownFields()
	if d.Decode(&j) != nil {
		return Job{}, ErrJob
	}
	return j, j.Check()
}

// Read takes what a container or another machine answered.
func Read(b []byte) (Report, error) {
	var r Report
	if len(b) > MaxAnswer || json.Unmarshal(b, &r) != nil {
		return Report{}, ErrFormat
	}
	return r, r.Check()
}

// Check is ErrFormat for a report no container makes, else its Fault.
func (r Report) Check() error {
	if len(r.Apps) > maxApps {
		return ErrFormat
	}
	for _, a := range r.Apps {
		if !name(a.Package) || !slices.Contains([]Fate{Runs, Swapped, Off}, a.Fate) || len(a.Signers) > 32 || len(a.ABIs) > 16 ||
			slices.ContainsFunc(a.Signers, func(s string) bool { return !digest(s) }) || slices.ContainsFunc(a.ABIs, func(s string) bool { return !abi(s) }) {
			return ErrFormat
		}
	}
	return r.Fault()
}

func abi(s string) bool {
	return s != "" && len(s) <= 32 && !strings.ContainsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-'
	})
}

// Run is what the container does. Its answer is always a report.
func Run(dir, kept string, j Job) Report {
	r, err := run(dir, kept, j)
	if err != nil {
		r.Error = word(err)
	}
	if r.Apps == nil {
		r.Apps = []App{}
	}
	return r
}
