package own

import (
	"strings"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// What is the first half of the name of the app behind a storage on a server.
const What = "storage"

// App is the name of the app behind a storage. It never goes through the manager of the apps, so it is in no list.
func App(storage string) string {
	return spec.HiddenApp(What, strings.TrimPrefix(storage, objects.StoragePrefix))
}

// Plan is what runs for a storage.
func Plan(objects.Storage) (spec.Plan, error) { return spec.Plan{}, objects.ErrNotBuilt }
