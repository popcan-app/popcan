# Releasing Popcan

A release is a signed tag on `main`. CI turns it into the image `ghcr.io/popcan-app/popcan`; nothing is built or pushed from a laptop (REL-2). Only the maintainer decides to tag.

## Versions

- Semantic versioning, `vMAJOR.MINOR.PATCH`, starting at `v0.1.0`. While the major version is 0, a minor bump may break the API, the database or the device spec; a patch never does.
- Release candidates are `vX.Y.Z-rc.N`. They publish the image tag `X.Y.Z-rc.N` only; `X.Y` and `latest` move only with a final release (DECISIONS 78).
- Every push to `main` publishes `main` and `<full commit>`; never point an install at them except to test.
- `popcan version` prints the version the image was built with (`X.Y.Z[-rc.N]`, or `main-<commit>`). Backups record it.
- The device image has its own tags (`ghcr.io/popcan-app/device:16`, `16-<commit>`, `16-X.Y.Z` from a `vX.Y.Z` tag in the device repository) and its GPL source next to each (`<tag>-source`). The server's default `devices.image` is `ghcr.io/popcan-app/device:16`; the release notes name the device digest the release was tested with.
- Skills run in `ghcr.io/popcan-app/agents`, built from popcan-app/agents. The server's default `agents.image` is the constant `settings.AgentsImage`; a release pins it to a digest whose protocol is `runner.Version`. `internal/scripthost/runner/bundle` must come from the same commit (`make agents AGENTS_REF=<commit>`).
- External agents' commands run in the `shell-` tags of the same package. `settings.ShellImage` and `SHELL_IMAGE` in `deploy/install.sh` pin one digest, checked by a test; no setting replaces it. To move it, take the digest of `ghcr.io/popcan-app/agents:shell-<commit>` and run `TestITShell` (`internal/app`, tag `it`, `POPCAN_IT_AGENTS=1`, and `POPCAN_IT_SHELL_IMAGE` for a local build; CI runs it on amd64 and arm64 with the pinned digest).
- The database migrates forward on start (goose). A downgrade means restoring a backup made by the older version.

## Checklist

Copy this list into the tracking issue or the tag message and tick it off for the commit you are about to tag.

1. **Main is green.** The latest `CI` and `Image` runs on the commit are green: `make check`, govulncheck, both image builds with their smoke tests, sign and attest.
2. **Siblings are current.** `siblings.toml` pins the formula and label commits the release ships; `make label` and `make translations` produce no change; `docs/RULES.md` is formula's latest (`formula check` passes).
3. **Integration suites.** All of these; the device repository's `make it` runs its checkout inside the VM from the Mac's path, so that VM is started with the home directory mounted, which `deploy/lima.yaml` does not do for owners: `limactl start --set '.mounts=[{"location":"~"}]' deploy/lima.yaml` (and `limactl shell <vm> sudo apk add curl` for `make network`):
   - popcan, with a phone: `make it-phone` on a Linux host or VM with binder and Docker that runs no Popcan (`sudo sh deploy/install.sh modules` sets binder up) and has popcan-app/device checked out beside popcan. It builds the image of the checkout and the probe app, boots phones and fails when one of these tests is skipped. The nightly `CI` run does the same on amd64; its last run on the commit, or `gh workflow run CI`, counts;
   - popcan, the rest: `make it` against Docker without `POPCAN_IT_SIDECAR_IMAGE`, with `POPCAN_IT_AGENTS_IMAGE` (the agents image) and `POPCAN_IT_DOCKER_SOCKET` set;
   - device: `IMAGE=ghcr.io/popcan-app/device:16@<digest> make it` for the device digest the release names.
4. **Fuzzing.** Run the `CI` workflow by hand (`gh workflow run CI -f minutes=30`) and wait for the six fuzz shards; any crasher blocks the release until fixed with its input under `testdata/fuzz`.
5. **Install on a clean VM, both architectures.** Run the `Image` workflow by hand (`gh workflow run Image`): its `install and e2e` jobs run `deploy/install.sh`, `internal/e2e` and the load test, then uninstall, on amd64 and arm64 runners. Also once by hand on a fresh VM (Alpine 3.24 with Podman + `zram` via `deploy/lima.yaml`, or Ubuntu 24.04):
   ```sh
   limactl start --yes --name popcan-vps deploy/lima.yaml
   limactl copy deploy/install.sh popcan-vps:/tmp/install.sh
   limactl shell popcan-vps sudo POPCAN_IMAGE=popcan:rc sh /tmp/install.sh   # after docker save | docker load of popcan:rc, or a pushed tag
   POPCAN_E2E_SETUP='<printed link>' go test -tags 'e2e load' -count=1 -v ./internal/e2e
   limactl shell popcan-vps sudo sh /tmp/install.sh uninstall --purge
   limactl delete -f popcan-vps
   ```
   Lima forwards the VM's port 8080 to the Mac. Open the panel in a browser once, sign in and look at the phone's screen.
6. **Load.** The load test passes its bounds (under 1 % errors, API p99 under 1 s, every stream gets frames); note the rates it logs in the tag message so the next release can compare.
7. **Licences.** `make check` passed the licence lists; the image smoke test found every listed licence in the image; `NOTICE` names anything new. For a new device image, its source image exists for the tag.
8. **Docs.** `README.md`, `docs/INSTALL.md` and the status line in `AGENTS.md` describe what ships; `docs/PLAN.md` lists only what is still open.

## Cutting the tag

```sh
git switch main && git pull --ff-only
git tag -s v0.1.0-rc.1 -m "Popcan 0.1.0-rc.1"
git push origin v0.1.0-rc.1
```

The `Image` workflow builds both architectures, smoke-tests them, runs the install and e2e jobs, then publishes `ghcr.io/popcan-app/popcan:0.1.0-rc.1`, signs it with cosign (keyless, GitHub OIDC) and attests its build provenance. Check the result:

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
