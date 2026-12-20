const kitPath = "../web/vendor/label/ui/src/components/widgets/face/path.ts"
const { cleanPath } = (await import(kitPath)) as {
  cleanPath: (d: string, limits: { chars: number; commands: number }) => string | undefined
}

const target = "internal/widgetdef/testdata/path-vectors.json"
const limits = { chars: 4096, commands: 2048 }

let seed = 0x5eed1234
const rand = () => {
  seed = (seed + 0x6d2b79f5) | 0
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296
}
const int = (n: number) => Math.floor(rand() * n)
const pick = <T>(xs: readonly T[]): T => xs[int(xs.length)] as T

const commands = "MmLlHhVvCcSsQqTtAaZz"
const arity: Record<string, number> = { m: 2, l: 2, h: 1, v: 1, c: 6, s: 4, q: 4, t: 2, a: 7, z: 0 }
const separators = [" ", " ", " ", " ", " ", ",", ",", "", "\t", "\n", " , ", "\f", "\r"]
const badSeparators = ["\v", "\u00a0", ";"]
let bad = false
const sep = () => (bad && rand() < 0.1 ? pick(badSeparators) : pick(separators))

const number = (): string => {
  const sign = pick(["", "", "", "-", "+"])
  switch (int(8)) {
    case 0:
      return sign + String(int(300))
    case 1:
      return `${sign + int(300)}.${int(1000)}5`
    case 2:
      return `${sign}.${int(100)}`
    case 3:
      return `${sign + int(10)}e${pick(["", "-", "+"])}${int(5)}`
    case 4:
      return `${sign + int(20)}.`
    case 5:
      return sign + (rand() * 256).toFixed(int(6))
    case 6:
      return (
        sign +
        pick(
          bad
            ? ["10000", "10001", "9999.995", "1e400", "1e-400"]
            : ["10000", "9999.994", "1e-400", "0.005", "0.015", "2.675", "1.005", ".125"],
        )
      )
    default:
      return sign + (rand() * 256).toFixed(3)
  }
}

const structured = (): string => {
  bad = rand() < 0.25
  let d = bad ? pick(["M", "m", "L", " M"]) : pick(["M", "m", " M"])
  d += `${number()}${sep()}${number()}`
  for (let n = int(8); n > 0; n -= 1) {
    const c = pick((bad ? `${commands}X` : commands).split(""))
    d += pick(["", "", " "]) + c
    const k = arity[c.toLowerCase()] ?? 0
    const repeat = rand() < 0.2 ? 2 : 1
    for (let r = 0; r < repeat * k; r += 1) {
      const slot = r % k
      const v =
        c.toLowerCase() === "a" && (slot === 3 || slot === 4)
          ? pick(bad ? ["0", "1", "2", "01", "-1"] : ["0", "1", "01", "11"])
          : number()
      d += (r === 0 ? pick(["", " "]) : sep()) + v
    }
  }
  return d + pick(bad ? ["", "z5", " ", ","] : ["", "", "z", "Z"])
}

const alphabet = [..."MmLlHhVvCcSsQqTtAaZzXx0123456789.+-eE ,\t\n\r\f\v".split(""), "\u00a0", "\u2028"]
const random = (): string => {
  let d = pick(["M", "m", ""])
  for (let n = int(24); n > 0; n -= 1) d += pick(alphabet)
  return d
}

const inputs: string[] = []
for (let i = 0; i < 1200; i += 1) inputs.push(structured())
for (let i = 0; i < 800; i += 1) inputs.push(random())
inputs.push(
  `M0 0${" ".repeat(4092)}`,
  `M0 0${" ".repeat(4093)}`,
  `M0 0${"l1 1".repeat(1023)}`,
  `M0 0${"l1 1".repeat(1024)}`,
  `M0 0${"z".repeat(2047)}`,
  `M0 0${"z".repeat(2048)}`,
)

const vectors = inputs.map((d) => [d, cleanPath(d, limits) ?? null])
await Bun.write(target, `[\n${vectors.map((v) => JSON.stringify(v)).join(",\n")}\n]\n`)
