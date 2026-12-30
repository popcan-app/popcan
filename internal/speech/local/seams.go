package local

import (
	"context"
	"errors"
)

// Program is an image as the engine sees it.
type Program struct {
	Here  bool
	Bytes int64
}

// Run is what a container of the program is made of: its image, the folder of the models and the one of its sockets.
type Run struct {
	Image   string
	Models  string
	Sockets string
}

const TrialRole = "-trial"

var (
	// ErrFull is a disk that filled up while something arrived.
	ErrFull = errors.New("speech: the disk is full")
	// ErrNetwork is an image that did not arrive.
	ErrNetwork = errors.New("speech: the image did not arrive")
	// ErrUnsigned is a program nobody of Popcan built.
	ErrUnsigned = errors.New("speech: the signature of the image does not fit")
	// ErrTrial is a version that does not hear or speak as it should.
	ErrTrial = errors.New("speech: the trial failed")
)

// Trial is what a version is tried with.
type Trial struct {
	// Hear are the languages that can be understood, Speak has the voice for each language that is spoken.
	Hear  []string
	Speak map[string]string
}

// Programs runs the container behind local speech. It has no network and no rights, and starts when somebody needs it.
type Programs interface {
	Image(ctx context.Context, image string) (Program, error)
	Fetch(ctx context.Context, image string, said func(done, total int64)) error
	// List is the file languages.json that image carries.
	List(ctx context.Context, image string) ([]byte, error)
	// Browser puts the files image carries for a browser into dir, or answers ErrNoBrowser.
	Browser(ctx context.Context, image, dir string) error
	// Try starts image over models beside the one in use, and lets it hear and speak.
	Try(ctx context.Context, image, models string, t Trial) error
	// Use makes this image over these models the one that starts from now on. Without an image nothing starts.
	Use(ctx context.Context, image, models string) error
	// Changed says that models or voices came or went.
	Changed()
	RemoveImage(ctx context.Context, image string) error
}

// Installed says what the program can do now, for whoever sends it sound or text.
type Installed interface {
	// Understood has the codes of the languages, the one the owner added first in front.
	Understood() []string
	// Voices has the id of the voice in use for each language.
	Voices() map[string]string
}

// Releases knows the versions of the program that were published.
type Releases interface {
	Newest(ctx context.Context) (version, image string, err error)
}
