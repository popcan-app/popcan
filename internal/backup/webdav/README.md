# webdav

A folder on a WebDAV server as a [clouds.Drive](../clouds/README.md), with user and app password.

- An address without a path is asked for `status.php`, without the password. When it is a Nextcloud, `/remote.php/dav/files/<user>/` is used.
- A file is uploaded as `<name>.part` and moved in when it is whole, never over another. A half that is a day old is removed by the next list.
- A redirect is refused, so the password goes nowhere else.
- Lists are read one folder at a time, four side by side, 32 MiB at most each. XML with entities of its own is no answer. Only the last part of an address in a list counts.
- `ErrSignIn` is a wrong user or password, `ErrProtocol` an address with something else.
