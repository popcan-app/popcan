// Package spec is what a server app is after its file was read: the only thing later parts see.
package spec

import "time"

type Plan struct {
	App      string       `json:"app"`
	Title    string       `json:"title"`
	Icon     string       `json:"icon"`
	Services []Service    `json:"services"`
	Order    []string     `json:"order"`
	Folders  []Folder     `json:"folders"`
	Configs  []Config     `json:"configs"`
	Secrets  []Secret     `json:"secrets"`
	Network  Network      `json:"network"`
	Connect  []Connection `json:"connect"`
	Web      *Web         `json:"web"`
	Admin    *Admin       `json:"admin"`
	First    First        `json:"first,omitzero"`
	Copies   Copies       `json:"copies"`
	// Files are those of the owner that the plan uses, by their names. Start is copied once.
	Files []File      `json:"files,omitempty"`
	Start []StartCopy `json:"start,omitempty"`
	// Takes is the own folder new files for the app are put into.
	Takes string `json:"takes,omitzero"`
	// Storage are the files the app can keep in buckets instead of its own folders.
	Storage []Storage `json:"storage,omitempty"`
	// OneSignIn is how people get in with their Popcan, Settings what Popcan sets up in the app once.
	OneSignIn *OneSignIn `json:"oneSignIn,omitempty"`
	Settings  []Setting  `json:"settings,omitempty"`
	// Messages and Mail are how Popcan has the app write to it.
	Messages []Sending `json:"messages,omitempty"`
	Mail     []Sending `json:"mail,omitempty"`
	// Opens are ways to Popcan that are in no kept plan. WithWays sets them for the containers that are made now.
	Opens []string `json:"opens,omitempty"`
	// Parts are what the owner can switch on and off, those that are off too. Everything else in the plan is what runs.
	Parts []AppPart `json:"parts,omitempty"`
	// Pages are those beside Web.
	Pages []Page `json:"pages,omitempty"`
	// Wanted are folders inside the shared ones of the app that have to be there before it starts.
	Wanted []string `json:"wanted,omitempty"`
	// kept is the plan WithSignIn or WithWays was asked of.
	kept *Plan
}

type Service struct {
	Name       string   `json:"name"`
	Names      []string `json:"names"`
	Image      Image    `json:"image"`
	Entrypoint []Text   `json:"entrypoint"`
	Command    []Text   `json:"command"`
	WorkingDir string   `json:"workingDir"`
	User       string   `json:"user"`
	Groups     []string `json:"groups"`
	Env        []Var    `json:"env"`
	Mounts     []Mount  `json:"mounts"`
	Ports      []Port   `json:"ports"`
	Hosts      []Host   `json:"hosts"`
	Needs      []Need   `json:"needs"`
	Health     *Health  `json:"health"`
	Restart    Restart  `json:"restart"`
	Limits     Limits   `json:"limits"`
	Stop       Stop     `json:"stop"`
	Init       bool     `json:"init"`
	TTY        bool     `json:"tty"`
	Stdin      bool     `json:"stdin"`
	ReadOnly   bool     `json:"readOnly"`
	Locked     bool     `json:"locked"`
	DropCaps   []string `json:"dropCaps"`
}

type Image struct {
	Source string `json:"source"`
	Tag    string `json:"tag"`
	Digest string `json:"digest"`
}

func (i Image) String() string {
	s := i.Source
	if i.Tag != "" {
		s += ":" + i.Tag
	}
	if i.Digest != "" {
		s += "@" + i.Digest
	}
	return s
}

type Var struct {
	Name  string `json:"name"`
	Value Text   `json:"value"`
}

type FolderKind string

const (
	Own    FolderKind = "own"
	Shared FolderKind = "shared"
)

type Folder struct {
	Kind FolderKind `json:"kind"`
	Name string     `json:"name"`
	User string     `json:"user"`
	From string     `json:"from"`
}

type MountKind string

const (
	FromOwn    MountKind = "own"
	FromShared MountKind = "shared"
	FromConfig MountKind = "config"
	FromMemory MountKind = "memory"
	// FromFiles is a file or folder of the owner's own files, always read-only. "." is all of them.
	FromFiles MountKind = "files"
)

type Mount struct {
	Kind     MountKind `json:"kind"`
	Name     string    `json:"name"`
	Target   string    `json:"target"`
	ReadOnly bool      `json:"readOnly"`
	Size     int64     `json:"size"`
}

type Config struct {
	Name    string `json:"name"`
	Content Text   `json:"content"`
}

type Port struct {
	First    int    `json:"first"`
	Last     int    `json:"last"`
	Protocol string `json:"protocol"`
}

type Host struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

type Condition string

