import { afterAll, expect, test } from "bun:test"
import { chmodSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"

const root = `${import.meta.dir}/..`
const dir = mkdtempSync(join(tmpdir(), "build-again-"))
afterAll(() => rmSync(dir, { recursive: true }))

const program = (name: string, text: string) => {
  writeFileSync(join(dir, name), `#!/bin/sh\n${text}\n`)
  chmodSync(join(dir, name), 0o755)
}

/** A build that says this and fails so many times, then answers an id. */
const build = (says: string, fails: number) => {
  writeFileSync(join(dir, "says"), `${says}\n`)
  for (const f of ["runs", "pauses"]) writeFileSync(join(dir, f), "")
  program("sleep", `echo "$1" >>"${dir}/pauses"`)
  program(
    "build",
    `echo x >>"${dir}/runs"; [ "$(grep -c x "${dir}/runs")" -gt ${fails} ] || { cat "${dir}/says" >&2; exit 7; }; echo "$2"`,
  )
  const p = Bun.spawnSync(["bash", `${root}/scripts/build-again.sh`, join(dir, "build"), "-t", "an id"], {
    env: { ...process.env, PATH: `${dir}:${process.env.PATH}` },
  })
  const lines = (f: string) => readFileSync(join(dir, f), "utf8").split("\n").filter(Boolean)
  return {
    code: p.exitCode,
    out: p.stdout.toString(),
    err: p.stderr.toString(),
    runs: lines("runs").length,
    pauses: lines("pauses"),
  }
}

const FAULTS = [
  "#2 ERROR: unexpected status from HEAD request to https://registry.example/v2/docker/dockerfile/manifests/1: 502 Bad Gateway",
  "ERROR: failed to solve: failed to resolve source metadata for registry.example/a:1: unexpected status from HEAD request to https://registry.example/v2/a/manifests/1: 503 Service Unavailable",
  'ERROR: failed to solve: DeadlineExceeded: failed to fetch oauth token: Post "https://auth.example/token": dial tcp 192.0.2.1:443: i/o timeout',
  "Error: creating build container: initializing source docker://registry.example/a:1: pinging container registry registry.example: received unexpected HTTP status: 504 Gateway Time-out",
  'Error: creating build container: copying system image from manifest list: reading blob sha256:00: Get "https://registry.example/v2/a": net/http: TLS handshake timeout',
]

const OWN = [
  'ERROR: failed to solve: process "/bin/sh -c make" did not complete successfully: exit code: 1',
  '#9 1.204 error: GET https://packages.example/a: 502 Bad Gateway\nERROR: failed to solve: process "/bin/sh -c bun install" did not complete successfully: exit code: 1',
  '#9 1.204 error: GET https://packages.example/a: 502 Bad Gateway\n#10 ERROR: failed to calculate checksum of ref: "/a": not found',
  "error: GET https://packages.example/a: 502 Bad Gateway\nThe command '/bin/sh -c bun install' returned a non-zero code: 1",
  'fetch https://packages.example/a: 503 Service Unavailable\nError: building at STEP "RUN apk add rsync": while running runtime: exit status 1',
  "ERROR: failed to solve: registry.example/a:1: failed to resolve source metadata: https://registry.example/v2/a/manifests/1: not found",
  "ERROR: failed to solve: failed to authorize: unexpected status from GET request to https://auth.example/token: 401 Unauthorized",
  "ERROR: failed to solve: failed to read dockerfile: open Dockerfile502: no such file or directory",
  "ERROR: Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?",
]

test("a build begins again when a registry was at fault", () => {
  for (const says of FAULTS) {
    const got = build(says, 2)
    expect([says, got.code, got.runs, got.pauses]).toEqual([says, 0, 3, ["10", "30"]])
    expect(got.out).toBe("an id\n")
    expect(got.err).toContain(says)
  }
})

test("a registry that stays away ends it with the build's own code", () => {
  const got = build(FAULTS[0]!, 9)
  expect([got.code, got.runs, got.pauses]).toEqual([7, 4, ["10", "30", "60"]])
})

test("a step that fails is never tried again", () => {
  for (const says of OWN) {
    const got = build(says, 1)
    expect([says, got.code, got.runs, got.pauses]).toEqual([says, 7, 1, []])
    expect(got.err).toContain(says.split("\n")[0]!)
  }
})

test("every suite builds its images with it", async () => {
  for (const f of ["it-apps", "it-backup", "it-phone", "it-podman", "it-shelf"]) {
    const script = await Bun.file(`${root}/scripts/${f}.sh`).text()
    const plain = script
      .split("\n")
      .filter((l) => /\b(docker|podman)( buildx)? build /.test(l) && !l.includes("build-again.sh"))
    // The one inside the machine takes nothing from a registry.
    expect([f, plain.filter((l) => !l.includes("-f /it/own /it"))]).toEqual([f, []])
  }
})
