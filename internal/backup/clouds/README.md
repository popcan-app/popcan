# clouds

The sign-in to Google Drive, Dropbox and OneDrive, and the way to the files there. The providers are not built yet: each answers `ErrNotBuilt`.

| Package    | Sign-in                                      | What Popcan may reach     |
| ---------- | -------------------------------------------- | ------------------------- |
| `google`   | a code typed at Google's page                | files it made itself      |
| `dropbox`  | Dropbox's page shows a code to paste (PKCE)  | its own folder in `Apps`  |
| `onedrive` | a code typed at Microsoft's page             | its own folder in `Apps`  |

- **Clients.** `clients.json` is built into the program and empty in the repository; the build of a release replaces it. `Clients` leaves out a cloud without an id, and nobody offers it then. An owner may bring a client of their own. Everybody can read these ids in the image, as with any program that is handed out.
- **Tokens.** The refresh token is a secret of the place. Access tokens are in memory only, and one renewal goes on at a time. A new refresh token is kept (`Options.Renewed`) before anything uses what came with it.
- **Taken back.** `engine.ErrSignedOut` is only for a cloud that said so. No answer, or one that cannot be read, is `engine.ErrPlaceGone`.
- **Addresses.** A provider reaches the fixed hosts of its cloud. Where a cloud names another host for an upload or a download, its ending has to be in the provider's short list, over https, and the token is not sent there.
- **Answers** are capped and never part of an error.
- Google ties files to the client that made them: with another client they cannot be found.

`cloudtest` has the small servers the providers are tested against.