const (
	Started   Condition = "started"
	Healthy   Condition = "healthy"
	Completed Condition = "completed"
)

type Need struct {
	Service  string    `json:"service"`
	Until    Condition `json:"until"`
	Optional bool      `json:"optional"`
	Restart  bool      `json:"restart"`
}

type Health struct {
	Off           bool          `json:"off"`
	Test          []Text        `json:"test"`
	Interval      time.Duration `json:"interval"`
	Timeout       time.Duration `json:"timeout"`
	StartPeriod   time.Duration `json:"startPeriod"`
	StartInterval time.Duration `json:"startInterval"`
	Retries       int           `json:"retries"`
}

type RestartWhen string

const (
	RestartNever   RestartWhen = "no"
	RestartFailed  RestartWhen = "on-failure"
	RestartUnasked RestartWhen = "unless-stopped"
)

type Restart struct {
	When RestartWhen `json:"when"`
	Most int         `json:"most"`
}

type MemoryFrom string

const (
	MemoryLimit   MemoryFrom = "limit"
	MemoryHint    MemoryFrom = "hint"
	MemoryDefault MemoryFrom = "default"
)

type Limits struct {
	Memory         int64      `json:"memory"`
	MemoryAndSwap  int64      `json:"memoryAndSwap"`
	MemoryFrom     MemoryFrom `json:"memoryFrom"`
	MilliCPU       int64      `json:"milliCPU"`
	Processes      int64      `json:"processes"`
	SharedMemory   int64      `json:"sharedMemory"`
	OpenFiles      int64      `json:"openFiles"`
	OpenFilesFirst int64      `json:"openFilesFirst"`
	// Reserved is what the file reserves, only where the limit was made from it (MemoryHint).
	Reserved int64 `json:"reserved,omitzero"`
	// Soft is where the kernel takes back what a service uses beyond it. No line of a file sets it.
	Soft int64 `json:"soft,omitzero"`
}

type Stop struct {
	Signal string        `json:"signal"`
	Grace  time.Duration `json:"grace"`
}

// What Popcan makes for a secret: a password a person can type, or a key of 64 hex digits.
const (
	MakePassword = "password"
	MakeKey      = "key"
)

type Secret struct {
	Name string `json:"name"`
	Ref  string `json:"ref"`
	Make string `json:"make"`
	Ask  string `json:"ask"`
}

type Exit string

const (
	Direct Exit = "direct"
	NoExit Exit = "none"
)

type Network struct {
	Exit Exit `json:"exit"`
}

// Connection puts a service of the app and one of another app of the machine into a network of their own. Either reaches
// every port of the other.
type Connection struct {
	From    string `json:"from"`
	App     string `json:"app"`
	Service string `json:"service"`
}

func (c Connection) String() string { return c.App + "/" + c.Service }

// InnerName is what a service is called where another app reaches it. The ending belongs to no name of the internet.
func InnerName(service, app string) string { return service + "." + app + ".internal" }

type SignIn string

const (
	SignInPopcan SignIn = "popcan"
	SignInApp    SignIn = "app"
)

type Web struct {
	Service string   `json:"service"`
	Port    int      `json:"port"`
	TLS     bool     `json:"tls"`
	Path    string   `json:"path"`
	Name    string   `json:"name"`
	Host    string   `json:"host"`
	Outside bool     `json:"outside"`
	SignIn  SignIn   `json:"signIn"`
	Open    []string `json:"open"`
	// Secure is a page that works only over https or at localhost.
	Secure bool `json:"secure,omitzero"`
	// Unforwarded is an app that refuses the heads of a proxy (X-Forwarded-*).
	Unforwarded bool `json:"unforwarded,omitzero"`
	// Title says what this page is, in an app that has several.
	Title string `json:"title,omitzero"`
}

// First says who owns an app that makes no account by itself.
type First string

const (
	// FirstSignup: whoever signs up first owns it.
	FirstSignup First = "signup"
	// FirstNone: it has no accounts, and the door of Popcan is its only sign-in.
	FirstNone First = "none"
)

type Admin struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type Copies struct {
	When         string       `json:"when"`
	Daily        int          `json:"daily"`
	Weekly       int          `json:"weekly"`
	Monthly      int          `json:"monthly"`
	BeforeUpdate bool         `json:"beforeUpdate"`
	Places       []string     `json:"places"`
	Databases    []Database   `json:"databases"`
	Folders      []FolderCopy `json:"folders"`
	Stop         []string     `json:"stop"`
}

type Database struct {
	Service string `json:"service"`
	Kind    string `json:"kind"`
}

type FolderCopy struct {
	Folder string `json:"folder"`
	Take   string `json:"take"`
}
