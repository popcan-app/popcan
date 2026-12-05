package store

import "io/fs"

func migrationsFS() fs.FS {
	sub, _ := fs.Sub(migrations, "migrations")
	return sub
}
