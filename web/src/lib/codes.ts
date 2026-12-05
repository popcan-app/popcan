const CODE128 = [
  "212222",
  "222122",
  "222221",
  "121223",
  "121322",
  "131222",
  "122213",
  "122312",
  "132212",
  "221213",
  "221312",
  "231212",
  "112232",
  "122132",
  "122231",
  "113222",
  "123122",
  "123221",
  "223211",
  "221132",
  "221231",
  "213212",
  "223112",
  "312131",
  "311222",
  "321122",
  "321221",
  "312212",
  "322112",
  "322211",
  "212123",
  "212321",
  "232121",
  "111323",
  "131123",
  "131321",
  "112313",
  "132113",
  "132311",
  "211313",
  "231113",
  "231311",
  "112133",
  "112331",
  "132131",
  "113123",
  "113321",
  "133121",
  "313121",
  "211331",
  "231131",
  "213113",
  "213311",
  "213131",
  "311123",
  "311321",
  "331121",
  "312113",
  "312311",
  "332111",
  "314111",
  "221411",
  "431111",
  "111224",
  "111422",
  "121124",
  "121421",
  "141122",
  "141221",
  "112214",
  "112412",
  "122114",
  "122411",
  "142112",
  "142211",
  "241211",
  "221114",
  "413111",
  "241112",
  "134111",
  "111242",
  "121142",
  "121241",
  "114212",
  "124112",
  "124211",
  "411212",
  "421112",
  "421211",
  "212141",
  "214121",
  "412121",
  "111143",
  "111341",
  "131141",
  "114113",
  "114311",
  "411113",
  "411311",
  "113141",
  "114131",
  "311141",
  "411131",
  "211412",
  "211214",
  "211232",
  "2331112",
] as const

export const code128Patterns: readonly string[] = CODE128

export const maxCodeText = 80

export function code128(text: string): number[] {
  const values: number[] = [104]
  for (const ch of text.slice(0, maxCodeText)) {
    const c = ch.charCodeAt(0)
    if (ch.length !== 1 || c < 32 || c > 126) return []
    values.push(c - 32)
  }
  if (values.length === 1) return []
  let sum = 104
  for (let i = 1; i < values.length; i++) sum += (values[i] ?? 0) * i
  values.push(sum % 103, 106)
  const bars: number[] = []
  for (const v of values) for (const w of CODE128[v] ?? "") bars.push(Number(w))
  return bars
}

const EXP = new Uint8Array(512)
const LOG = new Uint8Array(256)
{
  let x = 1
  for (let i = 0; i < 255; i++) {
    EXP[i] = x
    LOG[x] = i
    x <<= 1
    if (x & 0x100) x ^= 0x11d
  }
  for (let i = 255; i < 512; i++) EXP[i] = EXP[i - 255] ?? 0
}

function gmul(a: number, b: number): number {
  return a === 0 || b === 0 ? 0 : (EXP[(LOG[a] ?? 0) + (LOG[b] ?? 0)] ?? 0)
}

function rsGenerator(degree: number): number[] {
  let g = [1]
  for (let i = 0; i < degree; i++) {
    const next = Array.from({ length: g.length + 1 }, () => 0)
    for (let j = 0; j < g.length; j++) {
      next[j] = (next[j] ?? 0) ^ (g[j] ?? 0)
      next[j + 1] = (next[j + 1] ?? 0) ^ gmul(g[j] ?? 0, EXP[i] ?? 0)
    }
    g = next
  }
  return g
}

export function rsRemainder(data: readonly number[], degree: number): number[] {
  const gen = rsGenerator(degree)
  const rem = Array.from({ length: degree }, () => 0)
  for (const b of data) {
    const factor = b ^ (rem[0] ?? 0)
    rem.shift()
    rem.push(0)
    for (let i = 0; i < degree; i++) rem[i] = (rem[i] ?? 0) ^ gmul(gen[i + 1] ?? 0, factor)
  }
  return rem
}

interface Version {
  ec: number
  blocks: readonly number[]
  align: readonly number[]
}

