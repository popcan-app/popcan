package local

import "context"

// Program is the container behind local speech, as the engine sees it.
type Program struct {
	Here  bool
	Image string
	Bytes int64
}

// Programs runs that container. It has no network and no rights, and starts when somebody needs it.
type Programs interface {
	Present(ctx context.Context) (Program, error)
	Fetch(ctx context.Context, image string, progress func(done, total int64)) error
	// Try starts image beside the one in use, over the same models, and lets it hear the test recording and speak.
	Try(ctx context.Context, image string) error
	// Use makes image the one that starts from now on and keeps the one before it until the next Use.
	Use(ctx context.Context, image string) error
	// Reload makes a running program see that models or voices changed.
	Reload(ctx context.Context) error
	Remove(ctx context.Context) error
}

// Installed says what the program can do now, for whoever sends it sound or text.
type Installed interface {
	Understood(ctx context.Context) ([]string, error)
	// Voices has the id of the voice in use for each language.
	Voices(ctx context.Context) (map[string]string, error)
}
