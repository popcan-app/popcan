export type Weights = Record<string, number>

const unmeasured = 2

export function parseWeights(text: string): Weights {
  return Object.fromEntries(
    text
      .split("\n")
      .filter((line) => line !== "" && !line.startsWith("#"))
      .map((line) => {
        const [seconds = "", name = ""] = line.split(" ")
        if (!(Number(seconds) > 0) || name === "") throw new Error(`test-weights.txt: ${line}`)
        return [name, Number(seconds)]
      }),
  )
}

/** The longest package goes first, each to the shard with the least to do. */
export function shards(packages: readonly string[], weights: Weights, count: number): string[][] {
  const weight = (name: string) => weights[name] ?? unmeasured
  const out = Array.from({ length: count }, () => ({ total: 0, names: [] as string[] }))
  for (const name of packages.toSorted((a, b) => weight(b) - weight(a) || (a < b ? -1 : 1))) {
    const least = out.reduce((a, b) => (b.total < a.total ? b : a))
    least.names.push(name)
    least.total += weight(name)
  }
  return out.map((s) => s.names)
}

if (import.meta.main) {
  const [shard, count] = process.argv.slice(2).map(Number)
  if (!shard || !count || shard > count) throw new Error("usage: bun scripts/test-shards.ts <shard> <shards>")
  const format = "{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}"
  const listed = Bun.spawnSync(["go", "list", "-f", format, "./..."], { stderr: "inherit" })
  if (!listed.success) process.exit(1)
  const packages = listed.stdout
    .toString()
    .split("\n")
    .filter((name) => name !== "" && !name.endsWith("/internal/app"))
  const weights = parseWeights(await Bun.file(new URL("test-weights.txt", import.meta.url)).text())
  const mine = shards(packages, weights, count)[shard - 1] ?? []
  if (mine.length === 0) throw new Error(`no packages in shard ${shard} of ${count}`)
  console.log(mine.join("\n"))
}
