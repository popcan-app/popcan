package engine

import "errors"

var (
	ErrNoArea = errors.New("engine: no area there")
	// ErrExists answers Init where an area is already.
	ErrExists = errors.New("engine: an area is already there")
	// ErrBegun answers Init where an earlier one was cut: a key is there and no area. Its folder has to be emptied.
	ErrBegun = errors.New("engine: an area was begun there and not finished")
	// ErrNotFound is a snapshot, or a file or folder in it, that is not in the area.
	ErrNotFound = errors.New("engine: not in the area")
	ErrLocked   = errors.New("engine: the area is locked")
	// ErrKey is a key that opens nothing, or key files that cannot be used.
	ErrKey = errors.New("engine: the key does not open the area")
	// ErrPartly comes with a snapshot that exists and lacks what could not be read.
	ErrPartly  = errors.New("engine: some files could not be read")
	ErrDamaged = errors.New("engine: data of the area is missing or broken")
	// ErrSource is a source that is not there, is empty, or a dump that failed; there is no snapshot.
	ErrSource  = errors.New("engine: nothing to back up")
	ErrNoSpace = errors.New("engine: no room")
	// ErrPlaceGone is a place that does not answer, or a disk that is not mounted.
	ErrPlaceGone = errors.New("engine: the place is away")
	// ErrRefused is a place that answers and does not allow this, as an append-only one does with Forget.
	ErrRefused = errors.New("engine: the place refused")
	// ErrHostKey is an SFTP host that shows another key than the one the owner accepted.
	ErrHostKey = errors.New("engine: the host has another key")
	// ErrSignedOut is a cloud that takes the kept sign-in no more; only the owner can sign in again.
	ErrSignedOut = errors.New("engine: signed out of the place")
	// ErrLimited is a place that takes no more for now, such as after the bytes of a day.
	ErrLimited = errors.New("engine: the place takes no more for now")
	// ErrInterrupted is a run that was cut; it may have left a lock and unused data, and can be repeated.
	ErrInterrupted = errors.New("engine: interrupted")
	// ErrCannotRun is a program that could not be started; the area was not touched.
	ErrCannotRun = errors.New("engine: the program cannot run")
	ErrTooLarge  = errors.New("engine: larger than the limit")
	// ErrMemory is a run the kernel ended because it needed more than MemoryMost.
	ErrMemory = errors.New("engine: out of memory")
	// ErrFailed is an end of the program that nothing else here describes.
	ErrFailed = errors.New("engine: the program failed")
	// ErrElsewhere comes beside what failed on the machine of the phone. It says nothing about the area or its place.
	ErrElsewhere = errors.New("engine: another machine failed")
	// ErrInvalid is a call that makes no sense; nothing was started.
	ErrInvalid = errors.New("engine: invalid call")
)
