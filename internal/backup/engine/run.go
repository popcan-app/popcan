package engine

import (
	"context"
	"io"
)

// What a run may take, and from where on the kernel slows it down; the README says why.
const (
	MemoryMost = 1280 << 20
	MemorySoft = 1024 << 20
)

// Runner starts the program once for each command and waits for its end.
type Runner interface {
	// Run answers the exit code. An error means that there is none: ErrCannotRun, ErrPlaceGone, ErrInterrupted,
	// ErrMemory, the cause of ctx, or what Out or Err answered.
	Run(ctx context.Context, c Command) (int, error)
}

// Command is a prepared run. It names mounts and files; only the runner knows where they lie.
type Command struct {
	// Area is the name of the area the run is for.
	Area string
	// Args do not begin with the program.
	Args []Word
	Env  []Var
	// Dir names the mount to start in.
	Dir    string
	Mounts []Mount
	Files  []File
	// Ends are all addresses the run may reach. Without any it has no network.
	Ends     []End
	Out, Err io.Writer
}

// Word is Text followed by the path of the mount or file named Path, if any.
type Word struct {
	Text string
	Path string
}

func Text(s string) Word   { return Word{Text: s} }
func PathOf(n string) Word { return Word{Path: n} }

type Var struct {
	Name  string
	Value Word
}

// Mount is a folder of the server, by the path the server sees, or a volume of the container engine.
type Mount struct {
	Name   string
	Folder string
	Volume string
	Write  bool
}

// File is a secret the run reads from a file.
type File struct {
	Name string
	Data Secret
}

// End is an address outside. Host is as the program asks for it.
type End struct {
	Host string
	Port int
}

// Place turns itself into the way to one of its areas.
type Place interface {
	// Reach takes the area's folder below the place and answers ErrPlaceGone for a disk that is not there.
	Reach(ctx context.Context, folder string) (Reach, error)
}

// Reach is the way to an area: exactly one of Folder and URL, and what a run needs besides its key.
type Reach struct {
	// Folder is a path as the server sees it.
	Folder string
	// URL is the repository in restic's words.
	URL string
	// Options are values of restic's --option.
	Options []Word
	Env     []Var
	Files   []File
	Ends    []End
	// Pack is the size of new packs in MiB; 0 leaves it to the program.
	Pack int
	// Why answers what the door to this area saw go wrong first, or nil. It goes before the program's own words.
	Why func() error `json:"-"`
}

// Names an engine gives its own mounts and files; a Reach never uses them.
const (
	NameArea    = "area"
	NameFrom    = "from"
	NameData    = "data"
	NameKey     = "key"
	NameFromKey = "from-key"
	NameNewKey  = "new-key"
)
