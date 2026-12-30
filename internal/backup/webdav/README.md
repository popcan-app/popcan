# webdav

A folder on a WebDAV server as a [clouds.Drive](../clouds/README.md), with user and app password. Not built yet: every call answers `clouds.ErrNotBuilt`.

- An address without a path is asked whether it is a Nextcloud; then `/remote.php/dav/files/<user>/` is used.
- A file is uploaded under another name and moved in when it is whole.
- A redirect to another host is refused, so the password goes nowhere else. Lists are read one folder at a time and capped.
