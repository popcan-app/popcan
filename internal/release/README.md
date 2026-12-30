# release

Which version of Popcan this is, and what it was tried with.

- `tested.json` is the list of a release: the phone's image, the agents' image, their shell and the program for speech by digest, and restic with the sums of the files the server's image was built with. It is the one place these stand in: `settings.AgentsImage`, `settings.ShellImage`, `local.Image` and the default of `devices.image` read it. A test holds restic to the `Dockerfile`.
- `Version` is set by the build. `Device(version)` is the phone of the list for a release or a candidate, and the moving tag `device:16` for `main` and a build of one's own.
- `Newer` orders releases; a candidate comes before its release. What is not `X.Y.Z` or `X.Y.Z-rc.N` is no release and neither newer nor older.
- The file `release.json` of a release on GitHub is this list with the version and the digest of the server's image. The workflow `Image` writes it (docs/RELEASE.md); no server reads it, because each image has its list inside.

[signed](signed/README.md) checks who built an image and finds the next release.
