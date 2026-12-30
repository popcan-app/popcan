package shelf

import (
	"errors"

	"github.com/popcan-app/popcan/internal/packs/packfile"
)

func FromPack(p packfile.Pack) (App, Test, error) {
	return App{}, Test{}, errors.ErrUnsupported
}
