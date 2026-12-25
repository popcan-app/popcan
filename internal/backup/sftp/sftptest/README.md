# sftptest

An SSH server for tests of SFTP places. `Serve` and `ServeKey` listen and answer the `engine.SFTP` that signs in with a password or a key; every session of the subsystem `sftp` goes to the given function, which may start a real `sftp-server`.
