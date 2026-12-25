# volcopy

Copies one directory tree into another as root would, for device snapshots: `popcan sidecar copy [-clean] SRC DST` runs it in a short-lived helper container that mounts the device's data volume and a snapshot volume.

- Keeps owners, modes (setuid and sticky bits included), access and modification times, hard links (by inode), symlinks (copied verbatim, never followed), FIFOs and device nodes, and extended attributes. Sockets are skipped and counted.
- Holes of a sparse file stay holes, so that a copy takes what the file really takes. `bytes` counts what was copied, without the holes. On a file system that knows no holes the whole file is copied.
- Never follows a symlink: files are opened with `O_NOFOLLOW`, created with `O_EXCL`, owners set with `lchown`.
- `-clean` empties the destination first (restore). Source and destination must be distinct absolute directories, neither inside the other.
- Extended attributes it may not set (`security.*` without `CAP_SYS_ADMIN`) are counted in `XattrErrors`, not fatal; the helper runs with `CHOWN`, `DAC_OVERRIDE`, `DAC_READ_SEARCH`, `FOWNER`, `FSETID`, `MKNOD` and `SETFCAP` only.
- The copy is on the disk (`syncfs`) when the helper ends.
- Linux only; other systems get `ErrUnsupported`. Tests of the copy run on Linux (CI, Lima), the one of the holes on a Mac too.
