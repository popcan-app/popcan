package docker

import (
	"context"
	"net"
	"strconv"

	"golang.org/x/sys/unix"
)

const canOpen = true

// openSocket connects to a socket in a folder a container writes to. One that was taken over could put a link to the
// engine's own socket there, so no link is followed, and what was looked at is what is connected to.
func openSocket(ctx context.Context, dir, name string) (net.Conn, error) {
	d, err := unix.Open(dir, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(d) }()
	fd, err := unix.Openat2(d, name, &unix.OpenHow{
		Flags: unix.O_PATH | unix.O_CLOEXEC | unix.O_NOFOLLOW, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(fd) }()
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return nil, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFSOCK {
		return nil, errSocket
	}
	return dialUnix(ctx, "/proc/self/fd/"+strconv.Itoa(fd))
}
