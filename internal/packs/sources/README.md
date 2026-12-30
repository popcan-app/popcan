# packs/sources

The git repositories packs come from: asked, fetched, kept and read, and one commit sent to the owner's copy of one.

## A look at a source

- `Run` asks each source within six hours, at a moment of its own; `Look` asks at once. The answer names the newest commit and the branch `withdrawn`. The list of withdrawn packs is fetched whenever it changed, the packs at most once a day by itself and always for `Look`.
- A fetch takes the default branch whole at depth 1, by the hash of its commit. The pack is stored as it came and `objects.go` names what is in it by its content, so what a sender calls something never counts. Nothing is checked out.
- Only packs whose folder has another tree hash are read again. Another version of Popcan reads all of them again, without the network.
- Links, submodules, odd names and too many or too big files refuse their pack alone. `Packs` lists such a pack with its problems, `Pack` answers `ErrRefused`.
- Every version is held against the table `pack_seen`: other bytes under the same number (`same-version`) and a number that went down (`lower-version`) are not offered.
- What went wrong stands in `Source.Error` until a fetch works; the last copy stays. A fetch that failed is tried again at the next ask, one that was too big once a day.
- A withdrawn version stays withdrawn, in the table `pack_withdrawn`, until its source is deleted: an older or shorter list takes nothing back. A list that cannot be read is `Source.ListBroken` and is not fetched again before it changes.
- Community that does not exist or lets nobody in, before anything was ever fetched, is no error: its packs are those of the binary.
- `OnNew` tells of new packs and of a new list.

A repository with `packs/` has a pack in each folder there. One with `pack.yaml` in its root is one pack, and only the files a pack may have are taken from it.

## Who may be reached

- `https://` is public and has no key. Everything else is SSH with an ed25519 key made for that source alone. The private half is in the Stash; `Source` and `Fork` show the public half.
- An address the owner typed may be in the home network, but not on this machine. Any other host, which only a redirect can name, has to be public.
- The first host key seen is trusted. Another one is `host-key` until `AcceptHost`, which trusts the key that was refused and no third one. The same holds for the host of the owner's copy: `Fork.OtherHostKey` and `AcceptForkHost`.

## The folder

`Options.Folder` is a cache and may be deleted. `<source>/<commit>/` has the pack, the index of its objects and `packs.json` with headers and digests; `<source>/state.json` has when it was asked and the list of withdrawn packs. The commit in `pack_sources` says which copy counts; anything else is swept away at the next start. A copy that is damaged is forgotten and fetched again.

Community has the packs of `packs/first` until its first fetch. It can be switched off, never removed.

## Limits

| What                        | Limit                                                                    |
| --------------------------- | ------------------------------------------------------------------------ |
| Sources                     | 32 with Community                                                        |
| A repository                | 256 MiB on the wire, 256 MiB unpacked, 200,000 objects, 16 MiB an object |
| Packs in it                 | 2,000                                                                    |
| A pack                      | 256 files, 4 MiB                                                         |
| The list of withdrawn packs | 256 KiB                                                                  |
| A chain of deltas           | 512                                                                      |
| A silent host               | 90 s, a whole visit 15 min                                               |

`BenchmarkALargeSource` measures the memory. With 1,900 packs of 250 MiB together it was 59 MiB at most on Linux (2026-12-30), 17.5 s for the first fetch and 2.6 s after one change. Only one repository is in memory at a time.

`Send` needs the fork's newest commit to have the pack as the source has it, else it answers `ErrBehind`. It adds one commit with this pack and `extra` to `pack/<id>-<version>`, a branch of Popcan's own that a second try replaces.

`Agreement` reads `CLA.md` of a source and makes the file that says a login accepted it. It is empty when the source has that file already, or another agreement than Popcan's.

`FuzzPile` covers the index. The tests run the git program behind https and SSH on loopback.
