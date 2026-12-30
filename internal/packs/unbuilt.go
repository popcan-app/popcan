package packs

import "context"

type unbuilt struct{}

func (unbuilt) List(context.Context, Query) ([]Row, error) { return []Row{}, nil }
func (unbuilt) Get(context.Context, string, string, map[string]string) (View, error) {
	return View{}, ErrNotBuilt
}
func (unbuilt) File(context.Context, string, string, string, string) ([]byte, error) {
	return nil, ErrNotBuilt
}
func (unbuilt) Icon(context.Context, string, string) ([]byte, error) { return nil, ErrNotBuilt }
func (unbuilt) Add(context.Context, string, string, Yes) (View, error) {
	return View{}, ErrNotBuilt
}
func (unbuilt) Update(context.Context, string, string, Yes) (View, error) {
	return View{}, ErrNotBuilt
}
func (unbuilt) Step(context.Context, string, string, StepDo) (View, error) {
	return View{}, ErrNotBuilt
}
func (unbuilt) Join(context.Context, string, string) (Joined, error) { return Joined{}, ErrNotBuilt }
func (unbuilt) Back(context.Context, string, string) (View, error)   { return View{}, ErrNotBuilt }
func (unbuilt) Keep(context.Context, string, string) (View, error)   { return View{}, ErrNotBuilt }
func (unbuilt) Anyway(context.Context, string, string) (View, error) { return View{}, ErrNotBuilt }
func (unbuilt) Remove(context.Context, string, string, bool) error   { return ErrNotBuilt }
func (unbuilt) Notice(context.Context) (Notice, error)               { return Notice{Version: 1}, nil }
func (unbuilt) Agree(context.Context, int) (Notice, error)           { return Notice{}, ErrNotBuilt }

// Unbuilt answers that nothing can be added yet.
var Unbuilt Operations = unbuilt{}
