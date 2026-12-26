// Package engine is the contract of the program that keeps backups: areas, snapshots, keys, and the runs that work on them.
package engine

import (
	"context"
	"time"
)

// MostParts is into how many parts the data can be divided for a Check.
const MostParts = 256

type Engine interface {
	// Init makes the area; a.Key becomes its first key. With like, copies between the two share data.
	Init(ctx context.Context, a Area, like *Area) error
	Keys(ctx context.Context, a Area) ([]Key, error)
	// AddKey answers the id of the new key, the Hint of an Area that opens with it.
	AddKey(ctx context.Context, a Area, add Secret, name string) (string, error)
	RemoveKey(ctx context.Context, a Area, id string) error
	Backup(ctx context.Context, a Area, src Source, tags []string, said func(Progress)) (Snapshot, error)
	// List answers the oldest first. With ErrDamaged it answers those that can still be read.
	List(ctx context.Context, a Area) ([]Snapshot, error)
	// Read answers one file of a snapshot, at most limit bytes long.
	Read(ctx context.Context, a Area, snapshot, name string, limit int64) ([]byte, error)
	// Restore writes a folder of a snapshot, or all of it when folder is empty, and reads it back.
	Restore(ctx context.Context, a Area, snapshot, folder string, to Target, said func(Progress)) error
	// Forget frees no room; Prune does.
	Forget(ctx context.Context, a Area, ids []string) error
	Prune(ctx context.Context, a Area) error
	// Size is how many bytes the data of all snapshots takes in the area.
	Size(ctx context.Context, a Area) (int64, error)
	// Check looks for missing data and, with of > 0, reads the given part of it, from 1 to of; of is at most MostParts.
	Check(ctx context.Context, a Area, part, of int) (Report, error)
	Repair(ctx context.Context, a Area, r Report) error
	Copy(ctx context.Context, from, to Area, ids []string) error
	// Unlock removes every lock, also one in use.
	Unlock(ctx context.Context, a Area) error
}

// Area is one repository and what opens it.
type Area struct {
	// Name is the same for every run on this area and differs from all others.
	Name  string
	Reach Reach
	Key   Secret
	// Hint is the id of the key that Key opens; without it an area with many keys may not open.
	Hint string
}

type Key struct {
	ID      string
	Name    string
	At      time.Time
	Current bool
}

// Source is what a backup reads: exactly one of Folder, Volume and Dump. Paths in the snapshot begin below it.
type Source struct {
	Folder string
	Volume string
	Dump   *Dump
	// At is the time of the snapshot; the clock tells it when it is zero.
	At time.Time
	// Anew reads every file again, also those that look unchanged.
	Anew bool
}

// Dump is a command whose output becomes the one file Name of the snapshot.
type Dump struct {
	Name    string
	Command []string
}

// VolumeFolder is where a volume lies below its mount, so that the owner and the rights of its top folder are kept too.
const VolumeFolder = "data"

// Target is where a restore writes: exactly one of Folder and Volume.
type Target struct {
	Folder string
	Volume string
}

type Snapshot struct {
	ID   string
	At   time.Time
	Tags []string
	// Files and Size are those of the source, Added is what the area grew by.
	Files int64
	Size  int64
	Added int64
	// Unread counts what could not be read; only Backup answers it, with ErrPartly.
	Unread int
}

// Progress is a line for a bar; totals are zero while they are not known and may still grow.
type Progress struct {
	Files, TotalFiles int64
	Bytes, TotalBytes int64
}

// Report is what a check found. It goes to Repair unchanged.
type Report struct {
	// Packs are the ids of data files that are missing or broken.
	Packs []string
	// Index is set when the index has to be made again.
	Index bool
	// Snapshots are the ids of those that would not come back whole, as far as the check could tell.
	Snapshots []string
	// Lost are those of them whose own file cannot be read. Repair removes them, since one keeps the others from being listed.
	Lost []string
}

func (r Report) Clean() bool { return len(r.Packs) == 0 && !r.Index && len(r.Snapshots) == 0 }
