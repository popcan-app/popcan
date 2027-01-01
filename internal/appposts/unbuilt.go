package appposts

import "context"

// Unbuilt refuses everything. It stands in until the store is there.
type Unbuilt struct{}

var (
	_ Service = Unbuilt{}
	_ Taker   = Unbuilt{}
)

func (Unbuilt) Take(context.Context, Post) error { return ErrUnavailable }

func (Unbuilt) Page(context.Context, string) (ServerAppMessages, error) {
	return ServerAppMessages{}, ErrNotBuilt
}

func (Unbuilt) Change(context.Context, string, ServerAppMessagesChange) (ServerAppMessages, error) {
	return ServerAppMessages{}, ErrNotBuilt
}

func (Unbuilt) Setup(context.Context, string) (AppPostJob, error) { return AppPostJob{}, ErrNotBuilt }

func (Unbuilt) Try(context.Context, string) (AppPostJob, error) { return AppPostJob{}, ErrNotBuilt }

func (Unbuilt) List(context.Context, Query) (AppPostList, error) { return AppPostList{}, ErrNotBuilt }
func (Unbuilt) Get(context.Context, string) (AppPost, error)     { return AppPost{}, ErrNotBuilt }
func (Unbuilt) Read(context.Context, string) error               { return ErrNotBuilt }
func (Unbuilt) Delete(context.Context, string) error             { return ErrNotBuilt }
func (Unbuilt) Show(context.Context, string) (AppPost, error)    { return AppPost{}, ErrNotBuilt }

func (Unbuilt) Whose(context.Context, string, string) (AppPost, error) {
	return AppPost{}, ErrNotBuilt
}

func (Unbuilt) Mine(context.Context, string, string, int) (AppPostList, error) {
	return AppPostList{}, ErrNotBuilt
}

func (Unbuilt) GetMine(context.Context, string, string) (AppPost, error) {
	return AppPost{}, ErrNotBuilt
}
func (Unbuilt) ReadMine(context.Context, string, string) error   { return ErrNotBuilt }
func (Unbuilt) DeleteMine(context.Context, string, string) error { return ErrNotBuilt }
