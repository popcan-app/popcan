package spec

import "slices"

type Answer string

const (
	Refused Answer = "refused"
	Asks    Answer = "asks"
	Dropped Answer = "dropped"
	Said    Answer = "said"
)

type Code string

// Line is what became of one line of a file that is not simply used.
type Line struct {
	Answer  Answer `json:"answer"`
	Code    Code   `json:"code"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Path    string `json:"path"`
	Service string `json:"service"`
	Detail  string `json:"detail"`
}

const (
	FileTooLarge   Code = "file-too-large"
	TooDeep        Code = "too-deep"
	TooMuch        Code = "too-much"
	NotYAML        Code = "not-yaml"
	SecondDocument Code = "second-document"
	KeyTwice       Code = "key-twice"
	UnknownTag     Code = "unknown-tag"
	WrongForm      Code = "wrong-form"
	BadValue       Code = "bad-value"
	AboveLimit     Code = "above-limit"
	Missing        Code = "missing"
	UnknownLine    Code = "unknown-line"
	NotSupported   Code = "not-supported"
	Later          Code = "later"

	UnknownVariable Code = "unknown-variable"
	BadVariable     Code = "bad-variable"
	// NotGiven is a name kept for values of Popcan that this app gets none for.
	NotGiven   Code = "not-given"
	SecretHere Code = "secret-here"
	// Placeholder is a variable of a service whose value the owner should give, as <...>. An empty answer is one.
	Placeholder Code = "placeholder"
	// SampleValue is one like changeme. It is said and not asked.
	SampleValue Code = "sample-value"
	// AddressHere is a variable that gets the app's own address, and AddressElsewhere a place where it cannot stand.
	AddressHere      Code = "address-here"
	AddressElsewhere Code = "address-elsewhere"
	// HiddenCharacter is one nobody sees in the file.
	HiddenCharacter Code = "hidden-character"
	OtherStash      Code = "other-stash"

	BadName        Code = "bad-name"
	OtherName      Code = "other-name"
	NameTaken      Code = "name-taken"
	BadImage       Code = "bad-image"
	NoImage        Code = "no-image"
	UnknownService Code = "unknown-service"
	NeedsItself    Code = "needs-itself"

	HostNetwork    Code = "host-network"
	OtherNetwork   Code = "other-network"
	OwnNetwork     Code = "own-network"
	MachineAddress Code = "machine-address"
	FullRights     Code = "full-rights"
	KernelRight    Code = "kernel-right"
	Device         Code = "device"
	Graphics       Code = "graphics"
	MachinePart    Code = "machine-part"
	EngineSocket   Code = "engine-socket"

	MachinePath   Code = "machine-path"
	PathUp        Code = "path-up"
	AllApps       Code = "all-apps"
	BadTarget     Code = "bad-target"
	TargetTwice   Code = "target-twice"
	FolderTwice   Code = "folder-twice"
	OtherFolder   Code = "other-app-folder"
	UnknownFolder Code = "unknown-folder"
	VolumeDriver  Code = "volume-driver"
	Propagation   Code = "propagation"

	OldLine        Code = "old-line"
	OtherBlock     Code = "other-block"
	OneNetwork     Code = "one-network"
	ExtraName      Code = "extra-name"
	PortClosed     Code = "port-closed"
	TimeFile       Code = "time-file"
	OwnRules       Code = "own-rules"
	OnlyOnRequest  Code = "only-on-request"
	SecurityOption Code = "security-option"
	SwapFixed      Code = "swap-fixed"
	AlreadySo      Code = "already-so"
	NoValue        Code = "no-value"
	HostGateway    Code = "host-gateway"
	Repeated       Code = "repeated"
	MountOption    Code = "mount-option"

	SharedFolder Code = "shared-folder"
	AllShared    Code = "all-shared"
	OtherApp     Code = "other-app"
	OwnApp       Code = "own-app"
	NotThere     Code = "other-app-missing"
	// Elsewhere is an app or a shared folder of another machine.
	Elsewhere Code = "elsewhere"
	// StorageElsewhere are files for a bucket of an app that is not on the machine of the server.
	StorageElsewhere Code = "storage-elsewhere"
	OutsideOpen      Code = "outside"
	AppSignIn        Code = "app-sign-in"
	OpenPath         Code = "open-path"
	// OwnBucket are files of the app that go into a bucket of a storage and not into its folders.
	OwnBucket Code = "own-bucket"
	// HeldSecret is a password the app was given earlier and does not run with now.
	HeldSecret Code = "held-secret"

	MovingTag    Code = "moving-tag"
	NumberText   Code = "number-as-text"
	SuggestPort  Code = "suggest-port"
	SuggestTitle Code = "suggest-title"
	SuggestIcon  Code = "suggest-icon"
	NoPage       Code = "no-page"
	// NoRestart is the service of the page, which stays off once it ends.
	NoRestart Code = "no-restart"
	// PlaceKept is one an image declares as a volume and the file does not name. It gets a folder.
	PlaceKept Code = "place-kept"
	// KnownPassword: the app has a first password everybody knows, so it stays behind Popcan's sign-in until that is changed.
	KnownPassword Code = "known-password"

	// NoFile is a name below ./files where the owner has nothing, OutsideFiles one that is not below it.
	NoFile       Code = "no-file"
	OutsideFiles Code = "outside-files"
	// FileReadOnly is one of the owner's files that the compose file mounts to be written to.
	FileReadOnly Code = "file-read-only"
	FileUnused   Code = "file-unused"
	FillFolder   Code = "fill-folder"
	FillBinary   Code = "fill-binary"
	FillLarge    Code = "fill-large"
	FillNothing  Code = "fill-nothing"
	// FillLeft is a name like $DB_PASSWORD in such a file that has no value. It stays as it is.
	FillLeft Code = "fill-left"
	// StartTarget is a place nothing can be copied to, StartFolder one no service of the app sees.
	StartTarget Code = "start-target"
	StartFolder Code = "start-folder"
	// StartSecret is a file with passwords that is copied into the data of the app.
	StartSecret Code = "start-secret"
	// OwnBeside is a folder of the app's own while the owner's files have something of that name, which the app does not
	// get. OwnFileMissing is one that is named like the file the app wants there.
	OwnBeside      Code = "own-beside"
	OwnFileMissing Code = "own-file-missing"
	// LooksSecret is what looks like a password, key or token in one of the owner's files.
	LooksSecret Code = "looks-secret"

	// UnknownPart is a name none of the parts has, EmptyPart a part no service belongs to, TwoParts a service of several.
	UnknownPart Code = "unknown-part"
	EmptyPart   Code = "empty-part"
	TwoParts    Code = "two-parts"
	// NothingFixed is an app of which every service can be switched off, PageInPart one whose main page can.
	NothingFixed Code = "nothing-fixed"
	PageInPart   Code = "page-in-part"
	// HardNeed is a service that cannot start without one the owner may switch off.
	HardNeed Code = "hard-need"
	// WrongPlace is a line that belongs into the other of the two files.
	WrongPlace Code = "wrong-place"
	// NoAccounts is what an app without accounts cannot have.
	NoAccounts Code = "no-accounts"
	// FolderOutside is a wanted folder that lies in no shared folder the app writes to.
	FolderOutside Code = "folder-outside"
)

func Blocked(lines []Line) bool {
	for _, l := range lines {
		if l.Answer == Refused {
			return true
		}
	}
	return false
}

// Unanswered are the variables whose values the owner still has to give, by name.
func Unanswered(lines []Line) []string {
	out := []string{}
	for _, l := range lines {
		if l.Answer == Asks && (l.Code == UnknownVariable || l.Code == Placeholder) {
			out = append(out, l.Detail)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
