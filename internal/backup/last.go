package backup

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// lastFile holds the last restore of the phone: the order from before anything happens, then how it ended. It stands
// beside the database, which a restore of Popcan replaces.
const lastFile = "restore.last"

type lastRestore struct {
	BackupRestore
	// Open is true from the order to the end.
	Open bool `json:"open,omitempty"`
	// Ref is the copy that is put back. It stays after a restore that failed, for another try.
	Ref string `json:"ref,omitempty"`
	// Making says that the phone was not asked yet, and that Ref may not be whole.
	Making bool `json:"making,omitempty"`
}

func readNote(file string, into any) bool {
	b, err := os.ReadFile(file)
	return err == nil && json.Unmarshal(b, into) == nil
}

func writeNote(file string, note any, sync func(string) error, rename func(from, to string) error) error {
	b, err := json.Marshal(note)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file+".new", b, 0o600); err != nil {
		return err
	}
	if err := sync(file + ".new"); err != nil {
		return err
	}
	return errors.Join(rename(file+".new", file), sync(filepath.Dir(file)))
}
