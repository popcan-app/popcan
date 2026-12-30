# dropbox

Dropbox as a [clouds.Provider](../README.md), in Popcan's own folder in `Apps`.

- **Sign-in** with PKCE and no redirect: Dropbox shows a code, the owner pastes it here. The verifier stays in memory.
- **Changes** of one account go one after the other, else Dropbox refuses them. Pieces of an upload are no change, only its end is.
- **Uploads** up to 4 MiB in one request, more in pieces of 10 MiB. After a cut the next piece hears where the upload really is.
- **`End`** takes back the refresh token of this place alone.
