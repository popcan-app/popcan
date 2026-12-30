# attest

Checks who built an image of Popcan, from the attestation GitHub makes for it (a Sigstore bundle, version 0.3), without a network and without a clock.

- `Check(raw, source, digest, by)` answers with the branch or tag, the commit and the time, or with `ErrRefused` and a reason. It holds only when all of this is true: the statement is provenance of `source@digest`; the certificate names the workflow `by`, with the numbers GitHub gave the repository and its owner, and a runner of GitHub; the envelope is signed with the key of the certificate; an authority in `root.json` issued it and it was valid when the log took the entry; a log of certificates has it (its receipt); the public log signed that time and holds the entry, by its promise, by the path to the root of the tree and by the signed checkpoint.
- `root.json` is Sigstore's trusted root as `gh attestation trusted-root` prints it, without the logs of the second version and without the authorities for timestamps, which these attestations do not use. A key that is not in it is unknown: the reason then says so, and only a version of Popcan with a newer `root.json` accepts such an attestation. Renew it with every release (docs/RELEASE.md).
- An attestation of another kind, such as one in a log of the second version, is refused. The workflow `Image` checks each new attestation with the image it built and with the one published before it, before a tag moves, so a change at GitHub stops the publication and not the updates.
- It does not say whether an image is old. That is for the caller, who gets the tag and the time.

It is written here because `sigstore-go` 1.4.2 would bring 58 more modules and 7.9 MB into the program (DECISIONS 486).

Tests: the real attestations of popcan, device, agents and voice in `testdata`, each part of them changed, each part of the trust taken away, and `FuzzCheck`.
