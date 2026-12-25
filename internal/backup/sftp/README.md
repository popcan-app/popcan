# sftp

`popcan sidecar sftp <file>`, the program restic starts for a place reached over SFTP ([engine](../engine/README.md) has the seam). `Carry` opens the SSH connection, asks for the subsystem `sftp` and copies the two streams; restic speaks the protocol itself. The image needs no OpenSSH.

- The host has to show exactly the accepted key. Another one, or a host that no longer has a key of that kind, is `engine.ErrHostKey` before any name, key or password is sent (`TestAnotherHostGetsNothing`). For an RSA key only SHA-2 signatures count.
- It signs in with the key or the password, never both.
- With a proxy (`HTTPS_PROXY` in the container) the connection goes through its `CONNECT`; the proxy decides about the address.
- Connecting and signing in have 30 seconds each. A keepalive every 30 seconds ends a connection whose host stopped answering.
- Its errors are those of `engine` and carry no address or word of the host. `Helper` turns one into the line the engine knows and waits a second before it ends, because restic loses the line otherwise.

[sftptest](sftptest/README.md) is a server for tests.
