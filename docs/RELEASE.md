# Releasing Popcan

A release is a signed tag on `main`. CI turns it into the image `ghcr.io/popcan-app/popcan`; nothing is built or pushed from a laptop (REL-2). Only the maintainer decides to tag.

## Versions

- Semantic versioning, `vMAJOR.MINOR.PATCH`, starting at `v0.1.0`. While the major version is 0, a minor bump may break the API, the database or the device spec; a patch never does.
- Release candidates are `vX.Y.Z-rc.N`. They publish the image tag `X.Y.Z-rc.N` only; `X.Y` and `latest` move only with a final release (DECISIONS 78).
- Every push to `main` publishes `main` and `<full commit>`; never point an install at them except to test.
- `popcan version` prints the version the image was built with (`X.Y.Z[-rc.N]`, or `main-<commit>`). Backups record it.
- The device image has its own tags (`ghcr.io/popcan-app/device:16`, `16-<commit>`, `16-X.Y.Z` from a `vX.Y.Z` tag in the device repository) and its GPL source next to each (`<tag>-source`). A release and its candidates use the digest in the list below as `devices.image`; `main` and a build of one's own follow `ghcr.io/popcan-app/device:16`.
- `host/popcan.conf` names the image `main`. The first release changes it to `latest`.
- Skills run in `ghcr.io/popcan-app/agents`, built from popcan-app/agents. The server's default `agents.image` is `agents` in the list; its protocol is `runner.Version`. `internal/scripthost/runner/bundle` must come from the same commit (`make agents AGENTS_REF=<commit>`).
- Local speech runs in `ghcr.io/popcan-app/voice`. `voice` in the list pins its digest, and `internal/speech/local/languages.json` is the list of the same release; both move together. Without it nobody can add a language.
- External agents' commands run in the `shell-` tags of the same package. `shell` in the list pins one digest; no setting replaces it. To move it, take the digest of `ghcr.io/popcan-app/agents:shell-<commit>` and run `TestITShell` (`internal/app`, tag `it`, `POPCAN_IT_AGENTS=1`, and `POPCAN_IT_SHELL_IMAGE` for a local build; CI runs it on Podman, amd64 and arm64, with the pinned digest).
- The database migrates forward on start (goose), from the first migration on; one from before it is refused (DECISIONS 350). A downgrade means restoring a backup made by the older version.
- `popcan:latest` is taken by servers as the highest version that is no candidate, whatever the tag points at (`internal/release/signed`).

## The list of a release

`internal/release/tested.json` names what a version was tried with: the phone's image, the agents' image, their shell and the program for speech, each by digest, and restic with the sums of its files. It is built into the server, so an update of the server takes exactly these: the phone's image and the speech follow in the next service time, the others at their next use. A setting of the owner that names another image still wins.

- Step 2 of the checklist writes the file, by hand, with the digests of step 3.
- The last job of the workflow `Image` (`the list of the release`) adds the version and the digest of the server's own image, which is only known then, and puts the result beside the tag on GitHub as `release.json`, with an attestation. It is for people and tools; no server reads it.
- `popcan release` prints the list of an image.

Every image is checked by its attestation before it is fetched ([attest](../internal/attest/README.md)). A version knows the keys of Sigstore in its own `internal/attest/root.json` and no others. The workflow moves `main`, `latest` and the version tags only after the new image and the ones published before it have accepted the new signature. When that step fails because GitHub or Sigstore changed something, do not go around it: servers could not update. First publish a version with the new `root.json` or the new form in `internal/attest`, signed in the old way.

## Checklist

Copy this list into the tracking issue or the tag message and tick it off for the commit you are about to tag.

1. **Main is green.** The latest `CI` and `Image` runs on the commit are green: `make check`, govulncheck, both image builds with their smoke tests, sign and attest. Run the `Holes` workflow by hand and read what it finds in the npm packages and in the image; after the first release it also has to look at `latest` (`make holes-image IMAGE=ghcr.io/popcan-app/popcan:latest`).
2. **The list and the siblings are current.** `internal/release/tested.json` names the digests this release is tried with; `device` is what `ghcr.io/popcan-app/device:16` or the tag of its release means now (`popcan release find ghcr.io/popcan-app/device:16` prints it and checks its signature). `gh attestation trusted-root` prints the keys that are in `internal/attest/root.json`, or the file is renewed. `siblings.toml` pins the formula and label commits the release ships; `make label` and `make translations` produce no change; `docs/RULES.md` is formula's latest (`formula check` passes).
3. **Integration suites.** All of these; the device repository's `make it` runs its checkout inside the VM from the Mac's path, so that VM is started with the home directory mounted, which `host/lima.yaml` does not do for owners: `limactl start --set '.mounts=[{"location":"~"}]' host/lima.yaml`, then `sudo podman rm -f popcan` in it, since these tests want no other Popcan (and `limactl shell <vm> sudo apk add curl` for `make network`):
   - popcan, with a phone: `make it-phone` on a Linux host or VM with binder and Docker, which is only the tests' engine here, that runs no Popcan and has popcan-app/device checked out beside popcan. It builds the image of the checkout and the probe app, boots phones and fails when one of these tests is skipped. The nightly `CI` run does the same on amd64; its last run on the commit, or `gh workflow run CI`, counts;
   - popcan, external agents: `bash scripts/it-podman.sh '^TestIT(Shell|WorkspaceIsData|ExternalAgent)'` on a Linux host with rootful Podman;
   - popcan, the rest: `make it` without `POPCAN_IT_SIDECAR_IMAGE` and `POPCAN_IT_AGENTS`, with `POPCAN_IT_AGENTS_IMAGE` (the agents image) and `POPCAN_IT_DOCKER_SOCKET` set;
   - device: `IMAGE=ghcr.io/popcan-app/device:16@<digest> make it` for `device` in the list.
