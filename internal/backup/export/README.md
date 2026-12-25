# export

The one file that takes backups to another server, `popcan-<date>.popcan`: a plain tar without compression, of areas and nothing else.

```
areas/popcan/   the area of Popcan's own backup, as restic wrote it
areas/<thing>/  any further area, such as that of the phone
```

`tar xf` and restic with the backup key open it without Popcan; `plain_test.go` does that in CI. An area is encrypted, so the file is worth nothing without the key, and there is no list beside it.

- `Pack` answers the tar as a `ReadAt` over the files of the areas. Nothing is written, the size is known before the first byte, and a download that broke goes on in the middle.
- `Unpack` takes only names restic gives, regular files and folders. Links, other names and a file that is there twice end it. It answers the things whose area has a `config`.
- `ErrOther` is a file of something else, `ErrCut` one whose end is missing: a cut between two files shows by the missing empty blocks. `Looks` knows the first from 512 bytes, before a long upload.
