# release/signed

Which image a name means now, by digest, after a check of who built it ([attest](../../attest/README.md)).

- `Find(ref)` checks every name below `ghcr.io/popcan-app/` and gives `name@sha256:…`, which is then what is fetched, so nothing can change between the check and the download. Every other name is an image of the owner and comes back as it is.
- The workflow and the numbers of its repository at GitHub are fixed for each of the four images. A build has to come from `main` or a tag `v<version>` there.
- The tag has to say the truth: `main` is a build of `main`, `1.2.3` one of the tag `v1.2.3`, a commit one of that commit. Other tags, such as `16`, may be either.
- `popcan:latest` is not what the registry calls so, but `Next`: the highest version that is no candidate, checked as the build of that very tag, and never older than the version that runs (`ErrOlder`). `ErrNone` says that there is no release.
- `ErrRefused` is a wrong or missing signature. Every other error is the registry not answering or having no such image.
- Whoever can push to the registry but cannot run the workflow gets no image accepted. It can offer an earlier build of `main` as `main`, or of the phone as `16`: a tag that moves says nothing about its age. A release names digests and has no such gap.