4. **Fuzzing.** Run the `CI` workflow by hand (`gh workflow run CI -f minutes=30`) and wait for the six fuzz shards; any crasher blocks the release until fixed with its input under `testdata/fuzz`.
5. **Install on a clean machine, both architectures.** Run the `Image` workflow by hand (`gh workflow run Image`). On amd64 it boots Alpine's cloud image in a virtual machine with `host/cloud-init.yaml` (`scripts/host-vm.sh`), reaches the panel through a tunnel of SSH, updates the server to the commit's image, runs `internal/e2e` and the load test, restarts the machine and uninstalls Popcan, first without and then with the data. The same job runs every night. The arm64 runners have no KVM, so there `popcan-server` and `popcan-uninstall` run on the runner itself, with Podman from `scripts/ci-podman.sh`. Do arm64 on Alpine once by hand on a Mac with Apple silicon:
   ```sh
   limactl start --yes --name popcan-release host/lima.yaml
   limactl shell popcan-release sudo cat /var/log/popcan-setup.log
   POPCAN_E2E_SETUP='<printed link>' go test -tags 'e2e load' -count=1 -v ./internal/e2e
   limactl delete -f popcan-release
   ```
   For another image than `main`, set `IMAGE` in `/etc/conf.d/popcan` and run `popcan-server` first. Open the panel in a browser once, sign in and look at the phone's screen.
6. **Load.** The load test passes its bounds (under 1 % errors, API p99 under 1 s, every stream gets frames); note the rates it logs in the tag message so the next release can compare.
7. **Licences.** `make check` passed the licence lists; the image smoke test found every listed licence in the image; `NOTICE` names anything new. For a new device image, its source image exists for the tag.
8. **Docs.** `README.md`, `docs/INSTALL.md` and the status line in `AGENTS.md` describe what ships; `docs/PLAN.md` lists only what is still open.

## Cutting the tag

```sh
git switch main && git pull --ff-only
git tag -s v0.1.0-rc.1 -m "Popcan 0.1.0-rc.1"
git push origin v0.1.0-rc.1
```

The `Image` workflow builds both architectures, smoke-tests them, runs the install and e2e jobs, then publishes `ghcr.io/popcan-app/popcan:0.1.0-rc.1`, signs it with cosign (keyless, GitHub OIDC), attests its build provenance and creates the release on GitHub with `release.json`. Check the result:

```sh
cosign verify ghcr.io/popcan-app/popcan:0.1.0-rc.1 \
  --certificate-identity-regexp '^https://github.com/popcan-app/popcan/.github/workflows/image.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
gh attestation verify oci://ghcr.io/popcan-app/popcan:0.1.0-rc.1 --repo popcan-app/popcan
docker buildx imagetools inspect ghcr.io/popcan-app/popcan:0.1.0-rc.1   # linux/amd64 and linux/arm64
```

A candidate that passes everything becomes the release by tagging the same commit `v0.1.0`. A broken release is never re-tagged: fix forward with a patch version.

## Once, before the first release

- The package `ghcr.io/popcan-app/popcan` is created private by the first push. The maintainer makes it public under the organisation's Packages → popcan → Package settings, and links it to the repository if GitHub did not (the image carries `org.opencontainers.image.source`).
- The repository's `release` environment should allow only `main` and `v*` tags.
- The repository secret `BACKUP_CLIENTS` holds what Popcan is registered with at Google, Dropbox and Microsoft, in the form `{"google":{"id":"…","secret":"…"},"dropbox":{"id":"…"},"onedrive":{"id":"…"}}`. A cloud that is missing there is not offered for backups. Never delete the registration at Google: every server signed in with it would lose its place.