const VERSIONS: readonly Version[] = [
  { ec: 10, blocks: [16], align: [] },
  { ec: 16, blocks: [28], align: [6, 18] },
  { ec: 26, blocks: [44], align: [6, 22] },
  { ec: 18, blocks: [32, 32], align: [6, 26] },
  { ec: 24, blocks: [43, 43], align: [6, 30] },
  { ec: 16, blocks: [27, 27, 27, 27], align: [6, 34] },
  { ec: 18, blocks: [31, 31, 31, 31], align: [6, 22, 38] },
  { ec: 22, blocks: [38, 38, 39, 39], align: [6, 24, 42] },
  { ec: 22, blocks: [36, 36, 36, 37, 37], align: [6, 26, 46] },
  { ec: 26, blocks: [43, 43, 43, 43, 44], align: [6, 28, 50] },
]

function bch(value: number, poly: number, bits: number): number {
  let v = value << bits
  const top = 31 - Math.clz32(poly)
  for (let i = 31 - Math.clz32(v); i >= top; i--) if ((v >> i) & 1) v ^= poly << (i - top)
  return (value << bits) | v
}

type Grid = boolean[][]

const MASKS: readonly ((r: number, c: number) => boolean)[] = [
  (r, c) => (r + c) % 2 === 0,
  (r) => r % 2 === 0,
  (_, c) => c % 3 === 0,
  (r, c) => (r + c) % 3 === 0,
  (r, c) => (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0,
  (r, c) => ((r * c) % 2) + ((r * c) % 3) === 0,
  (r, c) => (((r * c) % 2) + ((r * c) % 3)) % 2 === 0,
  (r, c) => (((r + c) % 2) + ((r * c) % 3)) % 2 === 0,
]

function penalty(g: Grid): number {
  const n = g.length
  let score = 0
  const line = (get: (i: number, j: number) => boolean) => {
    for (let i = 0; i < n; i++) {
      let run = 1
      for (let j = 1; j < n; j++) {
        if (get(i, j) === get(i, j - 1)) {
          run++
          if (run === 5) score += 3
          else if (run > 5) score++
        } else run = 1
      }
      for (let j = 0; j + 10 < n; j++) {
        const s = Array.from({ length: 11 }, (_, k) => get(i, j + k))
        const p = [true, false, true, true, true, false, true, false, false, false, false]
        if (s.every((v, k) => v === p[k]) || s.every((v, k) => v === p[10 - k])) score += 40
      }
    }
  }
  line((i, j) => g[i]?.[j] === true)
  line((i, j) => g[j]?.[i] === true)
  let dark = 0
  for (let r = 0; r < n; r++) {
    for (let c = 0; c < n; c++) {
      if (g[r]?.[c]) dark++
      if (r + 1 < n && c + 1 < n) {
        const v = g[r]?.[c]
        if (g[r]?.[c + 1] === v && g[r + 1]?.[c] === v && g[r + 1]?.[c + 1] === v) score += 3
      }
    }
  }
  score += Math.floor(Math.abs((dark * 20) / (n * n) - 10)) * 10
  return score
}

export function qr(text: string): boolean[][] {
  const bytes = Array.from(new TextEncoder().encode(text))
  let vi = -1
  for (let i = 0; i < VERSIONS.length; i++) {
    const v = VERSIONS[i]
    if (!v) continue
    const cap = v.blocks.reduce((a, b) => a + b, 0)
    const countBits = i + 1 < 10 ? 8 : 16
    if (4 + countBits + bytes.length * 8 <= cap * 8) {
      vi = i
      break
    }
  }
  const ver = VERSIONS[vi]
  if (!ver || bytes.length === 0) return []
  const version = vi + 1
  const capacity = ver.blocks.reduce((a, b) => a + b, 0)
  const bits: number[] = []
  const put = (value: number, len: number) => {
    for (let i = len - 1; i >= 0; i--) bits.push((value >>> i) & 1)
  }
  put(0b0100, 4)
  put(bytes.length, version < 10 ? 8 : 16)
  for (const b of bytes) put(b, 8)
  put(0, Math.min(4, capacity * 8 - bits.length))
  while (bits.length % 8) bits.push(0)
  const data: number[] = []
  for (let i = 0; i < bits.length; i += 8) data.push(bits.slice(i, i + 8).reduce((a, b) => (a << 1) | b, 0))
  for (let pad = 0xec; data.length < capacity; pad ^= 0xec ^ 0x11) data.push(pad)
  const blocks: number[][] = []
  const ecs: number[][] = []
  let off = 0
  for (const len of ver.blocks) {
    const block = data.slice(off, off + len)
    off += len
    blocks.push(block)
    ecs.push(rsRemainder(block, ver.ec))
  }
  const codewords: number[] = []
  const maxLen = Math.max(...ver.blocks)
  for (let i = 0; i < maxLen; i++) for (const b of blocks) if (i < b.length) codewords.push(b[i] ?? 0)
  for (let i = 0; i < ver.ec; i++) for (const e of ecs) codewords.push(e[i] ?? 0)

  const n = version * 4 + 17
  const grid: Grid = Array.from({ length: n }, () => Array.from({ length: n }, () => false))
  const fixed: Grid = Array.from({ length: n }, () => Array.from({ length: n }, () => false))
  const set = (r: number, c: number, v: boolean) => {
    if (r < 0 || c < 0 || r >= n || c >= n) return
    const row = grid[r]
    const frow = fixed[r]
    if (row && frow) {
      row[c] = v
      frow[c] = true
    }
  }
  const finder = (r0: number, c0: number) => {
    for (let dr = -1; dr <= 7; dr++) {
      for (let dc = -1; dc <= 7; dc++) {
        const inside = dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6
        const ring = dr === 0 || dr === 6 || dc === 0 || dc === 6
        const core = dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4
        set(r0 + dr, c0 + dc, inside && (ring || core))
      }
    }
  }
  finder(0, 0)
  finder(0, n - 7)
  finder(n - 7, 0)
  for (let i = 8; i < n - 8; i++) {
    set(6, i, i % 2 === 0)
    set(i, 6, i % 2 === 0)
  }
  for (const r of ver.align) {
    for (const c of ver.align) {
      if ((r === 6 && c === 6) || (r === 6 && c === n - 7) || (r === n - 7 && c === 6)) continue
      for (let dr = -2; dr <= 2; dr++)
        for (let dc = -2; dc <= 2; dc++) set(r + dr, c + dc, Math.max(Math.abs(dr), Math.abs(dc)) !== 1)
    }
  }
  const formatCells: [number, number][][] = []
  {
    const a: [number, number][] = []
    for (let i = 0; i <= 5; i++) a.push([8, i])
    a.push([8, 7], [8, 8], [7, 8])
    for (let i = 5; i >= 0; i--) a.push([i, 8])
    const b: [number, number][] = []
    for (let i = 0; i < 7; i++) b.push([n - 1 - i, 8])
    for (let i = 0; i < 8; i++) b.push([8, n - 8 + i])
    formatCells.push(a, b)
  }
  for (const cells of formatCells) for (const [r, c] of cells) set(r, c, false)
  set(n - 8, 8, true)
  if (version >= 7) {
    const info = bch(version, 0x1f25, 12)
    for (let i = 0; i < 18; i++) {
      const bit = ((info >> i) & 1) === 1
      const a = n - 11 + (i % 3)
      const b = Math.floor(i / 3)
      set(a, b, bit)
      set(b, a, bit)
    }
  }
  let k = 0
  let upward = true
  for (let right = n - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5
    for (let step = 0; step < n; step++) {
      const r = upward ? n - 1 - step : step
      for (let dc = 0; dc < 2; dc++) {
        const c = right - dc
        if (fixed[r]?.[c]) continue
        const byte = codewords[k >> 3] ?? 0
        const row = grid[r]
        if (row) row[c] = ((byte >> (7 - (k & 7))) & 1) === 1
        k++
      }
    }
    upward = !upward
  }
  let best: Grid = []
  let bestScore = Infinity
  for (let m = 0; m < 8; m++) {
    const mask = MASKS[m]
    if (!mask) continue
    const g = grid.map((row, r) => row.map((v, c) => (fixed[r]?.[c] ? v : v !== mask(r, c))))
    const format = bch((0b00 << 3) | m, 0x537, 10) ^ 0x5412
    for (const cells of formatCells) {
      cells.forEach(([r, c], i) => {
        const row = g[r]
        if (row) row[c] = ((format >> (14 - i)) & 1) === 1
      })
    }
    const s = penalty(g)
    if (s < bestScore) {
      bestScore = s
      best = g
    }
  }
  return best
}
