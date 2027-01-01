package enginetest

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Disks are further disks as folders of Root. A disk is there as long as its folder is.
type Disks struct {
	Root string

	mu   sync.Mutex
	same map[string]bool
}

// DiskID is the id of the disk whose folder has this name.
func DiskID(name string) string {
	h := sha256.Sum256([]byte(name))
	return fmt.Sprintf("%x-%x-%x-%x-%x", h[:4], h[4:6], h[6:8], h[8:10], h[10:16])
}

// Add makes a disk and answers the folder of its backups.
func (d *Disks) Add(name string) (string, error) {
	at := filepath.Join(d.Root, name, "backups")
	return at, os.MkdirAll(at, 0o700)
}

// OnMain puts a disk on the drive of the main disk.
func (d *Disks) OnMain(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.same == nil {
		d.same = map[string]bool{}
	}
	d.same[DiskID(name)] = true
}

func (d *Disks) Ready(_ context.Context, id string) (string, error) {
	all, err := os.ReadDir(d.Root)
	if err != nil {
		return "", err
	}
	for _, e := range all {
		if DiskID(e.Name()) == id {
			return filepath.Join(d.Root, e.Name()), nil
		}
	}
	return "", errors.New("the disk is away")
}

func (d *Disks) SharesDrive(_ context.Context, _, a, b string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return a == b || a == "" && d.same[b] || b == "" && d.same[a], nil
}
