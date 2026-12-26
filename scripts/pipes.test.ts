import { expect, test } from "bun:test"

const root = `${import.meta.dir}/..`
const listed = Bun.spawnSync(["git", "ls-files", "-co", "--exclude-standard", "*.sh"], { cwd: root }).stdout.toString()

// Written by formula sync.
const synced = new Set(["scripts/check-fast.sh"])

export const cutPipes = (script: string): string[] =>
  /^set -\w*o pipefail/m.test(script)
    ? script.split("\n").filter((line) => /\|\s*grep\s+(-\w+\s+)*-(\w*q\w*|m)/.test(line))
    : []

test("a pipe that ends early is found", () => {
  expect(cutPipes("set -euo pipefail\nrsync --version | grep -q x\nls | grep -E -qx y\ngrep -q x file")).toHaveLength(2)
  expect(cutPipes("set -eu\nrsync --version | grep -q x")).toHaveLength(0)
})

test("no script takes the end of a program that still writes for its failure", async () => {
  const wrong: string[] = []
  for (const f of listed.split("\n").filter((name) => name && !synced.has(name))) {
    wrong.push(...cutPipes(await Bun.file(`${root}/${f}`).text()).map((line) => `${f}: ${line.trim()}`))
  }
  expect(wrong).toEqual([])
})
