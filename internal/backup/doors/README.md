# doors

`places.Doors` for the kinds of place restic does not reach by itself: the clouds, WebDAV and the shelf of another machine. It joins the [door](../rest/README.md) with the ways to the files ([clouds](../clouds/README.md), [webdav](../webdav/README.md)).

- One drive for each account, however many pieces of work use it, so access tokens are asked for once. A place that comes with an older refresh token than the last one gets the same drive.
- A renewed refresh token goes to `Options.Renew` before it is used. A place that is in no list, such as one that is only looked at, keeps it in memory.
- `Reach` is a way for one piece of work: packs of 64 MiB, two connections, and what the door saw go wrong first.
- With the first area in a place a file `READ ME.txt` is left there, which says what the folders are.
- Clouds are reached at public addresses only, WebDAV at those `Options.Allow` lets in, and over `http` only in the home network. No redirect is followed.
- The room of an account is asked for with each test and, while there is work on it, once an hour.
- `Leave` takes the grant back at the cloud where that is possible.
