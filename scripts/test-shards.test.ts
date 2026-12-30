import { expect, test } from "bun:test"
import { parseWeights, shards } from "./test-shards"

const packages = Array.from({ length: 57 }, (_, i) => `example.com/p${i}`)

test("every package is in exactly one shard, measured or not", () => {
  const weights = Object.fromEntries(packages.slice(0, 40).map((p, i) => [p, (i * 7) % 31 || 1]))
  for (const count of [1, 2, 4, 7, 60]) {
    const all = shards(packages, weights, count)
    expect(all).toHaveLength(count)
    expect(all.flat().toSorted()).toEqual(packages.toSorted())
  }
})

test("the shards do not depend on the order of the list", () => {
  expect(shards(packages.toReversed(), {}, 4)).toEqual(shards(packages, {}, 4))
})

test("long packages are spread out", () => {
  const weights = parseWeights("# seconds package\n60 a\n50 b\n40 c\n30 d\n20 e\n10 f\n")
  const totals = shards(["f", "e", "d", "c", "b", "a"], weights, 3).map((s) =>
    s.reduce((sum, p) => sum + (weights[p] ?? 0), 0),
  )
  expect(totals).toEqual([70, 70, 70])
})

test("the Go tests get the TypeScript compiler, without which some are skipped", () => {
  const { MAKEFLAGS: _, ...env } = process.env
  for (const target of ["test", "test-shard", "test-full"]) {
    const plan = Bun.spawnSync(["make", "-n", "-W", "package.json", target], { cwd: `${import.meta.dir}/..`, env })
    expect(plan.stdout.toString()).toContain("install --frozen-lockfile")
  }
})

test("what the shards leave out runs beside them", () => {
  const { MAKEFLAGS: _, ...env } = process.env
  const plan = (target: string) =>
    Bun.spawnSync(["make", "-n", target], { cwd: `${import.meta.dir}/..`, env }).stdout.toString()
  const left = /-skip '([^']+)'/.exec(plan("test-shard"))?.[1]
  expect(left).toBeTruthy()
  expect(plan("test-stops")).toContain(`-run '${left}' ./internal/backup`)
  expect(plan("test")).not.toContain("-skip")
})

test("a broken line of the weights is refused", () => {
  for (const line of ["a", "0 a", "x a", "5"]) expect(() => parseWeights(line)).toThrow()
})
