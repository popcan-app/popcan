const junk: readonly unknown[] = [
  null,
  undefined,
  0,
  -1,
  Number.NaN,
  Infinity,
  1e300,
  true,
  "",
  "x",
  "‮\ud800",
  "<script>",
  "y".repeat(5000),
  [],
  {},
  [null],
  [[]],
  { toString: 1 },
]

function change(v: unknown, random: () => number): unknown {
  if (random() < 0.12) return junk[Math.floor(random() * junk.length)]
  if (Array.isArray(v)) return v.map((x) => change(x, random))
  if (typeof v === "object" && v !== null)
    return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, change(x, random)]))
  return v
}

/** How many of the readable copies a test draws: reading one costs microseconds, drawing it a hundred times that. */
export const DRAWN = 150

/** Copies of a value with random parts replaced, the same on every run. */
export function* mutate(value: unknown, times: number): Generator {
  let seed = 7
  const random = () => {
    seed = (Math.imul(seed, 1_103_515_245) + 12_345) >>> 0
    return (seed >>> 8) / 2 ** 24
  }
  for (let i = 0; i < times; i += 1) yield change(value, random)
}
