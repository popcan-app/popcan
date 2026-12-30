# onedrive

OneDrive as a [clouds.Provider](../README.md), in Popcan's own folder in `Apps` (`approot`).

- **Sign-in** by a code typed at Microsoft's page, with the right `Files.ReadWrite.AppFolder`. The account is the id of the drive; its name and room are shown only when this right may read them.
- **Uploads and downloads** go to other hosts Microsoft names. They have to be https and end as `elsewhere` lists, and get no token.
- **Uploads** up to 4 MiB in one request, more in pieces of 10 MiB, a multiple of the 320 KiB Microsoft asks for.
- Microsoft gives another refresh token with each use.
- **`End`** does nothing: only the owner can take the right back, at the page of the account.
- Not tried with a real account: Microsoft's table for upload sessions names `Files.ReadWrite` as the least right.
