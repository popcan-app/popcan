package app

import "github.com/popcan-app/popcan/internal/serverapps"

// appTags lists the versions of an image at its registry. Without it no newer ones are found.
func (a *App) appTags() serverapps.Tags { return nil }
