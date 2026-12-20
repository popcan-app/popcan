export interface PathCommand {
  c: string
  v: number[]
}

const arity: Record<string, number> = { m: 2, l: 2, h: 1, v: 1, c: 6, s: 4, q: 4, t: 2, a: 7, z: 0 }
const numberRe = /[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?/y
const space = /[ \t\n\r\f,]/

export const maxPathNumber = 10_000

export interface PathLimits {
  chars?: number
  commands?: number
}

export function parsePath(d: string, { chars = 4096, commands = 1024 }: PathLimits = {}): PathCommand[] | undefined {
  if (typeof d !== "string" || d.length > chars) return undefined
  const out: PathCommand[] = []
  let i = 0
  const skip = () => {
    while (i < d.length && space.test(d[i] ?? "")) i += 1
  }
  const flag = (): number | undefined => {
    skip()
    const ch = d[i]
    if (ch !== "0" && ch !== "1") return undefined
    i += 1
    return ch === "1" ? 1 : 0
  }
  const num = (): number | undefined => {
    skip()
    numberRe.lastIndex = i
    const m = numberRe.exec(d)
    if (!m) return undefined
    const v = Number(m[0])
    if (!Number.isFinite(v) || Math.abs(v) > maxPathNumber) return undefined
    i += m[0].length
    return v
  }
  skip()
  while (i < d.length) {
    const letter = d[i] ?? ""
    const n = arity[letter.toLowerCase()]
    if (n === undefined) return undefined
    if (out.length === 0 && letter !== "M" && letter !== "m") return undefined
    i += 1
    const lower = letter.toLowerCase()
    let first = true
    for (;;) {
      const v: number[] = []
      for (let k = 0; k < n; k += 1) {
        const x = lower === "a" && (k === 3 || k === 4) ? flag() : num()
        if (x === undefined) return undefined
        v.push(x)
      }
      if (lower === "a" && ((v[0] ?? 0) < 0 || (v[1] ?? 0) < 0)) return undefined
      const c = !first && lower === "m" ? (letter === "m" ? "l" : "L") : letter
      out.push({ c, v })
      if (out.length > commands) return undefined
      first = false
      skip()
      if (n === 0 || i >= d.length || arity[(d[i] ?? "").toLowerCase()] !== undefined) break
    }
  }
  return out.length > 0 ? out : undefined
}

const fixed = (v: number, digits: number) => {
  const s = Number(v.toFixed(digits)).toString()
  return s === "-0" ? "0" : s.replace(/^(-?)0\./, "$1.")
}

export function formatPath(cmds: readonly PathCommand[], digits = 2): string {
  let out = ""
  let prev = ""
  let last = ""
  for (const { c, v } of cmds) {
    const again = c === prev && c !== "M" && c !== "m" && v.length > 0
    if (!again) {
      out += c
      last = ""
    }
    for (const x of v) {
      const s = fixed(x, digits)
      const glue = last === "" || s.startsWith("-") || (s.startsWith(".") && last.includes(".")) ? "" : " "
      out += glue + s
      last = s
    }
    prev = c
  }
  return out
}

export function transformPath(cmds: readonly PathCommand[], scale: number, dx: number, dy: number): PathCommand[] {
  return cmds.map(({ c: raw, v }, n) => {
    const c = n === 0 && raw === "m" ? "M" : raw
    const abs = c !== c.toLowerCase()
    const lower = c.toLowerCase()
    const at = (x: number, shift: number) => x * scale + (abs ? shift : 0)
    if (lower === "h") return { c, v: v.map((x) => at(x, dx)) }
    if (lower === "v") return { c, v: v.map((x) => at(x, dy)) }
    if (lower === "a") {
      const [rx = 0, ry = 0, turn = 0, large = 0, sweep = 0, x = 0, y = 0] = v
      return { c, v: [rx * scale, ry * scale, turn, large, sweep, at(x, dx), at(y, dy)] }
    }
    return { c, v: v.map((x, k) => at(x, k % 2 === 0 ? dx : dy)) }
  })
}

export function absolutePath(cmds: readonly PathCommand[]): PathCommand[] {
  let [cx, cy, sx, sy] = [0, 0, 0, 0]
  return cmds.map(({ c, v }, n) => {
    const up = c.toUpperCase()
    const ox = c !== up && n > 0 ? cx : 0
    const oy = c !== up && n > 0 ? cy : 0
    if (up === "Z") {
      ;[cx, cy] = [sx, sy]
      return { c: up, v: [] }
    }
    if (up === "H") {
      cx = ox + (v[0] ?? 0)
      return { c: up, v: [cx] }
    }
    if (up === "V") {
      cy = oy + (v[0] ?? 0)
      return { c: up, v: [cy] }
    }
    const out =
      up === "A" ? [...v.slice(0, 5), ox + (v[5] ?? 0), oy + (v[6] ?? 0)] : v.map((x, k) => x + (k % 2 === 0 ? ox : oy))
    cx = out[out.length - 2] ?? cx
    cy = out[out.length - 1] ?? cy
    if (up === "M") [sx, sy] = [cx, cy]
    return { c: up, v: out }
  })
}

export function cleanPath(d: string, limits?: PathLimits): string | undefined {
  const cmds = parsePath(d, limits)
  return cmds && formatPath(cmds)
}
