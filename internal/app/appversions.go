package app

import "github.com/popcan-app/popcan/internal/serverapps"

// appTags lists the versions of an image at its registry: the same one that tells the digests. Without it no newer ones
// are found.
func (a *App) appTags() serverapps.Tags {
	t, _ := a.serverSide.ground.digests.(serverapps.Tags)
	return t
}
