package backup

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/agreements"
	"github.com/popcan-app/popcan/internal/store"
)

const (
	dirStaging  = "restore"
	dirAside    = "restore.aside"
	pendingFile = "PENDING"
	startedFile = "STARTED"
	dirCalls    = "calls"

	// KeptAnswers are the owner's newest answers about the services of the phone; they outlive a restore.
	KeptAnswers = "restore.agreements"
)

func readOnly(dbFile string) (*sql.DB, error) {
	return sql.Open("sqlite", "file:"+(&url.URL{Path: dbFile}).EscapedPath()+"?mode=ro&immutable=1")
}

// fits says whether this server can go on with a database.
func fits(ctx context.Context, dbFile string) error {
	conn, err := readOnly(dbFile)
	if err != nil {
		return ErrArchive
	}
	defer func() { _ = conn.Close() }()
	switch {
	case errors.Is(store.Readable(ctx, conn), store.ErrOlder):
		return ErrOlder
	case store.Newer(ctx, conn):
		return ErrNewer
	}
	return nil
}

func ApplyPending(dataDir string) (string, error) { return applyPending(dataDir, os.Rename) }

func applyPending(dataDir string, rename func(from, to string) error) (string, error) {
	staging := filepath.Join(dataDir, dirStaging)
	b, err := os.ReadFile(filepath.Join(staging, pendingFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	prev := filepath.Join(dataDir, dirPrevious)
	held, err := startedWith(staging)
	if err != nil {
		return "", err
	}
	if err := checkDB(filepath.Join(staging, nameDB)); held == nil && err != nil {
		return "", putAside(dataDir, string(b))
	}
	if _, err := os.Stat(filepath.Join(staging, nameDB)); err != nil {
		if slices.Contains(held, nameDB) && errors.Is(err, os.ErrNotExist) {
			if err := applied(dataDir, string(b)); err != nil {
				return "", err
			}
			return string(b), dropStaging(staging)
		}
		return "", ErrArchive
	}
	if held == nil {
		if err := errors.Join(os.RemoveAll(prev), os.RemoveAll(filepath.Join(dataDir, waitingApps)), os.RemoveAll(filepath.Join(dataDir, KeptAnswers)), os.RemoveAll(filepath.Join(dataDir, keptRows))); err != nil {
			return "", err
		}
		if held, err = start(staging, syncPath); err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(prev, 0o700); err != nil {
		return "", err
	}
	if err := agreements.SaveAnswers(context.Background(), filepath.Join(dataDir, nameDB), filepath.Join(dataDir, KeptAnswers)); err != nil {
		return "", err
	}
	if err := saveRows(context.Background(), filepath.Join(dataDir, nameDB), filepath.Join(dataDir, keptRows)); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dataDir, keptApps), nil, 0o600); err != nil {
		return "", err
	}
	if err := moveAudio(filepath.Join(staging, nameDB), filepath.Join(dataDir, dirCalls), filepath.Join(prev, dirCalls)); err != nil {
		return "", err
	}
	if err := putSound(filepath.Join(staging, dirCalls), filepath.Join(dataDir, dirCalls)); err != nil {
		return "", err
	}
	if err := applyDeclared(dataDir); err != nil {
		return "", err
	}
	// The database comes last: while it waits, a restore that stopped half way goes on at the next start.
	for _, name := range []string{nameKey, dirSkills, nameDB + "-wal", nameDB + "-shm", nameDB} {
		if _, err := os.Lstat(filepath.Join(staging, name)); errors.Is(err, os.ErrNotExist) && slices.Contains(held, name) {
			continue
		}
		for _, m := range [][2]string{{dataDir, prev}, {staging, dataDir}} {
			if err := moveIfExists(filepath.Join(m[0], name), filepath.Join(m[1], name), rename); err != nil {
				return "", err
			}
		}
	}
	// What was moved is on the disk before the staging, which could finish the restore, goes.
	if err := errors.Join(syncPath(prev), syncPath(dataDir), applied(dataDir, string(b))); err != nil {
		return "", err
	}
	return string(b), dropStaging(staging)
}

// putAside lets the server start with what it has when the staging can never take its place: nothing was moved yet.
func putAside(dataDir, id string) error {
	aside := filepath.Join(dataDir, dirAside)
	if err := errors.Join(os.RemoveAll(aside), noteApplied(dataDir, id, TroubleDamaged)); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(dataDir, dirStaging), aside); err != nil {
		return err
	}
	return syncPath(dataDir)
}

func applied(dataDir, id string) error {
	// The key that was typed for this restore stays.
	if err := os.Remove(filepath.Join(KeysDir(dataDir), fileKept)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return noteApplied(dataDir, id, "")
}

func noteApplied(dataDir, id string, trouble BackupTrouble) error {
	file := filepath.Join(dataDir, ownLastFile)
	var l ownLast
	if !readNote(file, &l) || l.ID != id {
		return nil
	}
	l.Open, l.NeedsRestart, l.Error = false, false, trouble
	return writeNote(file, l, syncPath, os.Rename)
}

// start marks the restore as under way with the names it holds, so one that goes on knows what is already in place.
func start(staging string, sync func(string) error) ([]string, error) {
	held := []string{}
	for _, name := range []string{nameDB, nameKey, dirSkills} {
		if _, err := os.Lstat(filepath.Join(staging, name)); err == nil {
			held = append(held, name)
		}
	}
	file := filepath.Join(staging, startedFile)
	if err := os.WriteFile(file+".new", []byte(strings.Join(held, "\n")), 0o600); err != nil {
		return nil, err
	}
	if err := sync(file + ".new"); err != nil {
		return nil, err
	}
	if err := os.Rename(file+".new", file); err != nil {
		return nil, err
	}
	return held, sync(staging)
}

func startedWith(staging string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(staging, startedFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return strings.Split(string(b), "\n"), err
}

func dropStaging(staging string) error {
	if err := os.Remove(filepath.Join(staging, pendingFile)); err != nil {
		return err
	}
	return os.RemoveAll(staging)
}

// moveAudio puts the audio of calls the restored database does not know next to the previous one, before it is swept.
func moveAudio(dbFile, from, to string) error {
	files, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	known := callsWithAudio(dbFile)
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".wav")
		if !ok || known[id] || !f.Type().IsRegular() {
			continue
		}
		if err := os.Rename(filepath.Join(from, f.Name()), filepath.Join(to, f.Name())); err != nil {
			return err
		}
	}
	return nil
}

// putSound brings back the recordings that are not here any more. One that is here is the same.
func putSound(from, to string) error {
	files, err := os.ReadDir(from)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to, 0o700); err != nil {
		return err
	}
	for _, f := range files {
		at := filepath.Join(to, f.Name())
		if _, err := os.Lstat(at); err == nil || !validSound(f.Name()) || !f.Type().IsRegular() {
			continue
		}
		if err := os.Rename(filepath.Join(from, f.Name()), at); err != nil {
			return err
		}
	}
	return syncPath(to)
}

func callsWithAudio(dbFile string) map[string]bool {
	out := map[string]bool{}
	conn, err := readOnly(dbFile)
	if err != nil {
		return out
	}
	defer func() { _ = conn.Close() }()
	rows, err := conn.QueryContext(context.Background(), "SELECT id FROM tel_calls WHERE media != ''")
	if err != nil {
		return out
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

func moveIfExists(from, to string, rename func(from, to string) error) error {
	if _, err := os.Lstat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return rename(from, to)
}
