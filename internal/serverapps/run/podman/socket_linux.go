package podman

import (
	"context"
	"net"
	"strconv"

	"golang.org/x/sys/unix"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

// comesFrom says whether the other end of a socket of ours is the apps' user, whom an app is outside its container.
func comesFrom(c *net.UnixConn, owner uint32) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	var peer *unix.Ucred
	if err := raw.Control(func(fd uintptr) {
		peer, err = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED) //nolint:gosec // a descriptor
	}); err != nil {
		return false
	}
	return err == nil && peer.Uid == owner
}

// open connects to a socket below a folder of the apps' user. An app that broke out is that user and could put a link to
// the machine's own engine there, so no link is followed, the owner has to be right, and what was looked at is what is
// connected to.
func open(ctx context.Context, dir, name string, owner uint32) (net.Conn, error) {
	d, err := unix.Open(dir, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, run.ErrUnavailable
	}
	defer func() { _ = unix.Close(d) }()
	fd, err := unix.Openat2(d, name, &unix.OpenHow{
		Flags: unix.O_PATH | unix.O_CLOEXEC | unix.O_NOFOLLOW, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	if err != nil {
		return nil, run.ErrUnavailable
	}
	defer func() { _ = unix.Close(fd) }()
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFSOCK || st.Uid != owner {
		return nil, run.ErrUnavailable
	}
	var n net.Dialer
	c, err := n.DialContext(ctx, "unix", "/proc/self/fd/"+strconv.Itoa(fd))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, run.ErrUnavailable
	}
	return c, nil
}

// peers says that comesFrom tells users apart here.
const peers = true
