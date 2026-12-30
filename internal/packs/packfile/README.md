# packfile

The form of a pack: `pack.yaml`, its files and takes, and the list of withdrawn versions.

Built so far is the contract alone. Until the reader is there every pack is refused with the problem `unsupported`, `Write` answers `errors.ErrUnsupported`, and `Digest` is empty.

It imports nothing of Popcan but `workspace`, `serverapps/compose` and `traffic/sketch`, because `skills` and `serverapps/shelf` import it. So it does not know which purposes a server app may have; `shelf.FromPack` does.
